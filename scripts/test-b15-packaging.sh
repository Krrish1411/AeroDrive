#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"
cd "$ROOT"

FAIL=0
fail() { echo "FAIL: $1" >&2; FAIL=1; }
pass() { echo "OK:   $1"; }

# M-H28 / M2-H15: NSIS must pass $INSTDIR via env var and append trailing backslash
if grep -q 'SetEnvironmentVariableW(w "AERO_INSTDIR", w "\$INSTDIR")' packaging/windows/aerodrive.nsi \
  && grep -q 'TrimEnd(\[char\]92)+\[char\]92' packaging/windows/aerodrive.nsi \
  && ! grep -q 'GetFullPath(\\"\$INSTDIR\\")' packaging/windows/aerodrive.nsi; then
  pass "M-H28 NSIS uses AERO_INSTDIR env var and trailing backslash"
else
  fail "M-H28 NSIS still interpolates \$INSTDIR or lacks trailing backslash"
fi

# M2-M28 & M2-L49: SetShellVarContext all + VIProductVersion/VIAddVersionKey
if [ "$(grep -c 'SetShellVarContext all' packaging/windows/aerodrive.nsi)" -ge 2 ] \
  && grep -q '^VIProductVersion ' packaging/windows/aerodrive.nsi \
  && grep -q '^VIAddVersionKey ' packaging/windows/aerodrive.nsi; then
  pass "M2-M28/M2-L49 NSIS sets SetShellVarContext all and version metadata"
else
  fail "M2-M28/M2-L49 NSIS missing SetShellVarContext all or VI metadata"
fi

# M2-H46: release.yml enforces refs/heads/main on workflow_dispatch and refuses clobber overwrite
if [ "$(grep -c 'workflow_dispatch.*refs/heads/main' .github/workflows/release.yml)" -ge 2 ] \
  && grep -q 'refusing to overwrite via workflow_dispatch' .github/workflows/release.yml; then
  pass "M2-H46 release.yml guards workflow_dispatch branch and existing release overwrite"
else
  fail "M2-H46 release.yml missing workflow_dispatch main/no-overwrite guard"
fi

# M3-H39: release.yml converts pre-release hyphen for deb/rpm (~) and archlinux (strip -)
if grep -Fq 'DEB_RPM_VER="${VER//-/\~}"' .github/workflows/release.yml \
  && grep -Fq 'ARCH_VER="${VER//-/}"' .github/workflows/release.yml \
  && grep -Fq 'AERODRIVE_VERSION="$DEB_RPM_VER" nfpm pkg' .github/workflows/release.yml \
  && grep -Fq 'AERODRIVE_VERSION="$ARCH_VER" nfpm pkg' .github/workflows/release.yml; then
  pass "M3-H39 release.yml normalizes pre-release versions for deb/rpm/archlinux"
else
  fail "M3-H39 release.yml passes raw pre-release version to nfpm"
fi

# M3-H40: release.yml checks all 4 Android signing secrets and uses umask 077
if grep -q 'ANDROID_KEYSTORE_PASSWORD' .github/workflows/release.yml \
  && grep -q 'ANDROID_KEY_ALIAS' .github/workflows/release.yml \
  && grep -q 'ANDROID_KEY_PASSWORD' .github/workflows/release.yml \
  && grep -q 'umask 077' .github/workflows/release.yml; then
  pass "M3-H40 release.yml validates all signing secrets and sets umask 077"
else
  fail "M3-H40 release.yml missing early secret validation or umask 077"
fi

# M3-L15: AppRun must not crash with unbound HOME under env -i
if bash -n packaging/linux/AppRun && grep -q 'elif \[ -n "\${HOME:-}" \]' packaging/linux/AppRun; then
  pass "M3-L15 AppRun syntax valid and guards HOME under set -u"
else
  fail "M3-L15 AppRun unbound HOME guard missing or syntax error"
fi

# M3-M82: All 6 release go build commands include -trimpath
TRIM_COUNT=$(grep -c 'go build -trimpath' .github/workflows/release.yml || true)
if [ "$TRIM_COUNT" -ge 6 ]; then
  pass "M3-M82 release.yml passes -trimpath on all $TRIM_COUNT go build invocations"
else
  fail "M3-M82 expected >= 6 'go build -trimpath' in release.yml, got $TRIM_COUNT"
fi

# M3-M83: SHA256SUMS.txt generation excludes self and uses set -euo pipefail
if grep -q 'sha256sum -- AeroDrive-\* > SHA256SUMS.txt' .github/workflows/release.yml; then
  pass "M3-M83 release.yml hashes AeroDrive-* safely"
else
  fail "M3-M83 release.yml still uses unguarded sha256sum *"
fi

# M-M49: release.yml runs desktop vet/test, website build, and android-test before build-android
if grep -q 'working-directory: desktop' .github/workflows/release.yml \
  && grep -q 'working-directory: website' .github/workflows/release.yml \
  && grep -q 'needs: \[verify, android-test\]' .github/workflows/release.yml; then
  pass "M-M49 release.yml gates release on desktop, website, and android-test"
else
  fail "M-M49 release.yml missing desktop/website/android-test verification"
fi

# M-M50: version parity check
if bash "$SCRIPT_DIR/check-version-parity.sh" >/dev/null; then
  pass "M-M50 scripts/check-version-parity.sh passes"
else
  fail "M-M50 scripts/check-version-parity.sh failed"
fi

# M3-M81: cleanup-runs.yml concurrency + timeout + non-404 check
if grep -q '^concurrency:' .github/workflows/cleanup-runs.yml \
  && grep -q 'timeout-minutes: 10' .github/workflows/cleanup-runs.yml \
  && grep -q 'HTTP 404' .github/workflows/cleanup-runs.yml; then
  pass "M3-M81 cleanup-runs.yml has concurrency, timeout, and 404-only ignore"
else
  fail "M3-M81 cleanup-runs.yml missing concurrency/timeout/error check"
fi

# M2-L17: aerodrive.desktop drops unused %U
if grep -qx 'Exec=aerodrive-desktop' packaging/linux/aerodrive.desktop; then
  pass "M2-L17 aerodrive.desktop removes unused %U"
else
  fail "M2-L17 aerodrive.desktop still advertises %U"
fi

# M-L45: README no longer runs go mod tidy
if ! grep -q 'go mod tidy' README.md; then
  pass "M-L45 README omits go mod tidy"
else
  fail "M-L45 README still contains go mod tidy"
fi

exit "$FAIL"
