package config

import (
	"os"
	"testing"
)

func TestConfigLoadFallsBackOnCorruptJSONAndPreservesGoodBak(t *testing.T) {
	dir := t.TempDir()
	paths := Paths{DataDir: dir}
	cfg := DefaultConfig(dir)
	cfg.RAMCapMB = 512
	if err := Save(paths, cfg); err != nil {
		t.Fatalf("save initial: %v", err)
	}
	// Trigger creation of .bak containing valid JSON.
	cfg.RAMCapMB = 384
	if err := Save(paths, cfg); err != nil {
		t.Fatalf("save second: %v", err)
	}
	// Corrupt primary config.json with non-empty invalid JSON.
	if err := os.WriteFile(paths.ConfigFile(), []byte("{not-valid-json"), 0o600); err != nil {
		t.Fatalf("corrupt config: %v", err)
	}
	loaded, err := Load(paths)
	if err != nil {
		t.Fatalf("expected Load to fall back to .bak, got %v", err)
	}
	if loaded.RAMCapMB != 512 {
		t.Fatalf("expected fallback RAMCapMB=512, got %d", loaded.RAMCapMB)
	}
	// Saving over a corrupt primary must NOT overwrite the valid .bak.
	cfg.RAMCapMB = 256
	if err := Save(paths, cfg); err != nil {
		t.Fatalf("save recovery: %v", err)
	}
	bakRaw, err := os.ReadFile(paths.ConfigFile() + ".bak")
	if err != nil || len(bakRaw) == 0 || string(bakRaw) == "{not-valid-json" {
		t.Fatalf("expected valid .bak preserved, got %q err=%v", string(bakRaw), err)
	}
}
