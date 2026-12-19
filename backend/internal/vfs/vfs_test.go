package vfs

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestNormalDBWALAndRootSeed(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "normal_vfs.db")
	ndb, err := OpenNormalDB(ctx, dbPath)
	if err != nil {
		t.Fatalf("OpenNormalDB failed: %v", err)
	}
	defer func() { _ = ndb.Close() }()

	var mode string
	if err := ndb.DB().QueryRowContext(ctx, "PRAGMA journal_mode;").Scan(&mode); err != nil {
		t.Fatalf("pragma journal_mode failed: %v", err)
	}
	if mode != "wal" {
		t.Fatalf("expected WAL mode, got %q", mode)
	}

	var name string
	if err := ndb.DB().QueryRowContext(ctx, "SELECT name FROM nodes WHERE id = ?", NormalRootID).Scan(&name); err != nil {
		t.Fatalf("root node missing: %v", err)
	}
	if name != NormalRootName {
		t.Fatalf("expected root name %q, got %q", NormalRootName, name)
	}
}

func TestVaultDBLockedAndRoundTripEncryption(t *testing.T) {
	ctx := context.Background()
	vdbPath := filepath.Join(t.TempDir(), "vault_vfs.vdb")
	vdb := NewVaultDB(vdbPath)

	if _, err := vdb.DB(); !errors.Is(err, ErrVaultLocked) {
		t.Fatalf("expected ErrVaultLocked, got %v", err)
	}

	key := bytes.Repeat([]byte{0x42}, 32)
	if err := vdb.Unlock(ctx, key); err != nil {
		t.Fatalf("Unlock failed: %v", err)
	}

	db, err := vdb.DB()
	if err != nil {
		t.Fatalf("DB() while unlocked failed: %v", err)
	}
	now := time.Now().Unix()
	secretName := "SUPER_SECRET_PASSPORT_SCAN.pdf"
	_, err = db.ExecContext(ctx, `
INSERT INTO nodes (id, parent_id, name, node_type, category, size_bytes, created_at, updated_at)
VALUES ('sec-1', ?, ?, 'file', 'doc', 1024, ?, ?)`, VaultRootID, secretName, now, now)
	if err != nil {
		t.Fatalf("insert secret node failed: %v", err)
	}

	if err := vdb.Persist(ctx, key); err != nil {
		t.Fatalf("Persist failed: %v", err)
	}
	raw, err := os.ReadFile(vdbPath)
	if err != nil {
		t.Fatalf("read vdb failed: %v", err)
	}
	if bytes.Contains(raw, []byte(secretName)) {
		t.Fatalf("plaintext vault filename leaked in vault_vfs.vdb")
	}

	_ = vdb.Lock()
	if _, err := vdb.DB(); !errors.Is(err, ErrVaultLocked) {
		t.Fatalf("expected ErrVaultLocked after Lock, got %v", err)
	}

	wrongKey := bytes.Repeat([]byte{0x99}, 32)
	if err := vdb.Unlock(ctx, wrongKey); !errors.Is(err, ErrVaultCorrupted) {
		t.Fatalf("expected ErrVaultCorrupted on wrong key, got %v", err)
	}
	if _, err := os.Stat(vdbPath); err != nil {
		t.Fatalf("vdb file must not be deleted on failed unlock: %v", err)
	}

	if err := vdb.Unlock(ctx, key); err != nil {
		t.Fatalf("re-unlock with correct key failed: %v", err)
	}
	db, _ = vdb.DB()
	var gotName string
	if err := db.QueryRowContext(ctx, "SELECT name FROM nodes WHERE id = 'sec-1'").Scan(&gotName); err != nil {
		t.Fatalf("query restored secret node failed: %v", err)
	}
	if gotName != secretName {
		t.Fatalf("expected %q, got %q", secretName, gotName)
	}
	_ = vdb.Lock()
}

func TestTenThousandNodesQuerySpeedAndZstdRatio(t *testing.T) {
	ctx := context.Background()
	ndb, err := OpenNormalDB(ctx, filepath.Join(t.TempDir(), "bench.db"))
	if err != nil {
		t.Fatalf("OpenNormalDB failed: %v", err)
	}
	defer func() { _ = ndb.Close() }()

	tx, err := ndb.DB().BeginTx(ctx, nil)
	if err != nil {
		t.Fatalf("begin tx failed: %v", err)
	}
	stmt, err := tx.PrepareContext(ctx, `
INSERT INTO nodes (id, parent_id, name, node_type, mime_type, category, size_bytes, is_trashed, created_at, updated_at)
VALUES (?, ?, ?, 'file', 'image/jpeg', 'photo', 4096, 0, ?, ?)`)
	if err != nil {
		t.Fatalf("prepare failed: %v", err)
	}
	now := time.Now().Unix()
	const count = 10_000
	for i := 0; i < count; i++ {
		if _, err := stmt.ExecContext(ctx, fmt.Sprintf("n-%05d", i), NormalRootID, fmt.Sprintf("photo_%05d.jpg", i), now, now); err != nil {
			t.Fatalf("insert node %d failed: %v", i, err)
		}
	}
	_ = stmt.Close()
	if err := tx.Commit(); err != nil {
		t.Fatalf("commit failed: %v", err)
	}

	start := time.Now()
	rows, err := ndb.DB().QueryContext(ctx, `
SELECT id, name FROM nodes
WHERE parent_id = ? AND is_trashed = 0 AND name > ?
ORDER BY name ASC LIMIT 200`, NormalRootID, "photo_05000.jpg")
	if err != nil {
		t.Fatalf("paginated query failed: %v", err)
	}
	got := 0
	for rows.Next() {
		got++
	}
	_ = rows.Close()
	elapsed := time.Since(start)
	if got != 200 {
		t.Fatalf("expected 200 rows, got %d", got)
	}
	if elapsed > 15*time.Millisecond {
		t.Fatalf("10k indexed page query too slow: %v (want < 15ms)", elapsed)
	}

	compressed, err := CompressSnapshot(ctx, ndb.DB())
	if err != nil {
		t.Fatalf("CompressSnapshot failed: %v", err)
	}
	raw, err := DecompressSnapshot(compressed)
	if err != nil {
		t.Fatalf("DecompressSnapshot failed: %v", err)
	}
	ratio := 100.0 * (1.0 - float64(len(compressed))/float64(len(raw)))
	t.Logf("10k query: %v | raw=%d B zstd=%d B reduction=%.1f%%", elapsed, len(raw), len(compressed), ratio)
	if ratio < 65.0 {
		t.Fatalf("expected >= 65%% zstd reduction, got %.1f%%", ratio)
	}
}
