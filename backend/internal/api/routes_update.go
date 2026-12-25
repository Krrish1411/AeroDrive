package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"time"
)

var githubReleasesAPIURL = "https://api.github.com/repos/krrish1411/AeroDrive/releases?per_page=10"

// UpdateCheckResponse reports update availability and tailored install instructions.
type UpdateCheckResponse struct {
	CurrentVersion  string `json:"current_version"`
	LatestVersion   string `json:"latest_version"`
	UpdateAvailable bool   `json:"update_available"`
	IsPrerelease    bool   `json:"is_prerelease"`
	Platform        string `json:"platform"`
	PackageFormat   string `json:"package_format"`
	PackageLabel    string `json:"package_label"`
	AssetName       string `json:"asset_name,omitempty"`
	DownloadURL     string `json:"download_url,omitempty"`
	ReleaseURL      string `json:"release_url,omitempty"`
	UpdateCommand   string `json:"update_command,omitempty"`
	ReleaseNotes    string `json:"release_notes,omitempty"`
	Offline         bool   `json:"offline,omitempty"`
}

type ghReleaseAsset struct {
	Name               string `json:"name"`
	BrowserDownloadURL string `json:"browser_download_url"`
}

type ghRelease struct {
	TagName    string           `json:"tag_name"`
	Prerelease bool             `json:"prerelease"`
	Draft      bool             `json:"draft"`
	HTMLURL    string           `json:"html_url"`
	Body       string           `json:"body"`
	Assets     []ghReleaseAsset `json:"assets"`
}

func (s *Server) handleUpdateCheck(w http.ResponseWriter, r *http.Request) {
	plat, pkgFmt, pkgLabel := detectPackageFormat()
	baseResp := UpdateCheckResponse{
		CurrentVersion: s.version,
		Platform:       plat,
		PackageFormat:  pkgFmt,
		PackageLabel:   pkgLabel,
	}

	includePre := r.URL.Query().Get("include_prerelease") == "1" || strings.Contains(s.version, "-")
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, githubReleasesAPIURL, nil)
	if err != nil {
		baseResp.Offline = true
		writeJSON(w, http.StatusOK, baseResp)
		return
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "AeroDrive/"+s.version)

	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Do(req)
	if err != nil || resp.StatusCode < 200 || resp.StatusCode >= 300 {
		if resp != nil {
			_ = resp.Body.Close()
		}
		baseResp.Offline = true
		writeJSON(w, http.StatusOK, baseResp)
		return
	}
	defer func() { _ = resp.Body.Close() }()

	var releases []ghRelease
	if err := json.NewDecoder(resp.Body).Decode(&releases); err != nil {
		baseResp.Offline = true
		writeJSON(w, http.StatusOK, baseResp)
		return
	}

	var best *ghRelease
	for i := range releases {
		rel := &releases[i]
		if rel.Draft || (!includePre && rel.Prerelease) || rel.TagName == "" {
			continue
		}
		if best == nil || compareSemver(best.TagName, rel.TagName) < 0 {
			best = rel
		}
	}
	if best == nil {
		baseResp.LatestVersion = s.version
		writeJSON(w, http.StatusOK, baseResp)
		return
	}

	baseResp.LatestVersion = strings.TrimPrefix(best.TagName, "v")
	baseResp.IsPrerelease = best.Prerelease
	baseResp.ReleaseURL = best.HTMLURL
	baseResp.ReleaseNotes = best.Body
	baseResp.UpdateAvailable = compareSemver(s.version, best.TagName) < 0

	suffix := assetSuffixForFormat(pkgFmt)
	for _, a := range best.Assets {
		if suffix != "" && strings.HasSuffix(a.Name, suffix) {
			baseResp.AssetName = a.Name
			baseResp.DownloadURL = a.BrowserDownloadURL
			baseResp.UpdateCommand = buildTailoredCommand(pkgFmt, a.Name, a.BrowserDownloadURL)
			break
		}
	}
	writeJSON(w, http.StatusOK, baseResp)
}

func assetSuffixForFormat(pkgFmt string) string {
	switch pkgFmt {
	case "arch":
		return ".pkg.tar.zst"
	case "deb":
		return ".deb"
	case "rpm":
		return ".rpm"
	case "appimage":
		return ".AppImage"
	case "windows":
		return "-windows-amd64-setup.exe"
	case "android":
		return "-android-universal.apk"
	default:
		return ""
	}
}

