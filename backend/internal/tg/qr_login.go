package tg

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"sync"
	"time"
)

const (
	qrRefreshInterval = 15 * time.Second
	maxQRConsecErrors = 5
)

// QRState describes the active tg://login?token=... challenge.
type QRState struct {
	Status    string `json:"status"`
	QRURI     string `json:"qr_uri,omitempty"`
	ExpiresAt int64  `json:"expires_at,omitempty"`
	Error     string `json:"error,omitempty"`
}

// QRLoginManager manages cancellable QR login token refresh and WS event emission.
type QRLoginManager struct {
	mu      sync.Mutex
	authMgr *AuthManager
	state   QRState
	cancel  context.CancelFunc
	emit    func(eventType string, payload any)
}

// NewQRLoginManager creates a QRLoginManager bound to authMgr.
func NewQRLoginManager(authMgr *AuthManager, emit func(eventType string, payload any)) *QRLoginManager {
	q := &QRLoginManager{
		authMgr: authMgr,
		state:   QRState{Status: AuthStateIdle},
		emit:    emit,
	}
	if authMgr != nil {
		authMgr.AttachQRMgr(q)
	}
	return q
}

// Start exports a fresh QR login token immediately and refreshes every ~25s until cancelled.
func (q *QRLoginManager) Start(parentCtx context.Context) (QRState, error) {
	q.Cancel()

	apiID, apiHash, err := q.authMgr.LoadCredentials()
	if err != nil {
		return QRState{}, fmt.Errorf("tg.qr.start: %w", err)
	}
	if q.authMgr.backend == nil {
		return QRState{}, fmt.Errorf("tg.qr.start: auth backend not configured")
	}

	gen := q.authMgr.AuthGen()
	token, expiresAt, err := q.authMgr.backend.ExportQRToken(parentCtx, apiID, apiHash)
	if q.authMgr.AuthGen() != gen {
		return QRState{}, fmt.Errorf("tg.qr.start: %w", ErrAuthCancelled)
	}
	if err != nil {
		if errors.Is(err, ErrQRAuthorized) {
			q.authMgr.CompleteQRAuth()
			return QRState{Status: AuthStateAuthenticated}, nil
		}
		if errors.Is(err, ErrPasswordNeeded) {
			q.authMgr.RequireQR2FA("")
			return QRState{Status: AuthStateAwaiting2FA}, nil
		}
		return QRState{}, fmt.Errorf("tg.qr.start: export token: %w", err)
	}

	state := QRState{
		Status:    AuthStateQRPending,
		QRURI:     formatQRLoginURI(token),
		ExpiresAt: expiresAt,
	}

	ctx, cancel := context.WithCancel(parentCtx)
	q.mu.Lock()
	q.state = state
	q.cancel = cancel
	q.mu.Unlock()

	q.emitEvent(state)

	go q.refreshLoop(ctx, apiID, apiHash, gen)
	return state, nil
}

// Cancel stops the background QR refresh goroutine and resets state to idle.
func (q *QRLoginManager) Cancel() {
	q.mu.Lock()
	cancel := q.cancel
	q.cancel = nil
	q.state = QRState{Status: AuthStateIdle}
	q.mu.Unlock()

	if cancel != nil {
		cancel()
	}
}

// Current returns the most recent QRState snapshot.
func (q *QRLoginManager) Current() QRState {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.state
}

func (q *QRLoginManager) refreshLoop(ctx context.Context, apiID int, apiHash string, gen uint64) {
	delay := qrRefreshInterval
	consecErrors := 0
	timer := time.NewTimer(delay)
	defer timer.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			token, expiresAt, err := q.authMgr.backend.ExportQRToken(ctx, apiID, apiHash)
			if q.authMgr.AuthGen() != gen {
				return
			}
			if err != nil {
				if errors.Is(err, ErrQRAuthorized) {
					q.authMgr.CompleteQRAuth()
					q.mu.Lock()
					q.cancel = nil
					q.state = QRState{Status: AuthStateAuthenticated}
					q.mu.Unlock()
					if q.emit != nil {
						q.emit("auth.authenticated", map[string]any{"status": AuthStateAuthenticated})
					}
					return
				}
				if errors.Is(err, ErrPasswordNeeded) {
					q.authMgr.RequireQR2FA("")
					q.mu.Lock()
					q.cancel = nil
					q.state = QRState{Status: AuthStateAwaiting2FA}
					q.mu.Unlock()
					if q.emit != nil {
						q.emit("auth.2fa_required", map[string]any{"status": AuthStateAwaiting2FA})
					}
					return
				}
				if ctx.Err() != nil {
					return
				}
				consecErrors++
				if consecErrors >= maxQRConsecErrors {
					q.mu.Lock()
					q.cancel = nil
					q.state = QRState{Status: "error", Error: err.Error()}
					q.mu.Unlock()
					if q.emit != nil {
						q.emit("auth.qr_error", map[string]any{"status": "error", "error": err.Error()})
					}
					return
				}
				delay = qrRefreshInterval * time.Duration(1<<consecErrors)
				if delay > 60*time.Second {
					delay = 60 * time.Second
				}
				timer.Reset(delay)
				continue
			}
			consecErrors = 0
			delay = qrRefreshInterval
			next := QRState{
				Status:    AuthStateQRPending,
				QRURI:     formatQRLoginURI(token),
				ExpiresAt: expiresAt,
			}
			q.mu.Lock()
			if q.cancel == nil {
				q.mu.Unlock()
				return
			}
			q.state = next
			q.mu.Unlock()
			q.emitEvent(next)
			timer.Reset(delay)
		}
	}
}

func (q *QRLoginManager) emitEvent(state QRState) {
	if q.emit != nil {
		q.emit("auth.qr_token", state)
	}
}

func formatQRLoginURI(token []byte) string {
	return "tg://login?token=" + base64.RawURLEncoding.EncodeToString(token)
}
