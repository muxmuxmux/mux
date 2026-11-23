# combo spike: several bridgev2 connectors in one Go binary

`main.go` imports the WhatsApp, Telegram, Meta and Google Messages network connectors
(`go.mau.fi/mautrix-*/pkg/connector`) and links them into a single binary.

Reproduce (with the bridges cloned next to this dir as `../mautrix-<name>`):

```sh
go mod init most/combo
for r in whatsapp gmessages meta telegram; do
  go mod edit -replace go.mau.fi/mautrix-$r=../mautrix-$r
  go mod edit -require go.mau.fi/mautrix-$r@v0.0.0
done
# Replace directives in dependencies do not propagate. mautrix-meta needs this one:
go mod edit -replace github.com/imroc/req/v3=github.com/beeper/req/v3@v3.0.0-20261112020631-42bebc180e13
go mod tidy
go build -tags goolm -o combo .
```

Results (2026-11-22, all bridges at their main branch, every one on mautrix-go v0.33.x):

| Build | Size |
|---|---|
| darwin/arm64, unstripped | 107 MB |
| android/arm64, `-s -w` | 79 MB, runs on the emulator |
| 4 separate android binaries, unstripped | 235 MB in total |

One process that holds every connector is viable and much smaller than one binary per bridge.
The catch is that the connectors must agree on one mautrix-go version. Upstream releases all
bridges together on the 16th of each month, so pin to a single monthly release set.
