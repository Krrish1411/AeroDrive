package tg

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/krrish1411/aerodrive/backend/internal/secrets"
)

const (
	AuthStateIdle          = "idle"
	AuthStateAwaitingOTP   = "awaiting_otp"
	AuthStateAwaiting2FA   = "awaiting_2fa"
	AuthStateQRPending     = "qr_pending"
	AuthStateAuthenticated = "authenticated"
)

var (
	ErrInvalidAPICredentials = errors.New("ERR_INVALID_API_CREDENTIALS")
	ErrPasswordNeeded        = errors.New("SESSION_PASSWORD_NEEDED")
	ErrAuthStateInvalid      = errors.New("ERR_AUTH_STATE_INVALID")
	ErrAuthCancelled         = errors.New("ERR_AUTH_CANCELLED")
	ErrQRAuthorized          = errors.New("QR_LOGIN_AUTHORIZED")
)

// AuthUser holds non-secret authenticated account display metadata.
type AuthUser struct {
	ID       int64  `json:"id"`
	Username string `json:"username,omitempty"`
	Phone    string `json:"phone_masked,omitempty"`
}

// AuthSnapshot represents the current auth state returned by GET /api/v1/auth/status.
type AuthSnapshot struct {
	Status         string    `json:"status"`
	HasCredentials bool      `json:"has_credentials"`
	APIID          int       `json:"api_id,omitempty"`
	APIHashHint    string    `json:"api_hash_hint,omitempty"`
	LoggedIn       bool      `json:"logged_in"`
	Hint           string    `json:"hint,omitempty"`
	User           *AuthUser `json:"user,omitempty"`
}

// PhoneAuthBackend abstracts MTProto auth.sendCode / signIn / checkPassword calls.
type PhoneAuthBackend interface {
	SendCode(ctx context.Context, apiID int, apiHash, phone string) (phoneCodeHash string, err error)
	SignIn(ctx context.Context, phone, phoneCodeHash, code string) (AuthUser, string, error)
	CheckPassword(ctx context.Context, password string) (AuthUser, error)
	ExportQRToken(ctx context.Context, apiID int, apiHash string) (token []byte, expiresAt int64, err error)
}

// AuthManager drives non-blocking Phone/OTP/2FA auth and encrypted credential storage.
type AuthManager struct {
	mu            sync.Mutex
	store         *secrets.Store
	storeMu       *sync.Mutex
	backend       PhoneAuthBackend
	status        string
	phone         string
	phoneCodeHash string
	hint          string
	user          *AuthUser
	qrMgr         *QRLoginManager
	authGen       atomic.Uint64
}

// AuthGen returns the current monotonic auth generation counter.
func (m *AuthManager) AuthGen() uint64 { return m.authGen.Load() }

func (m *AuthManager) bumpAuthGen() uint64 { return m.authGen.Add(1) }

// NewAuthManager creates an AuthManager backed by secrets.Store.
func NewAuthManager(store *secrets.Store, storeMu *sync.Mutex, backend PhoneAuthBackend) *AuthManager {
	if storeMu == nil {
		storeMu = &sync.Mutex{}
	}
	return &AuthManager{
		store:   store,
		storeMu: storeMu,
		backend: backend,
		status:  AuthStateIdle,
	}
}

// AttachQRMgr links a QRLoginManager so Logout cancels active QR polling.
func (m *AuthManager) AttachQRMgr(qr *QRLoginManager) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.qrMgr = qr
}

// SaveCredentials validates and stores api_id + api_hash inside secrets.Store.
func (m *AuthManager) SaveCredentials(apiID int, apiHash string) error {
	hash := strings.TrimSpace(apiHash)
	if apiID <= 0 || len(hash) < 16 {
		return fmt.Errorf("tg.auth.saveCreds: %w", ErrInvalidAPICredentials)
	}

	m.storeMu.Lock()
	payload, err := m.store.Unseal()
	if err != nil && !errors.Is(err, secrets.ErrNotFound) {
		m.storeMu.Unlock()
		return fmt.Errorf("tg.auth.saveCreds: unseal: %w", err)
	}
	changed := payload.APIID != apiID || payload.APIHash != hash
	if changed {
		payload.AuthVerified = false
		payload.UserSessionBlob = nil
		payload.BotSessions = nil
	}
	payload.APIID = apiID
	payload.APIHash = hash
	sealErr := m.store.Seal(payload)
	m.storeMu.Unlock()
	if sealErr != nil {
		return fmt.Errorf("tg.auth.saveCreds: seal: %w", sealErr)
	}
	if changed {
		PurgeRefCaches()
		m.resetInMemoryAuth()
	}
	return nil
}

// LoadCredentials retrieves api_id and api_hash from secrets.Store.
func (m *AuthManager) LoadCredentials() (int, string, error) {
	m.storeMu.Lock()
	defer m.storeMu.Unlock()

	payload, err := m.store.Unseal()
	if err != nil {
		return 0, "", fmt.Errorf("tg.auth.loadCreds: %w", err)
	}
	if payload.APIID <= 0 || payload.APIHash == "" {
		return 0, "", fmt.Errorf("tg.auth.loadCreds: %w", ErrInvalidAPICredentials)
	}
	return payload.APIID, payload.APIHash, nil
}

