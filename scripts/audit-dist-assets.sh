#!/usr/bin/env bash
set -euo pipefail

DIST_DIR="${1:-dist}"
test -d "${DIST_DIR}/assets"
if find "${DIST_DIR}" -type f \( -name '*.woff' -o -iname '*cyrillic*' -o -iname '*greek*' -o -iname '*vietnamese*' -o -iname '*latin-ext*' \) | grep -q .; then
  echo "::error::Unexpected legacy .woff or non-Latin font files in ${DIST_DIR}/"
  find "${DIST_DIR}" -type f \( -name '*.woff' -o -iname '*cyrillic*' -o -iname '*greek*' -o -iname '*vietnamese*' -o -iname '*latin-ext*' \)
  exit 1
fi
CHUNKS=$(find "${DIST_DIR}/assets" -maxdepth 1 -name '*.js' | wc -l)
echo "Found ${CHUNKS} JS bundle chunks in ${DIST_DIR}/assets"
test "${CHUNKS}" -ge 4
