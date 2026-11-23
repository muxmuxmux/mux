#!/bin/sh
# Clone the pinned bridge sources into deliverable/third_party for reading only.
# The build itself uses the Go module proxy (hashes in core/go.sum); these clones are never modified
# or built from. Usage: fetch-sources.sh [tag]   (default: the release set in deps.lock)
set -eu
ROOT=$(cd "$(dirname "$0")/.." && pwd)
TAG=${1:-$(sed -n 's/^# release_set: //p' "$ROOT/deps.lock")}
mkdir -p "$ROOT/third_party"
for r in whatsapp telegram meta gmessages linkedin slack signal; do
  dir="$ROOT/third_party/mautrix-$r"
  [ -d "$dir" ] || git clone -q "https://github.com/mautrix/$r" "$dir"
  git -C "$dir" fetch -q --tags
  git -C "$dir" -c advice.detachedHead=false checkout -q "$TAG"
  echo "mautrix-$r $(git -C "$dir" rev-parse HEAD)"
done
