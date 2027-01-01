package tg

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/gotd/td/telegram"
	"github.com/gotd/td/tg"
)

const (
	NormalOpsEventPrefix = "ADOP1|"
	VaultOpsEventPrefix  = "ADOPV1:"
	opsEventNonceSize    = 12
)

// OpsFolderNode is one compact folder entry inside a batched mkdir_tree OpsEvent.
type OpsFolderNode struct {
	ID       string `json:"i"`
	ParentID string `json:"p"`
	Name     string `json:"n"`
}

// OpsEvent is a tiny append-only Telegram log entry for bulk renames, moves, and deletes.
type OpsEvent struct {
	Version     int             `json:"v"`
	Op          string          `json:"op"`    // "mkdir", "mkdir_tree", "rename", "move", "delete"
	Drive       string          `json:"drive"` // "normal" or "vault"
	NodeID      string          `json:"id,omitempty"`
	NewName     string          `json:"name,omitempty"`
	NewParentID string          `json:"pid,omitempty"`
	Tree        []OpsFolderNode `json:"tree,omitempty"`
	Timestamp   int64           `json:"ts"`
}

func deriveVaultOpsKey(masterKey []byte) ([]byte, error) {
	if len(masterKey) != 32 {
		return nil, fmt.Errorf("tg.opsEvent: expected 32-byte vault key, got %d", len(masterKey))
	}
	buf := make([]byte, 0, len("aerodrive-vault-ops-v1:")+len(masterKey))
	buf = append(buf, "aerodrive-vault-ops-v1:"...)
	buf = append(buf, masterKey...)
	sum := sha256.Sum256(buf)
	clear(buf)
	return sum[:], nil
}

// EncodeOpsEvent serializes an OpsEvent.
// Normal Drive -> ADOP1|<base64url-json>.
// Vault Drive  -> ADOPV1:<AES-256-GCM ciphertext> (zero plaintext).
func EncodeOpsEvent(ev OpsEvent, vaultKey []byte) (string, error) {
	ev.Version = 1
	if ev.Timestamp == 0 {
		ev.Timestamp = time.Now().Unix()
	}
	plain, err := json.Marshal(ev)
	if err != nil {
		return "", fmt.Errorf("tg.encodeOpsEvent: marshal: %w", err)
	}
	if ev.Drive != "vault" {
		return NormalOpsEventPrefix + base64.RawURLEncoding.EncodeToString(plain), nil
	}
	defer clear(plain)

	subkey, err := deriveVaultOpsKey(vaultKey)
	if err != nil {
		return "", err
	}
	defer clear(subkey)

	block, err := aes.NewCipher(subkey)
	if err != nil {
		return "", fmt.Errorf("tg.encodeOpsEvent: cipher: %w", err)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return "", fmt.Errorf("tg.encodeOpsEvent: gcm: %w", err)
	}
	nonce := make([]byte, opsEventNonceSize)
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", fmt.Errorf("tg.encodeOpsEvent: nonce: %w", err)
	}
	sealed := aead.Seal(nonce, nonce, plain, []byte(VaultOpsEventPrefix))
	return VaultOpsEventPrefix + base64.RawURLEncoding.EncodeToString(sealed), nil
}

// DecodeOpsEvent parses a Normal (ADOP1|) or Vault (ADOPV1:) OpsEvent message.
func DecodeOpsEvent(text string, vaultKey []byte) (OpsEvent, bool, error) {
	trimmed := strings.TrimSpace(text)
	if strings.HasPrefix(trimmed, NormalOpsEventPrefix) {
		raw, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(trimmed, NormalOpsEventPrefix))
		if err != nil {
			return OpsEvent{}, true, fmt.Errorf("tg.decodeOpsEvent: base64: %w", err)
		}
		var ev OpsEvent
		if err := json.Unmarshal(raw, &ev); err != nil {
			return OpsEvent{}, true, fmt.Errorf("tg.decodeOpsEvent: unmarshal: %w", err)
		}
		return ev, true, nil
	}
	if !strings.HasPrefix(trimmed, VaultOpsEventPrefix) {
		return OpsEvent{}, false, nil
	}
	subkey, err := deriveVaultOpsKey(vaultKey)
	if err != nil {
		return OpsEvent{}, true, err
	}
	defer clear(subkey)

	raw, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(trimmed, VaultOpsEventPrefix))
	if err != nil || len(raw) <= opsEventNonceSize {
		return OpsEvent{}, true, errors.New("tg.decodeOpsEvent: invalid vault ciphertext")
	}
	block, err := aes.NewCipher(subkey)
	if err != nil {
		return OpsEvent{}, true, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return OpsEvent{}, true, err
	}
	plain, err := aead.Open(nil, raw[:opsEventNonceSize], raw[opsEventNonceSize:], []byte(VaultOpsEventPrefix))
	if err != nil {
		return OpsEvent{}, true, fmt.Errorf("tg.decodeOpsEvent: decrypt: %w", err)
	}
	defer clear(plain)

	var ev OpsEvent
	if err := json.Unmarshal(plain, &ev); err != nil {
		return OpsEvent{}, true, fmt.Errorf("tg.decodeOpsEvent: unmarshal vault: %w", err)
	}
	return ev, true, nil
}

// PostOpsEvent posts a lightweight append-only OpsEvent text message into #Normal-VFS-Backups or #Vault-VFS-Backups.
func (b *GotdBlobStore) PostOpsEvent(ctx context.Context, drive string, text string) (int64, error) {
	chID := b.metaInt(ctx, MetaStorageChannelID)
	topicKey := MetaTopicNormalVFSID
	if drive == "vault" {
		topicKey = MetaTopicVaultVFSID
	}
	topicID := b.metaInt(ctx, topicKey)
	if chID == 0 || topicID == 0 {
		return 0, nil
	}
	const maxOpsChunk = 3800
	chunks := chunkOpsMessage(text, maxOpsChunk)
	var msgID int64
	err := b.runWithClient(ctx, func(runCtx context.Context, client *telegram.Client) error {
		peer, pErr := resolveChannelInputPeerWithMeta(runCtx, client.API(), b.metaDB, chID)
		if pErr != nil {
			return pErr
		}
		for _, chunk := range chunks {
			req := &tg.MessagesSendMessageRequest{
				Peer:     peer,
				RandomID: randomInt64(),
				Message:  chunk,
			}
			req.SetReplyTo(&tg.InputReplyToMessage{ReplyToMsgID: int(topicID)})
			var updates tg.UpdatesClass
			sErr := withFloodWaitRetry(runCtx, func() error {
				var e error
				updates, e = client.API().MessagesSendMessage(runCtx, req)
				return e
			})
			if sErr != nil {
				return sErr
			}
			msgID = extractSentMsgID(updates)
		}
		return nil
	})
	if err != nil {
		return 0, fmt.Errorf("tg.postOpsEvent: %w", err)
	}
	return msgID, nil
}

func chunkOpsMessage(text string, limit int) []string {
	if limit <= 0 || len(text) <= limit {
		return []string{text}
	}
	var out []string
	for len(text) > limit {
		cut := limit
		if idx := strings.LastIndexByte(text[:limit], '\n'); idx > 0 {
			cut = idx + 1
		}
		out = append(out, text[:cut])
		text = text[cut:]
	}
	if text != "" {
		out = append(out, text)
	}
	return out
}
