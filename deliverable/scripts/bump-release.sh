#!/bin/sh
# Move every connector to one new monthly release set together (they must share one mautrix-go),
# keep mautrix-meta's req and mautrix-slack's slack-go replaces in sync, check that the libsignal pin
# still matches mautrix-signal's, rebuild, test, and rewrite deps.lock. mautrix-discord is a
# branch-commit pin outside the release set: it keeps its pinned megadiscord commit, or moves to
# DISCORD_COMMIT when given, and is rebuilt and tested with the rest. mautrix-twitter (X) is a
# main-commit pin the same way: it keeps its pinned commit, or moves to TWITTER_COMMIT when given, and
# so are the mux fork of Beeper's LINE connector (github.com/muxmuxmux/line), with LINE_COMMIT, and the community Google
# Chat connector (github.com/Deniel9204/mautrix-googlechat), with GOOGLECHAT_COMMIT.
# Usage: [DISCORD_COMMIT=<megadiscord commit>] [TWITTER_COMMIT=<main commit>] [LINE_COMMIT=<fork commit>]
#        [GOOGLECHAT_COMMIT=<main commit>] bump-release.sh v0.2612.0
set -eu
TAG=${1:?usage: bump-release.sh <tag, e.g. v0.2612.0>}
ROOT=$(cd "$(dirname "$0")/.." && pwd)
DISCORD=${DISCORD_COMMIT:-$(sed -n 's#^go.mau.fi/mautrix-discord  *[^ ]*  *\([0-9a-f]\{40\}\) .*#\1#p' "$ROOT/deps.lock")}
TWITTER=${TWITTER_COMMIT:-$(sed -n 's#^go.mau.fi/mautrix-twitter  *[^ ]*  *\([0-9a-f]\{40\}\) .*#\1#p' "$ROOT/deps.lock")}
LINE=${LINE_COMMIT:-$(sed -n 's#^github.com/muxmuxmux/line  *[^ ]*  *\([0-9a-f]\{40\}\) .*#\1#p' "$ROOT/deps.lock")}
GOOGLECHAT=${GOOGLECHAT_COMMIT:-$(sed -n 's#^github.com/Deniel9204/mautrix-googlechat  *[^ ]*  *\([0-9a-f]\{40\}\) .*#\1#p' "$ROOT/deps.lock")}
cd "$ROOT/core"
for r in whatsapp telegram meta gmessages linkedin slack signal; do
  go mod edit -require "go.mau.fi/mautrix-$r@$TAG"
done
# Replace directives in dependencies do not propagate; copy mautrix-meta's.
go mod download "go.mau.fi/mautrix-meta@$TAG"
REQ=$(sed -n 's#^replace github.com/imroc/req/v3 => github.com/beeper/req/v3 \(.*\)#\1#p' "$(go env GOMODCACHE)/cache/download/go.mau.fi/mautrix-meta/@v/$TAG.mod")
[ -n "$REQ" ] && go mod edit -replace "github.com/imroc/req/v3=github.com/beeper/req/v3@$REQ"
# And mautrix-slack's slack-go fork.
go mod download "go.mau.fi/mautrix-slack@$TAG"
SLACKGO=$(sed -n 's#^replace github.com/slack-go/slack => github.com/beeper/slackgo \(.*\)#\1#p' "$(go env GOMODCACHE)/cache/download/go.mau.fi/mautrix-slack/@v/$TAG.mod")
[ -n "$SLACKGO" ] && go mod edit -replace "github.com/slack-go/slack=github.com/beeper/slackgo@$SLACKGO"
# And mautrix-discord's pinned commit with its discordgo fork.
if [ -n "$DISCORD" ]; then
  go get "go.mau.fi/mautrix-discord@$DISCORD"
  DMOD=$(go mod download -json "go.mau.fi/mautrix-discord@$DISCORD" | python3 -I -c 'import json,sys; print(json.load(sys.stdin)["GoMod"])')
  DGO=$(sed -n 's#^replace github.com/bwmarrin/discordgo => github.com/beeper/discordgo \(.*\)#\1#p' "$DMOD")
  [ -n "$DGO" ] && go mod edit -replace "github.com/bwmarrin/discordgo=github.com/beeper/discordgo@$DGO"
fi
# And mautrix-twitter's pinned main commit. Its req replace is mautrix-meta's fork too; the one copied
# from mautrix-meta above stays.
if [ -n "$TWITTER" ]; then
  go get "go.mau.fi/mautrix-twitter@$TWITTER"
fi
# Keep the LINE fork as a replacement for its upstream module path.
if [ -n "$LINE" ]; then
  line_version=$(go mod download -json "github.com/muxmuxmux/line@$LINE" | python3 -I -c 'import json,sys; print(json.load(sys.stdin)["Version"])')
  go mod edit -replace "github.com/beeper/line=github.com/muxmuxmux/line@$line_version"
fi
# And the community Google Chat connector's pinned main commit.
if [ -n "$GOOGLECHAT" ]; then
  go get "github.com/Deniel9204/mautrix-googlechat@$GOOGLECHAT"
