#!/usr/bin/env bash
# Prints the release description for a tag: its CHANGELOG.md section, or the
# commit subjects since the previous tag when the changelog has no section.
set -euo pipefail

TAG="${1:?usage: release-notes.sh vX.Y.Z}"

NOTES="$(awk -v head="## [${TAG}]" '
  { sub(/\r$/, "") }
  index($0, "## [") == 1 { found = (index($0, head) == 1); next }
  found { print }
' CHANGELOG.md)"

if [ -n "${NOTES//[[:space:]]/}" ]; then
  printf '%s\n' "${NOTES}"
  exit 0
fi

echo "release-notes: no CHANGELOG section for ${TAG}, listing commits" >&2
PREV="$(git describe --tags --abbrev=0 "${TAG}^" 2>/dev/null || true)"
printf '### Changes\n\n'
git log --no-merges --format='- %s (%h)' "${PREV:+${PREV}..}${TAG}"
