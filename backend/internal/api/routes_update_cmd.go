package api

import (
	"fmt"
	"regexp"
	"strings"
)

var safeAssetNameRe = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)

func validateReleaseAsset(assetName, downloadURL string) bool {
	if !safeAssetNameRe.MatchString(assetName) || strings.Contains(assetName, "..") {
		return false
	}
	low := strings.ToLower(downloadURL)
	if !strings.HasPrefix(low, "https://github.com/krrish1411/aerodrive/releases/download/") {
		return false
	}
	if strings.ContainsAny(downloadURL, " \t\r\n'\"`$;|&") {
		return false
	}
	return true
}

func shellSingleQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "'\\''") + "'"
}

func buildTailoredCommand(pkgFormat, assetName, downloadURL string) string {
	if !validateReleaseAsset(assetName, downloadURL) {
		return ""
	}
	sumsURL := ""
	if idx := strings.LastIndex(downloadURL, "/"); idx > 0 {
		sumsURL = downloadURL[:idx+1] + "SHA256SUMS.txt"
	}
	if pkgFormat == "windows" {
		return fmt.Sprintf(
			`powershell -NoProfile -Command "$d=Join-Path $env:TEMP '%s'; Invoke-WebRequest -Uri '%s' -OutFile $d; Write-Host 'Downloaded to' $d"`,
			assetName, downloadURL,
		)
	}
	qAsset := shellSingleQuote(assetName)
	qURL := shellSingleQuote(downloadURL)
	qSums := shellSingleQuote(sumsURL)
	var installCmd string
	switch pkgFormat {
	case "arch":
		installCmd = fmt.Sprintf(`sudo pacman -U "$TMPD/"%s`, qAsset)
	case "deb":
		installCmd = fmt.Sprintf(`sudo apt install "$TMPD/"%s`, qAsset)
	case "rpm":
		installCmd = fmt.Sprintf(`sudo dnf install "$TMPD/"%s`, qAsset)
	case "appimage":
		installCmd = fmt.Sprintf(`mv "$TMPD/"%s ./%s && chmod +x ./%s && ./%s`, qAsset, qAsset, qAsset, qAsset)
	default:
		return ""
	}
	inner := fmt.Sprintf(
		`TMPD=$(mktemp -d) && curl -fsSL %s -o "$TMPD/"%s && curl -fsSL %s -o "$TMPD/SHA256SUMS.txt" && grep -F "  "%s "$TMPD/SHA256SUMS.txt" | (cd "$TMPD" && sha256sum -c -) && { pkill -TERM -f '(^|/)aerodrive-(desktop|server)([[:space:]]|$)' 2>/dev/null || true; sleep 1; %s; }; rc=$?; rm -rf "$TMPD"; exit $rc`,
		qURL, qAsset, qSums, qAsset, installCmd,
	)
	return fmt.Sprintf("sh -c %s", shellSingleQuote(inner))
}
