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
	BatchIdx    int             `json:"bi,omitempty"`
	BatchTot    int             `json:"bt,omitempty"`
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

// EncodeOpsEventChunked serializes an OpsEvent into one or more self-contained,
// independently decodable messages each <= maxLen bytes (defaults to 3800).
// Oversized mkdir_tree events are split across ev.Tree batches rather than slicing base64url strings.
func EncodeOpsEventChunked(ev OpsEvent, vaultKey []byte, maxLen int) ([]string, error) {
	if maxLen <= 0 {
		maxLen = 3800
	}
	single, err := EncodeOpsEvent(ev, vaultKey)
	if err != nil {
		return nil, err
	}
	if len(single) <= maxLen || len(ev.Tree) <= 1 {
		return []string{single}, nil
	}
	var batches [][]OpsFolderNode
	var batch []OpsFolderNode
	for _, node := range ev.Tree {
		candidate := append(batch, node)
		part := ev
		part.Tree = candidate
		part.BatchIdx = 99
		part.BatchTot = 99
		enc, eErr := EncodeOpsEvent(part, vaultKey)
		if eErr != nil {
			return nil, eErr
		}
		if len(enc) > maxLen && len(batch) > 0 {
			batches = append(batches, batch)
			batch = []OpsFolderNode{node}
		} else {
			batch = candidate
		}
	}
	if len(batch) > 0 {
		batches = append(batches, batch)
	}
	out := make([]string, 0, len(batches))
	for i, b := range batches {
		part := ev
		part.Tree = b
		part.BatchIdx = i
		part.BatchTot = len(batches)
		enc, eErr := EncodeOpsEvent(part, vaultKey)
		if eErr != nil {
			return nil, eErr
		}
		out = append(out, enc)
	}
	return out, nil
}

// PostOpsEventWithKey chunks ev before encrypting each chunk (supports oversized Vault ADOPV1 events).
func (b *GotdBlobStore) PostOpsEventWithKey(ctx context.Context, drive string, ev OpsEvent, vaultKey []byte) (int64, error) {
	if drive != "" {
		ev.Drive = drive
	}
	const maxOpsChunk = 3800
	chunks, err := EncodeOpsEventChunked(ev, vaultKey, maxOpsChunk)
	if err != nil {
		return 0, fmt.Errorf("tg.postOpsEventWithKey: encode: %w", err)
	}
	return b.sendOpsEventChunks(ctx, ev.Drive, chunks)
}

// PostOpsEvent posts a lightweight append-only OpsEvent text message into #Normal-VFS-Backups or #Vault-VFS-Backups.
func (b *GotdBlobStore) PostOpsEvent(ctx context.Context, drive string, text string) (int64, error) {
	const maxOpsChunk = 3800
	chunks := []string{text}
	if len(text) > maxOpsChunk {
		if strings.HasPrefix(strings.TrimSpace(text), VaultOpsEventPrefix) {
			return 0, fmt.Errorf("tg.postOpsEvent: encrypted vault payload exceeds %d bytes (%d); use PostOpsEventWithKey", maxOpsChunk, len(text))
		}
		if ev, ok, dErr := DecodeOpsEvent(text, nil); ok && dErr == nil && len(ev.Tree) > 1 {
			split, sErr := EncodeOpsEventChunked(ev, nil, maxOpsChunk)
			if sErr != nil {
				return 0, fmt.Errorf("tg.postOpsEvent: chunk tree: %w", sErr)
			}
			chunks = split
		} else {
			return 0, fmt.Errorf("tg.postOpsEvent: payload exceeds %d bytes (%d); split with EncodeOpsEventChunked", maxOpsChunk, len(text))
		}
	}
	return b.sendOpsEventChunks(ctx, drive, chunks)
}

func (b *GotdBlobStore) sendOpsEventChunks(ctx context.Context, drive string, chunks []string) (int64, error) {
	chID := b.metaInt(ctx, MetaStorageChannelID)
	topicKey := MetaTopicNormalVFSID
	if drive == "vault" {
		topicKey = MetaTopicVaultVFSID
	}
	topicID := b.metaInt(ctx, topicKey)
	if chID == 0 || topicID == 0 {
		return 0, nil
	}
	var sentIDs []int
	var msgID int64
	err := b.runWithUserClient(ctx, func(runCtx context.Context, client *telegram.Client) error {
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
				if len(sentIDs) > 0 {
					_ = b.DeleteMessages(context.WithoutCancel(ctx), chID, sentIDs)
				}
				return sErr
			}
			id := extractSentMsgID(updates)
			if id > 0 {
				sentIDs = append(sentIDs, int(id))
			}
			msgID = id
		}
		return nil
	})
	if err != nil {
		return 0, fmt.Errorf("tg.postOpsEvent: %w", err)
	}
	return msgID, nil
}
