package api

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"
)

var (
	githubReleasesAPIURL  = "https://api.github.com/repos/krrish1411/AeroDrive/releases?per_page=10"
	githubReleasesAtomURL = "https://github.com/krrish1411/AeroDrive/releases.atom"
)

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
	ErrorReason     string `json:"error_reason,omitempty"`
}

type ghAtomFeed struct {
	Entries []ghAtomEntry `xml:"entry"`
}

type ghAtomEntry struct {
	Title string     `xml:"title"`
	Link  ghAtomLink `xml:"link"`
}

type ghAtomLink struct {
	Href string `xml:"href,attr"`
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
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	client := &http.Client{Timeout: 10 * time.Second}
	tryAtomFallback := func(apiReason string, networkErr bool) {
		if atomRel, ok := fetchLatestReleaseFromAtom(ctx, client, s.version, includePre); ok {
			applyReleaseToResp(&baseResp, s.version, pkgFmt, atomRel)
			writeJSON(w, http.StatusOK, baseResp)
			return
		}
		baseResp.ErrorReason = apiReason
		if networkErr {
			baseResp.Offline = true
		}
		writeJSON(w, http.StatusOK, baseResp)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, githubReleasesAPIURL, nil)
	if err != nil {
		tryAtomFallback("request_init_failed", true)
		return
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "AeroDrive/"+s.version)

	resp, err := client.Do(req)
	if err != nil {
		tryAtomFallback("network_error", true)
		return
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		code := resp.StatusCode
		_ = resp.Body.Close()
		isRateLimit := code == http.StatusForbidden || code == http.StatusTooManyRequests
		tryAtomFallback(fmt.Sprintf("github_http_%d", code), !isRateLimit)
		return
	}
	defer func() { _ = resp.Body.Close() }()

	var releases []ghRelease
	if err := json.NewDecoder(resp.Body).Decode(&releases); err != nil {
		tryAtomFallback("invalid_github_json", false)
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
	applyReleaseToResp(&baseResp, s.version, pkgFmt, best)
	writeJSON(w, http.StatusOK, baseResp)
}

func applyReleaseToResp(baseResp *UpdateCheckResponse, currentVersion, pkgFmt string, best *ghRelease) {
	baseResp.LatestVersion = strings.TrimPrefix(best.TagName, "v")
	baseResp.IsPrerelease = best.Prerelease
	baseResp.ReleaseURL = best.HTMLURL
	baseResp.ReleaseNotes = best.Body
	baseResp.UpdateAvailable = compareSemver(currentVersion, best.TagName) < 0
	suffix := assetSuffixForFormat(pkgFmt)
	for _, a := range best.Assets {
		if suffix != "" && strings.HasSuffix(a.Name, suffix) {
			baseResp.AssetName = a.Name
			baseResp.DownloadURL = a.BrowserDownloadURL
			baseResp.UpdateCommand = buildTailoredCommand(pkgFmt, a.Name, a.BrowserDownloadURL)
			break
		}
	}
}

func fetchLatestReleaseFromAtom(ctx context.Context, client *http.Client, version string, includePre bool) (*ghRelease, bool) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, githubReleasesAtomURL, nil)
	if err != nil {
		return nil, false
	}
	req.Header.Set("User-Agent", "AeroDrive/"+version)
	resp, err := client.Do(req)
	if err != nil || resp.StatusCode < 200 || resp.StatusCode >= 300 {
		if resp != nil {
			_ = resp.Body.Close()
		}
		return nil, false
	}
	defer func() { _ = resp.Body.Close() }()
	var feed ghAtomFeed
	if err := xml.NewDecoder(resp.Body).Decode(&feed); err != nil {
		return nil, false
	}
	var best *ghRelease
	for _, ent := range feed.Entries {
		tag := strings.TrimSpace(ent.Title)
		if idx := strings.LastIndex(ent.Link.Href, "/tag/"); idx >= 0 {
			tag = strings.TrimSpace(ent.Link.Href[idx+5:])
		}
		if tag == "" {
			continue
		}
		isPre := strings.Contains(tag, "-")
		if !includePre && isPre {
			continue
		}
		rel := &ghRelease{
			TagName:    tag,
			Prerelease: isPre,
			HTMLURL:    "https://github.com/krrish1411/AeroDrive/releases/tag/" + tag,
			Assets: []ghReleaseAsset{
				{Name: "AeroDrive-" + strings.TrimPrefix(tag, "v") + "-linux-amd64.pkg.tar.zst", BrowserDownloadURL: "https://github.com/krrish1411/AeroDrive/releases/download/" + tag + "/AeroDrive-" + strings.TrimPrefix(tag, "v") + "-linux-amd64.pkg.tar.zst"},
				{Name: "AeroDrive-" + strings.TrimPrefix(tag, "v") + "-linux-amd64.deb", BrowserDownloadURL: "https://github.com/krrish1411/AeroDrive/releases/download/" + tag + "/AeroDrive-" + strings.TrimPrefix(tag, "v") + "-linux-amd64.deb"},
				{Name: "AeroDrive-" + strings.TrimPrefix(tag, "v") + "-linux-amd64.rpm", BrowserDownloadURL: "https://github.com/krrish1411/AeroDrive/releases/download/" + tag + "/AeroDrive-" + strings.TrimPrefix(tag, "v") + "-linux-amd64.rpm"},
				{Name: "AeroDrive-" + strings.TrimPrefix(tag, "v") + "-linux-amd64.AppImage", BrowserDownloadURL: "https://github.com/krrish1411/AeroDrive/releases/download/" + tag + "/AeroDrive-" + strings.TrimPrefix(tag, "v") + "-linux-amd64.AppImage"},
				{Name: "AeroDrive-" + strings.TrimPrefix(tag, "v") + "-windows-amd64-setup.exe", BrowserDownloadURL: "https://github.com/krrish1411/AeroDrive/releases/download/" + tag + "/AeroDrive-" + strings.TrimPrefix(tag, "v") + "-windows-amd64-setup.exe"},
				{Name: "AeroDrive-" + strings.TrimPrefix(tag, "v") + "-android-universal.apk", BrowserDownloadURL: "https://github.com/krrish1411/AeroDrive/releases/download/" + tag + "/AeroDrive-" + strings.TrimPrefix(tag, "v") + "-android-universal.apk"},
			},
		}
		if best == nil || compareSemver(best.TagName, rel.TagName) < 0 {
			best = rel
		}
	}
	return best, best != nil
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
	var installCmd string
	switch pkgFormat {
	case "arch":
		installCmd = fmt.Sprintf(`sudo pacman -U "$TMPD/%s"`, assetName)
	case "deb":
		installCmd = fmt.Sprintf(`sudo apt install "$TMPD/%s"`, assetName)
	case "rpm":
		installCmd = fmt.Sprintf(`sudo dnf install "$TMPD/%s"`, assetName)
	case "appimage":
		installCmd = fmt.Sprintf(`mv "$TMPD/%s" "./%s" && chmod +x "./%s" && "./%s"`, assetName, assetName, assetName, assetName)
	default:
		return ""
	}
	inner := fmt.Sprintf(
		`TMPD=$(mktemp -d) && curl -fsSL "%s" -o "$TMPD/%s" && curl -fsSL "%s" -o "$TMPD/SHA256SUMS.txt" && grep -F "  %s" "$TMPD/SHA256SUMS.txt" | (cd "$TMPD" && sha256sum -c -) && { pkill -TERM -x aerodrive-desktop 2>/dev/null || true; pkill -TERM -x aerodrive 2>/dev/null || true; sleep 1; %s; }; rc=$?; rm -rf "$TMPD"; exit $rc`,
		downloadURL, assetName, sumsURL, assetName, installCmd,
	)
	return fmt.Sprintf("sh -c '%s'", strings.ReplaceAll(inner, "'", "'\\''"))
}