fi
go mod tidy
# mautrix-signal pins an exact libsignal release; build-libsignal.sh and the native section of
# deps.lock must follow it (new version, commit, tarball SHA-256 and Rust toolchain).
SIGDIR=$(go list -m -f '{{.Dir}}' go.mau.fi/mautrix-signal)
WANT=$(sed -n 's/^const Version = "v\(.*\)"$/\1/p' "$SIGDIR/pkg/libsignalgo/signalversion/version.go")
HAVE=$(sed -n 's/^LIBSIGNAL_VERSION=//p' "$ROOT/scripts/build-libsignal.sh")
if [ "$WANT" != "$HAVE" ]; then
  echo "mautrix-signal $TAG needs libsignal v$WANT; build-libsignal.sh pins v$HAVE. Update its pin and deps.lock, then rerun." >&2
  exit 1
fi
"$ROOT/scripts/build-libsignal.sh" host
go vet -tags goolm ./... && go test -tags goolm ./... && go build -tags goolm ./...

lock="$ROOT/deps.lock"
# Pins of native libraries (whisper.cpp) are not Go modules; carry them over unchanged.
native=$(sed -n '/^# ---- native (kept by bump-release.sh) ----$/,$p' "$lock")
info() {
  v=$(go list -m -f '{{if .Replace}}{{.Replace.Version}}{{else}}{{.Version}}{{end}}' "$1")
  p=$(go list -m -f '{{if .Replace}}{{.Replace.Path}}{{else}}{{.Path}}{{end}}' "$1")
  go mod download -json "$p@$v" | python3 -I -c 'import json,sys; d=json.load(sys.stdin); o=d.get("Origin") or {}; print(d["Path"], d["Version"], o.get("Hash","?"), o.get("URL","?").removesuffix(".git"))'
}
{
  echo "# most deps.lock: the pinned upstream mautrix release set (architecture.md)."
  echo "# Generated by scripts/bump-release.sh. Connectors come unmodified from the Go module proxy;"
  echo "# core/go.sum holds their content hashes."
  echo "#"
  echo "# release_set: $TAG"
  echo "# format: <module> <version> <git commit> <repository>"
  echo
  for r in whatsapp telegram meta gmessages linkedin slack signal; do info "go.mau.fi/mautrix-$r"; done
  echo
  echo "# Shared libraries resolved by that release set:"
  for m in maunium.net/go/mautrix go.mau.fi/whatsmeow go.mau.fi/util github.com/mattn/go-sqlite3; do info "$m"; done
  echo
  echo "# Replace directive required by mautrix-meta:"
  echo "github.com/imroc/req/v3 => $(info github.com/imroc/req/v3)"
  echo
  echo "# Replace directive required by mautrix-slack:"
  echo "github.com/slack-go/slack => $(info github.com/slack-go/slack)"
  echo
  echo "# Branch-commit pin, outside the monthly release set (chat-networks.md \"Discord\"): the bridgev2 port"
  echo "# of mautrix-discord has no release, so one commit of its branch is pinned. bump-release.sh keeps it"
  echo "# unless DISCORD_COMMIT names another."
  echo "# branch_pin: go.mau.fi/mautrix-discord megadiscord"
  info go.mau.fi/mautrix-discord
  echo
  echo "# Replace directive required by mautrix-discord:"
  echo "github.com/bwmarrin/discordgo => $(info github.com/bwmarrin/discordgo)"
  echo
  echo "# Main-commit pin, outside the monthly release set (chat-networks.md \"X\"): mautrix-twitter's last"
  echo "# release lags its X Chat fixes, so one commit of main is pinned. bump-release.sh keeps it unless"
  echo "# TWITTER_COMMIT names another."
  echo "# branch_pin: go.mau.fi/mautrix-twitter main"
  info go.mau.fi/mautrix-twitter
  echo
  echo "# LINE's mux fork from beeper/line 1941271 exports read-only contact status messages."
  echo "# bump-release.sh keeps the fork pin unless LINE_COMMIT selects another fork commit."
  echo "# branch_pin: github.com/muxmuxmux/line stories/profile-status"
  info github.com/beeper/line
  echo
  echo "# Community connector, main-commit pin outside the release set (chat-networks.md \"Google Chat\"):"
  echo "# Deniel9204/mautrix-googlechat (AGPL-3.0, pre-alpha). Its logins' cookies are kept in the secret"
  echo "# store by most's core (core/loginseal). bump-release.sh keeps it unless GOOGLECHAT_COMMIT names another."
  echo "# branch_pin: github.com/Deniel9204/mautrix-googlechat main"
  info github.com/Deniel9204/mautrix-googlechat
  echo
  echo "# Community connector, outside the release set (xmpp.md \"XMPP\"): keplersj/mautrix-xmpp, kept at its"
  echo "# go.mod version; moving it is a deliberate step with its own build and tests. Its XMPP stack:"
  for m in github.com/keplersj/mautrix-xmpp mellium.im/xmpp mellium.im/sasl mellium.im/xmlstream; do info "$m"; done
  echo
  echo "# Toolchain: $(go env GOVERSION), build tags goolm,sqlite_fts5."
  if [ -n "$native" ]; then echo; echo "$native"; fi
} > "$lock"
cat "$lock"
