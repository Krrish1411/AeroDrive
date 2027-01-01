package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/krrish1411/aerodrive/backend/internal/config"
	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

func TestCompareSemver(t *testing.T) {
	cases := []struct {
		cur, lat string
		want     int
	}{
		{"0.9.0-rc1", "0.9.0-rc2", -1},
		{"0.9.0-rc1", "0.9.0", -1},
		{"0.9.0-rc1", "1.0.0", -1},
		{"0.9.0-rc1", "v0.9.0-rc1", 0},
		{"1.0.0", "1.0.0-rc1", 1},
		{"0.9.0-beta.2", "0.9.0-beta.10", -1},
		{"0.9.0-rc11", "v0.9.0-rc9", 1},
		{"0.9.0-rc9", "v0.9.0-rc11", -1},
		{"0.9.0-rc11", "v0.9.0-rc11", 0},
		{"0.9.0-beta2", "0.9.0-beta10", -1},
	}
	for _, tc := range cases {
		if got := compareSemver(tc.cur, tc.lat); got != tc.want {
			t.Fatalf("compareSemver(%q, %q) = %d, want %d", tc.cur, tc.lat, got, tc.want)
		}
	}
}

func TestBuildTailoredCommand(t *testing.T) {
	base := "https://github.com/krrish1411/AeroDrive/releases/download/v1.0.0/"
	archCmd := buildTailoredCommand("arch", "AeroDrive-1.0.0-linux-amd64.pkg.tar.zst", base+"AeroDrive-1.0.0-linux-amd64.pkg.tar.zst")
	if !strings.Contains(archCmd, "sudo pacman -U") {
		t.Fatalf("arch cmd missing pacman: %q", archCmd)
	}
	if strings.Contains(archCmd, "trap ") || !strings.HasPrefix(archCmd, "sh -c '") {
		t.Fatalf("arch cmd must use fish-safe sh -c wrapper without trap: %q", archCmd)
	}
	if got := buildTailoredCommand("deb", "AeroDrive.deb", base+"AeroDrive.deb"); !strings.Contains(got, "sudo apt install") {
		t.Fatalf("deb cmd missing apt: %q", got)
	}
	if got := buildTailoredCommand("rpm", "AeroDrive.rpm", base+"AeroDrive.rpm"); !strings.Contains(got, "sudo dnf install") {
		t.Fatalf("rpm cmd missing dnf: %q", got)
	}
	if got := buildTailoredCommand("appimage", "AeroDrive.AppImage", base+"AeroDrive.AppImage"); !strings.Contains(got, "chmod +x") {
		t.Fatalf("appimage cmd missing chmod +x: %q", got)
	}
	if got := buildTailoredCommand("android", "AeroDrive.apk", base+"AeroDrive.apk"); got != "" {
		t.Fatalf("android expected empty cmd, got %q", got)
	}
}

func TestBuildTailoredCommandFishSafe(t *testing.T) {
	cmd := buildTailoredCommand(
		"arch",
		"aerodrive-0.9.0-rc22-1-x86_64.pkg.tar.zst",
		"https://github.com/krrish1411/AeroDrive/releases/download/v0.9.0-rc22/aerodrive-0.9.0-rc22-1-x86_64.pkg.tar.zst",
	)
	if !strings.HasPrefix(cmd, "sh -c '") {
		t.Fatalf("expected fish-safe sh -c wrapper, got %q", cmd)
	}
	if strings.HasPrefix(cmd, "( TMPD=") {
		t.Fatalf("command must not start with subshell syntax incompatible with fish: %q", cmd)
	}
	stopIdx := strings.Index(cmd, "pkill -TERM -f")
	installIdx := strings.Index(cmd, "sudo pacman -U")
	if stopIdx < 0 || !strings.Contains(cmd, "aerodrive-(desktop|server)") || installIdx < 0 || stopIdx > installIdx {
		t.Fatalf("command must stop running aerodrive processes before install: %q", cmd)
	}
}

func TestHandleUpdateCheckWithMockGitHub(t *testing.T) {
	mockGH := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode([]ghRelease{
			{
				TagName:    "v1.0.0",
				Prerelease: false,
				HTMLURL:    "https://github.com/krrish1411/AeroDrive/releases/tag/v1.0.0",
				Body:       "Release notes line 1",
				Assets: []ghReleaseAsset{
					{Name: "AeroDrive-1.0.0-linux-amd64.pkg.tar.zst", BrowserDownloadURL: "https://github.com/krrish1411/AeroDrive/releases/download/v1.0.0/AeroDrive-1.0.0-linux-amd64.pkg.tar.zst"},
					{Name: "AeroDrive-1.0.0-linux-amd64.deb", BrowserDownloadURL: "https://github.com/krrish1411/AeroDrive/releases/download/v1.0.0/AeroDrive-1.0.0-linux-amd64.deb"},
					{Name: "AeroDrive-1.0.0-linux-amd64.rpm", BrowserDownloadURL: "https://github.com/krrish1411/AeroDrive/releases/download/v1.0.0/AeroDrive-1.0.0-linux-amd64.rpm"},
					{Name: "AeroDrive-1.0.0-linux-amd64.AppImage", BrowserDownloadURL: "https://github.com/krrish1411/AeroDrive/releases/download/v1.0.0/AeroDrive-1.0.0-linux-amd64.AppImage"},
				},
			},
		})
	}))
	defer mockGH.Close()

	prevURL := githubReleasesAPIURL
	githubReleasesAPIURL = mockGH.URL
	defer func() { githubReleasesAPIURL = prevURL }()

	ctx := context.Background()
	dir := t.TempDir()
	paths, _ := config.ResolvePaths(dir)
	cfg := config.DefaultConfig(paths.DataDir)
	normalDB, err := vfs.OpenNormalDB(ctx, filepath.Join(dir, "normal_vfs.db"))
	if err != nil {
		t.Fatalf("OpenNormalDB: %v", err)
	}
	defer func() { _ = normalDB.Close() }()
	vaultDB := vfs.NewVaultDB(filepath.Join(dir, "vault_vfs.vdb"))

	token, _ := GenerateLaunchToken()
	srv, err := NewServer(Deps{
		Version: "0.9.0-rc1", Token: token, Paths: paths, Config: cfg,
		NormalDB: normalDB, VaultDB: vaultDB,
	})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	addr, _ := srv.Start(0)
	defer func() {
		shCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		_ = srv.Shutdown(shCtx)
	}()

	req, _ := http.NewRequest(http.MethodGet, "http://"+addr.String()+"/api/v1/system/update-check", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("update-check failed: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d", resp.StatusCode)
	}
	var out UpdateCheckResponse
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatalf("decode failed: %v", err)
	}
	if !out.UpdateAvailable || out.LatestVersion != "1.0.0" || out.DownloadURL == "" || out.UpdateCommand == "" {
		t.Fatalf("unexpected update-check payload: %+v", out)
	}
}