func detectPackageFormat() (platform, pkgFormat, pkgLabel string) {
	switch runtime.GOOS {
	case "android":
		return "android", "android", "Android Universal APK (.apk)"
	case "windows":
		return "windows", "windows", "Windows x64 Installer (.exe)"
	case "linux":
		if os.Getenv("APPIMAGE") != "" {
			return "linux", "appimage", "Linux AppImage (.AppImage)"
		}
		if probePkgCmd("pacman", "-Q", "aerodrive") {
			return "linux", "arch", "Arch / CachyOS (.pkg.tar.zst)"
		}
		if probePkgCmd("dpkg", "-s", "aerodrive") {
			return "linux", "deb", "Debian / Ubuntu (.deb)"
		}
		if probePkgCmd("rpm", "-q", "aerodrive") {
			return "linux", "rpm", "Fedora / RHEL (.rpm)"
		}
		if data, err := os.ReadFile("/etc/os-release"); err == nil {
			low := strings.ToLower(string(data))
			switch {
			case strings.Contains(low, "arch") || strings.Contains(low, "cachyos") ||
				strings.Contains(low, "manjaro") || strings.Contains(low, "endeavouros"):
				return "linux", "arch", "Arch / CachyOS (.pkg.tar.zst)"
			case strings.Contains(low, "debian") || strings.Contains(low, "ubuntu") ||
				strings.Contains(low, "mint") || strings.Contains(low, "pop"):
				return "linux", "deb", "Debian / Ubuntu (.deb)"
			case strings.Contains(low, "fedora") || strings.Contains(low, "rhel") ||
				strings.Contains(low, "centos") || strings.Contains(low, "opensuse"):
				return "linux", "rpm", "Fedora / RHEL (.rpm)"
			}
		}
		return "linux", "appimage", "Linux AppImage (.AppImage)"
	default:
		return runtime.GOOS, "appimage", "Linux AppImage (.AppImage)"
	}
}

func probePkgCmd(bin string, args ...string) bool {
	if _, err := exec.LookPath(bin); err != nil {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	return exec.CommandContext(ctx, bin, args...).Run() == nil
}

func buildTailoredCommand(pkgFormat, assetName, downloadURL string) string {
	sumsURL := ""
	if idx := strings.LastIndex(downloadURL, "/"); idx > 0 {
		sumsURL = downloadURL[:idx+1] + "SHA256SUMS.txt"
	}
	verifyPrefix := fmt.Sprintf(
		`TMPD=$(mktemp -d) && trap 'rm -rf "$TMPD"' EXIT && curl -fsSL %q -o "$TMPD/%s" && curl -fsSL %q -o "$TMPD/SHA256SUMS.txt" && (cd "$TMPD" && sha256sum -c --ignore-missing SHA256SUMS.txt)`,
		downloadURL, assetName, sumsURL,
	)
	switch pkgFormat {
	case "arch":
		return fmt.Sprintf(`%s && sudo pacman -U "$TMPD/%s"`, verifyPrefix, assetName)
	case "deb":
		return fmt.Sprintf(`%s && sudo apt install "$TMPD/%s"`, verifyPrefix, assetName)
	case "rpm":
		return fmt.Sprintf(`%s && sudo dnf install "$TMPD/%s"`, verifyPrefix, assetName)
	case "appimage":
		return fmt.Sprintf(`%s && mv "$TMPD/%s" ./%q && chmod +x ./%q && ./%q`, verifyPrefix, assetName, assetName, assetName, assetName)
	default:
		return ""
	}
}

// compareSemver returns -1 if current < latest, 0 if equal, and +1 if current > latest.
func compareSemver(current, latest string) int {
	cmaj, cmin, cpat, cpre := parseSemver(current)
	lmaj, lmin, lpat, lpre := parseSemver(latest)
	for _, pair := range [][2]int{{cmaj, lmaj}, {cmin, lmin}, {cpat, lpat}} {
		if pair[0] < pair[1] {
			return -1
		}
		if pair[0] > pair[1] {
			return 1
		}
	}
	if cpre == lpre {
		return 0
	}
	if cpre == "" {
		return 1
	}
	if lpre == "" {
		return -1
	}
	return comparePrerelease(cpre, lpre)
}

func parseSemver(v string) (major, minor, patch int, pre string) {
	s := strings.TrimPrefix(strings.TrimSpace(v), "v")
	if idx := strings.IndexByte(s, '-'); idx >= 0 {
		pre = s[idx+1:]
		s = s[:idx]
	}
	parts := strings.Split(s, ".")
	if len(parts) > 0 {
		major, _ = strconv.Atoi(parts[0])
	}
	if len(parts) > 1 {
		minor, _ = strconv.Atoi(parts[1])
	}
	if len(parts) > 2 {
		patch, _ = strconv.Atoi(parts[2])
	}
	return major, minor, patch, pre
}

func comparePrerelease(a, b string) int {
	pa := strings.Split(a, ".")
	pb := strings.Split(b, ".")
	n := min(len(pa), len(pb))
	for i := 0; i < n; i++ {
		if pa[i] == pb[i] {
			continue
		}
		na, ea := strconv.Atoi(pa[i])
		nb, eb := strconv.Atoi(pb[i])
		if ea == nil && eb == nil {
			if na < nb {
				return -1
			}
			return 1
		}
		if pa[i] < pb[i] {
			return -1
		}
		return 1
	}
	if len(pa) < len(pb) {
		return -1
	}
	if len(pa) > len(pb) {
		return 1
	}
	return 0
}
