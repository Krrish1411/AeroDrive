package tg

import "testing"

func TestPullSkipsOverwriteWhenRestoreOverrideActive(t *testing.T) {
	if !shouldSkipNormalPull(false, true) {
		t.Fatalf("expected normal pull to be skipped when restore_override_normal=1 and force=false")
	}
	if shouldSkipNormalPull(true, true) {
		t.Fatalf("expected forced normal pull to proceed even when restore_override_normal=1")
	}
	if shouldSkipNormalPull(false, false) {
		t.Fatalf("expected normal pull to proceed when restore_override_normal=0")
	}

	if shouldPullVaultSnapshot(false, false, true, 1, "/tmp/vault.vdb") {
		t.Fatalf("expected vault pull to be skipped when restore_override_vault=1")
	}
	if shouldPullVaultSnapshot(false, true, false, 1, "/tmp/vault.vdb") {
		t.Fatalf("expected vault pull to be skipped when dirty_vault=1")
	}
	if shouldPullVaultSnapshot(true, false, false, 1, "/tmp/vault.vdb") {
		t.Fatalf("expected vault pull to be skipped when vault is unlocked")
	}
	if !shouldPullVaultSnapshot(false, false, false, 1, "/tmp/vault.vdb") {
		t.Fatalf("expected vault pull to proceed when locked, clean, and no restore override is active")
	}
}
