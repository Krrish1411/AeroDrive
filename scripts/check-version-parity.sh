#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
cd "$ROOT"

read_json_ver() {
  node -e "const fs = require('fs'); const d = JSON.parse(fs.readFileSync(process.argv[1],'utf8')); console.log(process.argv[2].split('.').reduce((o,k)=>o?.[k], d) || '');" "$1" "$2"
}

REF_VER="$(read_json_ver frontend/package.json version)"
LOCK_VER="$(read_json_ver frontend/package-lock.json version)"
LOCK_ROOT_VER="$(node -e "const fs=require('fs');const d=JSON.parse(fs.readFileSync('frontend/package-lock.json','utf8'));console.log(d.packages?.['']?.version||'');")"
WAILS_VER="$(read_json_ver desktop/wails.json info.productVersion)"

FAIL=0
check_eq() {
  local label="$1"
  local actual="$2"
  if [ "$actual" = "$REF_VER" ]; then
    echo "OK   ${label}: ${actual}"
  else
    echo "FAIL ${label}: '${actual}' != '${REF_VER}'"
    FAIL=1
  fi
}

echo "Reference version (frontend/package.json): ${REF_VER}"
check_eq "frontend/package-lock.json" "$LOCK_VER"
check_eq "frontend/package-lock.json packages[\"\"]" "$LOCK_ROOT_VER"
check_eq "desktop/wails.json" "$WAILS_VER"

if [ -f frontend/src/lib/version.ts ]; then
  TS_VER="$(grep -oE 'APP_VERSION\s*=\s*["'\''][^"'\'']+' frontend/src/lib/version.ts | sed -E 's/.*["'\'']//' | head -n1 || true)"
  check_eq "frontend/src/lib/version.ts" "$TS_VER"
fi

if [ -f backend/internal/config/version.go ]; then
  GO_VER="$(grep -oE 'AppVersion\s*=\s*"[^"]+' backend/internal/config/version.go | sed -E 's/.*"//' | head -n1 || true)"
  check_eq "backend/internal/config/version.go" "$GO_VER"
fi

if [ -f android/app/build.gradle ]; then
  AG_VER="$(grep -oE 'versionName\s+"[^"]+' android/app/build.gradle | sed -E 's/.*"//' | head -n1 || true)"
  check_eq "android/app/build.gradle" "$AG_VER"
  AG_CODE="$(grep -oE 'versionCode\s+[0-9]+' android/app/build.gradle | awk '{print $2}' | head -n1 || true)"
  if [ -n "$AG_CODE" ] && [ "$AG_CODE" -gt 0 ] 2>/dev/null; then
    echo "OK   android/app/build.gradle versionCode: ${AG_CODE}"
  else
    echo "FAIL android/app/build.gradle versionCode: '${AG_CODE}' (must be positive integer)"
    FAIL=1
  fi
fi

if [ -f packaging/windows/aerodrive.nsi ]; then
  NSI_VER="$(grep -oE '!define VERSION "[^"]+' packaging/windows/aerodrive.nsi | sed -E 's/.*"//' | head -n1 || true)"
  check_eq "packaging/windows/aerodrive.nsi" "$NSI_VER"
fi

if [ -f SECURITY.md ]; then
  SEC_VER="$(grep -oE '^\| `[0-9]+\.[0-9]+\.[0-9]+[^`*]*`' SECURITY.md | sed -E 's/.*`([^`]+)`.*/\1/' | head -n1 || true)"
  check_eq "SECURITY.md" "$SEC_VER"
fi

if [ -f website/src/hooks/useGitHubRelease.ts ]; then
  WEB_VER="$(grep -oE "const ver = '[^']+'" website/src/hooks/useGitHubRelease.ts | sed -E "s/.*'([^']+)'/\1/" | head -n1 || true)"
  check_eq "website/src/hooks/useGitHubRelease.ts" "$WEB_VER"
fi

if [ -f website/package.json ]; then
  WEB_PKG_VER="$(read_json_ver website/package.json version)"
  check_eq "website/package.json" "$WEB_PKG_VER"
fi

if [ -f website/package-lock.json ]; then
  WEB_LOCK_VER="$(read_json_ver website/package-lock.json version)"
  WEB_LOCK_ROOT_VER="$(node -e "const fs=require('fs');const d=JSON.parse(fs.readFileSync('website/package-lock.json','utf8'));console.log(d.packages?.['']?.version||'');")"
  check_eq "website/package-lock.json" "$WEB_LOCK_VER"
  check_eq "website/package-lock.json packages[\"\"]" "$WEB_LOCK_ROOT_VER"
fi

if [ -f .github/workflows/release.yml ]; then
  REL_VER="$(grep -oE 'default:\s*v[0-9]+\.[0-9]+\.[0-9]+[^[:space:]]*' .github/workflows/release.yml | sed -E 's/.*default:\s*v//' | head -n1 || true)"
  check_eq ".github/workflows/release.yml" "$REL_VER"
fi

if [ "$FAIL" -ne 0 ]; then
  echo "Version parity check FAILED."
  exit 1
fi
echo "Version parity check PASSED."
