#!/bin/sh
# Extract the release notes section for a given version from CHANGELOG.md.
# Usage: sh scripts/release-notes.sh 0.6.0

set -eu

VERSION="${1:-}"
if [ -z "$VERSION" ]; then
  echo "Usage: sh scripts/release-notes.sh <version>" >&2
  exit 2
fi

if [ ! -r CHANGELOG.md ]; then
  echo "error: CHANGELOG.md not found" >&2
  exit 1
fi

NOTES=$(awk -v ver="$VERSION" '
  $0 ~ "^## \\[" ver "\\]" { found=1; next }
  found && /^## \[/ { exit }
  found { print }
' CHANGELOG.md)

if [ -z "$(printf '%s' "$NOTES" | tr -d '[:space:]')" ]; then
  echo "error: no CHANGELOG.md section found for version $VERSION" >&2
  exit 1
fi

printf '%s\n' "$NOTES"