// Status returns the current non-secret AuthSnapshot.
func (m *AuthManager) Status() AuthSnapshot {
	m.storeMu.Lock()
	payload, err := m.store.Unseal()
	hasCreds := err == nil && payload.APIID > 0 && payload.APIHash != ""
	hasSession := err == nil && payload.AuthVerified && len(payload.UserSessionBlob) > 0
	m.storeMu.Unlock()

	m.mu.Lock()
	defer m.mu.Unlock()
	status := m.status
	loggedIn := status == AuthStateAuthenticated || (status == AuthStateIdle && hasSession)
	if loggedIn && status == AuthStateIdle {
		status = AuthStateAuthenticated
	}
	var apiID int
	var apiHashHint string
	if hasCreds {
		apiID = payload.APIID
		apiHashHint = maskAPIHash(payload.APIHash)
	}
	return AuthSnapshot{
		Status:         status,
		HasCredentials: hasCreds,
		APIID:          apiID,
		APIHashHint:    apiHashHint,
		LoggedIn:       loggedIn,
		Hint:           m.hint,
		User:           m.user,
	}
}

// StartPhoneAuth initiates auth.sendCode and transitions to awaiting_otp.
func (m *AuthManager) StartPhoneAuth(ctx context.Context, phone string) (AuthSnapshot, error) {
	trimmed := normalizePhone(phone)
	if trimmed == "" {
		return AuthSnapshot{}, fmt.Errorf("tg.auth.startPhone: empty phone number")
	}
	apiID, apiHash, err := m.LoadCredentials()
	if err != nil {
		return AuthSnapshot{}, fmt.Errorf("tg.auth.startPhone: %w", err)
	}
	if m.backend == nil {
		return AuthSnapshot{}, fmt.Errorf("tg.auth.startPhone: auth backend not configured")
	}

	hash, err := m.backend.SendCode(ctx, apiID, apiHash, trimmed)
	if err != nil {
		return AuthSnapshot{}, fmt.Errorf("tg.auth.startPhone: sendCode: %w", err)
	}

	m.mu.Lock()
	m.phone = trimmed
	m.phoneCodeHash = hash
	m.hint = ""
	m.status = AuthStateAwaitingOTP
	m.mu.Unlock()
	return m.Status(), nil
}

// SubmitOTP verifies the login code and transitions to authenticated or awaiting_2fa.
func (m *AuthManager) SubmitOTP(ctx context.Context, code string) (AuthSnapshot, error) {
	m.mu.Lock()
	if (m.status != AuthStateAwaitingOTP && m.phoneCodeHash == "") || m.phone == "" {
		m.mu.Unlock()
		return AuthSnapshot{}, fmt.Errorf("tg.auth.submitOTP: %w", ErrAuthStateInvalid)
	}
	m.status = AuthStateAwaitingOTP
	phone := m.phone
	hash := m.phoneCodeHash
	gen := m.AuthGen()
	m.mu.Unlock()

	user, hint, err := m.backend.SignIn(ctx, phone, hash, strings.TrimSpace(code))
	if m.AuthGen() != gen {
		return AuthSnapshot{}, fmt.Errorf("tg.auth.submitOTP: %w", ErrAuthCancelled)
	}
	if err != nil {
		if errors.Is(err, ErrPasswordNeeded) {
			m.mu.Lock()
			if m.AuthGen() != gen {
				m.mu.Unlock()
				return AuthSnapshot{}, fmt.Errorf("tg.auth.submitOTP: %w", ErrAuthCancelled)
			}
			m.status = AuthStateAwaiting2FA
			m.hint = hint
			m.mu.Unlock()
			return m.Status(), nil
		}
		return AuthSnapshot{}, fmt.Errorf("tg.auth.submitOTP: signIn: %w", err)
	}

	user.Phone = maskPhone(phone)
	m.mu.Lock()
	if m.AuthGen() != gen {
		m.mu.Unlock()
		return AuthSnapshot{}, fmt.Errorf("tg.auth.submitOTP: %w", ErrAuthCancelled)
	}
	m.user = &user
	m.hint = ""
	m.phoneCodeHash = ""
	m.status = AuthStateAuthenticated
	m.mu.Unlock()
	m.setAuthVerified(true)
	return m.Status(), nil
}

// Submit2FA verifies the Telegram cloud password and completes login.
func (m *AuthManager) Submit2FA(ctx context.Context, password string) (AuthSnapshot, error) {
	m.mu.Lock()
	if m.status != AuthStateAwaiting2FA {
		m.mu.Unlock()
		return AuthSnapshot{}, fmt.Errorf("tg.auth.submit2FA: %w", ErrAuthStateInvalid)
	}
	phone := m.phone
	gen := m.AuthGen()
	m.mu.Unlock()

	user, err := m.backend.CheckPassword(ctx, password)
	if m.AuthGen() != gen {
		return AuthSnapshot{}, fmt.Errorf("tg.auth.submit2FA: %w", ErrAuthCancelled)
	}
	if err != nil {
		return AuthSnapshot{}, fmt.Errorf("tg.auth.submit2FA: checkPassword: %w", err)
	}
	if phone != "" {
		user.Phone = maskPhone(phone)
	}
	m.mu.Lock()
	if m.AuthGen() != gen {
		m.mu.Unlock()
		return AuthSnapshot{}, fmt.Errorf("tg.auth.submit2FA: %w", ErrAuthCancelled)
	}
	m.user = &user
	m.hint = ""
	m.phoneCodeHash = ""
	m.status = AuthStateAuthenticated
	m.mu.Unlock()
	m.setAuthVerified(true)
	return m.Status(), nil
}

// CompleteQRAuth marks an active QR login session as verified and authenticated.
func (m *AuthManager) CompleteQRAuth() {
	m.setAuthVerified(true)
	m.mu.Lock(); m.hint = ""; m.phoneCodeHash = ""; m.status = AuthStateAuthenticated; m.mu.Unlock()
}

// RequireQR2FA transitions an active QR login flow to awaiting_2fa so Submit2FA can complete it.
func (m *AuthManager) RequireQR2FA(hint string) {
	m.mu.Lock(); m.status = AuthStateAwaiting2FA; m.hint = hint; m.mu.Unlock()
}
