#!/usr/bin/env bash
set -euo pipefail

dist=${1:-release/portal}
if [[ ! -d "$dist" || ! -f "$dist/index.html" ]]; then
  echo "portal checksum: missing static Portal directory or index.html: $dist" >&2
  exit 1
fi

manifest="$dist/SHA256SUMS"
tmp="${manifest}.tmp"
trap 'rm -f "$tmp"' EXIT

if command -v sha256sum >/dev/null 2>&1; then
  hash=(sha256sum)
else
  hash=(shasum -a 256)
fi

# Stage beside the final manifest for an atomic rename. Neither file is an asset.
(cd "$dist" && find . -type f ! -path './SHA256SUMS' ! -path './SHA256SUMS.tmp' | LC_ALL=C sort |
  while IFS= read -r file; do "${hash[@]}" "$file"; done) >"$tmp"
mv "$tmp" "$manifest"
echo "portal checksum: wrote $manifest"
