# Managed Android update readiness protocol

This local protocol complements the [ordinary update procedure](../../../android-release.md#managed-updates-from-the-public-build). Qualify an enrolled, signed non-debuggable Android fixture and the intended OS target before selecting the protocol in an installer. A public package without the complete protocol is ineligible for this managed route. Device enrollment, a successful online GitHub update, and an Android debug bridge connection are independent states.

## Enrollment and transport

In the public Direct build on the owner's device, Settings → About → Managed updates over ADB accepts one unpadded base64url X.509 SubjectPublicKeyInfo for ECDSA P-256. The owner explicitly enables or removes the enrolled key, and the app shows its SHA-256 fingerprint and a selectable device enrollment ID for independent host binding. The key, a freshly generated 32-byte enrollment ID and temporary grant state live in the app's no-backup directory, outside exports and settings exchange. Replacing a key needs removal of the original enrollment. Emulator and unit fixtures use generated keys and never provision the release operator or a handset.

The operator calls the existing non-exported `io.most.app/.MostService` through `dumpsys activity service` over the authenticated ADB route and the exact Android user. This needs the service to be running. The service does not start Core to answer. No application entry point exposes the protocol to ordinary installed apps or networks. Android relays dumps from system_server, so the app authenticates the signed request itself. Ignore all diagnostic text except exactly one response line prefixed `MUX_CUTOVER_V1 `, containing a JSON object, allowing Android's indentation. Missing, duplicate, malformed or unsupported responses fail closed. A command is exactly `mux-cutover-v1 hello` or `mux-cutover-v1 request <payload> <signature>` after the service name. Ordinary dumps reveal no enrollment or readiness information.

`hello` responds with `status: "hello"` and `epoch` and `enrollment`, each 64 lowercase hexadecimal characters. The epoch is fresh for each live service instance. The enrollment value identifies one opt-in on one installation. These two random values carry no personal data.

## Signed requests

The payload is unpadded base64url of the following eleven ASCII lines in order, each ending in a single LF, including the final line.

1. `mux-cutover-v1`
2. `preflight`, `grant`, `postflight` or `cancel`
3. Current service epoch
4. Current enrollment ID
5. Operator-chosen 32-byte random operation ID, same across verbs
6. Operator-chosen 32-byte random request nonce, unique to a verb invocation
7. Issued Unix seconds as canonical positive decimal, no leading zeros
8. Incumbent Android version code as canonical positive decimal in `1..9223372036854775807`
9. Incumbent APK SHA-256, 64 lowercase hexadecimal characters
10. Candidate Android version code in the same range, strictly greater than incumbent
11. Candidate APK SHA-256 in the same format, different from incumbent

The signature is unpadded base64url of a 64–80 byte DER ECDSA signature using `SHA256withECDSA` on the exact decoded payload and the enrolled P-256 key. The app requires issue time between 45 seconds ago and 5 seconds in the future, the exact live epoch and enrollment, and one use of each nonce. Repeating the same signed request can poll the one outstanding worker without executing the operation again. The app delivers normal results once. Only a terminal `verified` postflight receipt can be reread with the exact same signed request during its original lifetime and service epoch. This handles a lost transport response without rechecking identities, repeating effects, or replaying a grant. All requests are bounded. Unknown input, wrong key, disabled enrollment or a stale reply leave the route unavailable.

## Results and launch rules

Every result for a syntactically valid request uses its `nonce`. `pending` needs the same request polled. `unavailable` or `held` means no grant, with an optional fixed `reason` (`busy`, `unready`, `binding`, `conflict`, `identity`, `expired`). A successful inspect/grant/readback includes `store`, `graph`, `connected_bridges`, `connected_mail` as positive integer counts/versions, and no other domain state.

- `preflight` checks the exact running incumbent and reports `ready`. It keeps a per-operation baseline in the live service for five minutes, without reserving the installation lane or writing a durable record. A `grant` from a restarted service requires a fresh preflight.
- `grant` repeats preflight after the host verifies notice and writes the exact candidate to its identified regular Package Manager install session identified as the operator’s only session (no reboot-based staged install). The previous ready identities and live schemas must still match. It holds app-owned GitHub installs and writes the expiring preinstall identity baseline before returning `granted` and the absolute Unix seconds `commit_before`. The operator must verify the owned session, quiet conditions and target again and commit only within the grant. Abort and abandon on expiry or a competing package. Each grant is tied to the operation and candidate. It expires for commit within 30 seconds and expires for postflight within 10 minutes. A hold never authorizes a send, a settings change, package signing, or restore.
- `postflight` checks in the new app service after Package Manager has applied the update. It requires the exact candidate, a different service epoch, the retained operation/install pair, compatible Store and Graph markers, Core readiness, unchanged configured accounts and all previously connected bridge and mail identities currently ready. It reports `verified` and releases the retained grant. Wait and retry with a new signed nonce on transient startup holds until the grant's readback deadline. The host still verifies version, signer, APK, current Android roles and the Package Manager outcome. On a lost reply it retries the identical signed request within its deadline. After expiry or a service restart, absence of a verified receipt leaves postflight evidence unavailable, even when Android confirms that the exact APK was installed. Do not try the install again. If another path installed a newer version, report that version and re-evaluate rather than applying the older candidate.
- `cancel` releases the exact pending grant only while the incumbent is still running. The host abandons its verified session after an aborted operation. A mismatched operation or replaced package cannot clear another grant. A lease that expires is never revived by retry.

No request can retrieve a physical database, protected backup, settings, logs, exact account identifiers or their fingerprints. The app leaves a protected or unknown schema change staged for the existing compatible procedures. Existing debuggable checks continue independently. Enrollment is unnecessary on phones managed through GitHub only.

For disposable qualification, verify actual GitHub automatic self-install of a strictly newer public release after the managed ADB replacement. Observe Android's unknown-apps permission, target API behavior, update owner, installed APK identity and real installer callback. Preserve Android's confirmation fallback. The app requests no update ownership and does not spoof installer-of-record. [Android PackageInstaller requirements](https://developer.android.com/reference/android/content/pm/PackageInstaller.SessionParams.html#setRequireUserAction(int)).
