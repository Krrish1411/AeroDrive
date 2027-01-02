package api

import (
	"fmt"
	"os"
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
		escapedAsset := regexp.QuoteMeta(assetName)
		return fmt.Sprintf(
			`powershell -NoProfile -Command "$ErrorActionPreference='Stop'; $d=Join-Path $env:TEMP '%s'; $s=Join-Path $env:TEMP 'SHA256SUMS.txt'; try { Invoke-WebRequest -Uri '%s' -OutFile $d; Invoke-WebRequest -Uri '%s' -OutFile $s; $pat='^[0-9a-fA-F]{64}\s+\*?%s$'; $line=(Select-String -Path $s -Pattern $pat | Select-Object -First 1).Line; if(-not $line){throw 'Checksum entry not found'}; $exp=($line -split '\s+')[0].ToLower(); $got=(Get-FileHash $d -Algorithm SHA256).Hash.ToLower(); if($got -ne $exp){Remove-Item $d -Force -ErrorAction SilentlyContinue; throw 'SHA256 mismatch'}; Write-Host 'Verified and launching' $d; Start-Process -FilePath $d } finally { Remove-Item $s -Force -ErrorAction SilentlyContinue }"`,
			assetName, downloadURL, sumsURL, escapedAsset,
		)
	}
	qAsset := shellSingleQuote(assetName)
	qURL := shellSingleQuote(downloadURL)
	qSums := shellSingleQuote(sumsURL)
	var preCheck, installCmd string
	switch pkgFormat {
	case "arch":
		installCmd = fmt.Sprintf(`sudo pacman -U "$TMPD/"%s`, qAsset)
	case "deb":
		installCmd = fmt.Sprintf(`sudo apt install "$TMPD/"%s`, qAsset)
	case "rpm":
		installCmd = fmt.Sprintf(`sudo dnf install "$TMPD/"%s`, qAsset)
	case "appimage":
		defaultDest := fmt.Sprintf(`$HOME/Downloads/%s`, qAsset)
		if cur := strings.TrimSpace(os.Getenv("APPIMAGE")); cur != "" {
			defaultDest = shellSingleQuote(cur)
		}
		targetExpr := fmt.Sprintf(`DEST="${APPIMAGE:-%s}"`, defaultDest)
		preCheck = targetExpr + ` && DESTDIR=$(dirname "$DEST") && mkdir -p "$DESTDIR" && [ -w "$DESTDIR" ] && `
		installCmd = `mv "$TMPD/"` + qAsset + ` "$DEST" && chmod +x "$DEST" && "$DEST"`
	default:
		return ""
	}
	inner := fmt.Sprintf(
		`TMPD=$(mktemp -d) && %scurl -fsSL %s -o "$TMPD/"%s && curl -fsSL %s -o "$TMPD/SHA256SUMS.txt" && awk -v f=%s '$2 == f || $2 == "*" f { print; found=1; exit } END { exit !found }' "$TMPD/SHA256SUMS.txt" | (cd "$TMPD" && sha256sum -c -) && { pkill -TERM -f '(^|/)aerodrive-(desktop|server)([[:space:]]|$)' 2>/dev/null || true; i=0; while [ "$i" -lt 30 ] && pgrep -f '(^|/)aerodrive-(desktop|server)([[:space:]]|$)' >/dev/null 2>&1; do sleep 0.5; i=$((i+1)); done; %s; }; rc=$?; rm -rf "$TMPD"; exit $rc`,
		preCheck, qURL, qAsset, qSums, qAsset, installCmd,
	)
	return fmt.Sprintf("sh -c %s", shellSingleQuote(inner))
}
