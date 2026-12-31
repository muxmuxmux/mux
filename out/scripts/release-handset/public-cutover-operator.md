# Managed public Android release operator

Use this entry point only for an explicitly enrolled public Direct installation
on its existing authenticated ADB route. It selects an ordinary update from
independently sealed release evidence. It takes no snapshot and needs a qualified
platform and an existing exclusive release and handset lease. The protected
migration procedure remains separate.

The managed route requires a verified user-scoped service dump, available on
AOSP Android 13 and later and subject to the target OEM check. The operator
queries only the enrolled Android user and holds the upgrade if the same app
is installed for another Android user, because Android shares the updated APK.
[Android service dump source](https://github.com/aosp-mirror/platform_frameworks_base/blob/android-15.0.0_r1/services/core/java/com/android/server/am/ActivityManagerService.java).

Run `python3.15 -B out/scripts/release-handset/public_cutover_operator.py
/absolute/selection.json <independently supplied selection SHA-256>` to verify
local source and APK custody. This is the default and needs no ADB, lease, or
private key. `--apply --private-key /absolute/path` explicitly selects a
live operation and an enrolled owner-only PEM key, for example a key the
operator keeps in their `~/.keys` directory. An authorized enclosing operator
can instead pass a signer and its public DER key to `apply_selection`.
After verified device preflight, notify the owner of the exact candidate and
its restart. Retype the displayed notice acknowledgment in the terminal to
attest delivery before creating a Package Manager session.

A UTF-8 selection JSON has these fields:

- `repository` is the absolute private release Git checkout and
  `source_signer` is its fully trusted GPG fingerprint. Both artifact source
  revisions must be exact good signatures on the verified local main lineage.
- `incumbent`, `candidate`, and `schema` each contain an absolute receipt
  `path` and its independently recorded `sha256`. Bundle these digests with
  the selection in the preceding verified handoff. The APK receipts use
  `protected-production-verify.json` fields or the same fields from a
  verified equivalent producer. The schema receipt uses
  `verified-ordinary-schema-equivalence.json` fields. Both artifacts and
  receipt identities are checked, along with matched SQLite and unchanged
  Store, Graph, and bridge migration inputs. A changed input requires separate
  ordinary qualification and a supported entry point for that evidence.
- `target` contains the exact existing paired ADB `serial`, prior
  `hardware_serial`, numeric Android `user`, in-app `enrollment`, and
  enrolled `public_key_sha256`. Take enrollment and key fingerprint from the
  intended installation and hardware/serial from owned prior pairing evidence.
- `tools` gives absolute paths to the trusted `adb`, `aapt2`, and
  `apksigner` binaries. `lease` contains the existing absolute
  `slots` directory, the exact live Android `slot` and `handset` lock as
  sealed path/digest pairs, and their shared live owner `pid`. Run this
  entry point inside the lease-owning process or as its direct child. The
  caller retains both locks for the entire operation. When postflight passes,
  the entry point prints a JSON receipt with the signed revision, exact APK
  digest, installed versions, and aggregate readiness.

## Disposable OEM qualification

| Case | Required observable evidence |
| --- | --- |
| Public baseline and transport | Use an expendable device of the intended model and OS build. Read back the exact installed non-debuggable public APK, original Direct signing identity, package/code, user, enrolled host key, and its existing authenticated route. Use connector and mail fixtures with real synthetic local readiness. |
| Denied entry | With enrollment disabled, a different key/user/route, old epoch, reused preflight request, stale notice, a changed APK, or a competing lease, verify no install-commit and no wrong-device mutation. Exercise bounded dump parsing on the actual OEM output. |
| Live activity | Active call or recording, export/durable work, app updater lock, and competing Package Manager session each hold before commit. The one permitted session is prepared and written without reboot staging, and only its proven owner may abandon it before commit. |
| Replacement and recovery | Exact newer public APK takes one commit. Verify installed digest/code, new service epoch, roles, Store/Graph versions, same configured identity set and all previously ready fixture identities. Lose the first successful postflight reply and verify retry reads the same receipt without another install. A genuine unknown outcome remains unresolved until exact readback. |
| GitHub self-update after ADB | On that same disposable installation, qualify a separately approved newer public Direct artifact through the in-app GitHub updater. Record installer-of-record and OEM confirmation behavior, unknown-app permission, matching signer, actual result, and post-update hash. Exercise a GitHub race against a pending managed session. Keep confirmation when the OS demands it. |

Record model, OS build, signed revisions, tool versions, outcome, and aggregate
evidence for each case. Enable the route for an actual handset only after the
exact app and host combination passes in a disposable environment.
