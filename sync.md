# Sync between devices

Pair your own Mux devices to keep a local copy of your account history on each device. Pairing
verifies both device keys and lets the devices authenticate encrypted connections on the LAN.
An address discovered on the LAN does not authorize access. Paired devices catch up after a
connection drops. A device that can still reach its paired peer can recover the return route
when its Wi-Fi or private VPN address changes. The receiving device uses the source address of an
authenticated sync or direct-Mux request as a candidate. It keeps using a working saved address,
and uses a candidate after the saved route fails and the candidate proves the same paired key.
The device name, pairing grants, saved history and committed cursor survive a route change. This
works with an older peer that still uses the same listening port. When both saved addresses are stale,
updated devices on the same multicast-capable IPv4 LAN can recover their existing pair using short
local discovery windows. Discovery runs only for existing pairings with a failing route and follows
the Android nearby visibility and Wi-Fi policy. It advertises a short-lived random service name and
the listener port. Device names, account information, certificates and pairing identifiers stay out
of multicast packets. An advertised address is only a hint. Mux checks that the address is on the
local link and presents the same pinned key, and that the other device still trusts this device, before
changing the saved address. If discovery is unavailable on either version, permissions block it, or
the devices use a VPN or different LANs, use a fresh verified invitation with the existing keys.
Incognito pauses endpoint recovery as well as transfer. Revoking a pairing stops future transfers
and leaves the saved copy readable.

If the TCP connection to a peer fails to open, the current sync pass reports the route problem
and skips the other datasets on that address. A later scheduled, manual or recovered-route check
resumes from the existing cursors and retries pending messages. Errors from an individual
dataset on a reachable device leave the other datasets eligible to sync.

Scheduled checks run once a minute. While a peer's TCP connection keeps failing to open, the wait
doubles after each failure, up to 10 minutes. Opening Mux, a network change on Android, a manual
sync, sending a direct Mux message, or hearing from that device restores the usual check.

On Android, automatic invitation address selection uses eligible private addresses from the
system's currently connected local networks. You can also enter a local address manually.

In **Settings → Device Sync**, create one invitation for another device you own. After you verify
the fingerprints, the devices can sync eligible account history and exchange direct Mux messages.
Each invitation pairs one device. Create a fresh invitation to pair another device. Existing
history-only or messages-only links keep their grants unless you verify a new invitation for that
device. An older invitation still grants the purpose shown in its verification screen.

## Read-only history

Device pairing is shared by all accounts. The first history sync covers eligible stored text chats
in the Global profile. It carries provider names, chat titles, participant names and stored text up to 8 KiB
per message with timestamps and direction. Synced chats use the ordinary history and search views. A peer-only
account identifies the paired device in account settings and shows when that device is disconnected.

History pairing also carries saved text summaries from `.mux` message history already imported
into Global. The imported history has its own read-only account under the paired device. It keeps
the provider label, chat title, sender label, timestamp and direction when available. Old archives
store a summary rather than the original message type. Eligible records are standalone chat
messages with an available summary and no saved or unavailable attachment. Retained deleted
content, known nonmessage records and history received through a prior Device Sync pairing stay
out of this projection. Source changes affect only that imported copy.

Each account copy stays tied to its source device. Accounts groups a paired copy under its local
account when the source generation and opaque account key match a verified provider login in the
same namespace. For Messenger this is the authenticated Meta account ID from either native or
browser sign-in. For Signal it is the account ACI, for Slack it is the authenticated workspace
and user together, and for X it is the numeric X Chat user ID recorded at sign-in.
A shared email address, display name, phone number or device-local
account ID cannot establish that match. Each saved history source keeps its own settings entry,
account, chats, messages and permissions. An unmatched copy with a recognized provider appears
beside that provider's accounts, with its source label and **Read-only history** status.
An unrecognized provider appears in **Paired device history**. Any archive label stays visible.
The device connection shown on these entries reflects Device Sync with the source device.
For Google Chat, Instagram and LinkedIn, a single imported Global setup row can also show a
paired history source when its recorded provider ID and source account key match that peer's
generation-scoped key exactly. The imported account still needs sign-in. A verified local
provider login takes priority, and ambiguous imported rows stay separate. History synced
from a peer's own archive retains its distinct archive source key.

When an Inbox view contains an exact local provider chat and its paired history copy, it shows
the local chat in its ordinary thread once it contains the latest message from the paired copy.
The account, chat and message match uses the verified provider login and exact source keys for
that peer generation. History whose latest message is still missing locally remains visible in the
Inbox. The paired history stays available from its own account and search.

Retries and reconnects reuse the same stored chat and message IDs.
The receiving device commits the cursor with the changes it applies. Source edits and removals
update only that source's copy, and peer rows cannot be exported as new local history. The source
has no guarantee of erasing a copy already saved by a disconnected or revoked device.

The paired device checks for new pages while its sync service is running. Pending journal changes
are sent first. When the receiver has caught up to the journal, each check can advance through a
bounded window of source metadata independently of the message page size. A sparse window can
advance preparation even when the page is empty and the receiver's cursor stays the same.
Reconnect retries resume an unchanged stream from the last committed cursor. If a source database reset or rollback changes its stream generation or moves
behind the saved cursor, transfer pauses and the existing copy stays readable. Rebuilding that
peer's copy across stream generations requires a separate repair protocol.

In Device Sync settings, each history pairing shows receiving and sending progress separately.
Preparing history means the source is still checking saved rows, even when its latest page was
empty. Transferring history means eligible changes remain or the receiving device has yet to
confirm the final page. A direction is caught up when the most recent successful check confirms
the receiver has the available changes. Progress can wait for a device or be unavailable if an
older peer does not report its state. Connection status and errors remain visible separately.
Each check saves the peer name and last contact together without updating an identical row.
Successful checks still refresh last contact. These updates leave the history cursor unchanged.

Incognito pauses transfer. Custom-profile chats, assigned or excluded threads, blocked and hidden
contacts and message requests stay out of the history projection.
Transfer never includes account credentials, queued work, raw databases, local paths, or provider
metadata that can fetch private content. Media bytes, other content types, contacts and their
curated links, and provider read and delivery state are outside the history projection. The
archive file, its import receipts and settings, and separate provider export libraries stay on
their device. Synced history creates no provider writes, receipts, notifications or automation
on the receiving device.

### Live SMS

Eligible Phone SMS and Google Messages text appears in the ordinary read-only account history.
A combined pairing can deliver an eligible new incoming text as soon as it arrives, independently
of older pages. The live delivery uses the same paired identity, account, conversation and message
as history sync. History still owns the cursor, edits and removals. Older peers and devices
returning after a disconnect catch up through ordinary history. Live delivery is bounded and
resumes on an authenticated route without polling for new messages.

On Mac, **Copy codes automatically** can copy a fresh, high-confidence code from a live,
eligible SMS in Global when Mux is showing Global or All and the user's desktop session is
unlocked. Mux applies the ordinary sender, chat and code checks. It never copies codes from
history, imports, startup catch-up or a second delivery of the same message. The code itself is
extracted on the Mac from the existing text projection. It is kept out of the event feed and
notification previews. This setting is local to the Mac.

Phone SMS can use Android's protected incoming-SMS signal on developer builds when the user
grants the optional **Receive SMS** permission in the existing Phone SMS setup. Mux matches
the signal to one fresh Inbox record before offering automatic copy. A general change notification
still wakes the history copy, without treating restored messages as newly received codes.
Google Messages can supply code evidence from its verified live SMS conversations. Live RCS
or a conversation whose transport is unknown still syncs as text.

For an iMessage with an attachment, eligible history includes the original text when Apple
Messages supplied it separately. Attachment filenames and bytes stay on the Mac. An
attachment-only message adds no text to history. Existing iMessage attachment captions join the
normal history journal only after Mux re-reads the original Apple Messages row and verifies its
exact conversation, message, timestamp, direction, and stored text. The bounded repair never
rebuilds history or advances the ordinary Messages import cursor.

## Provider ownership

The desktop is the preferred provider listener for an account the phone and desktop both use.
Cutover requires verified provider identity, a caught-up phone and a persisted account-level stop
that fences all direct provider operations on the phone while leaving other accounts running.
After cutover, cached reads stay local and supported live operations go through the paired owner.
When the owner is unreachable, cached data stays available and provider-dependent actions show
that they are unavailable. Loss of connectivity alone never restarts the phone's provider listener.
Read-only history sync leaves both devices' existing provider connections intact. Those connections continue to
exchange read state through their own providers, for example IMAP `\Seen` for email. The
[Device Sync plan](plan/device-sync.md) describes the remaining connector and operation work.

### Reconcile a paired account

The Core method `devicesync.reconcile_account` takes `peer_id` and `account_id`. It refreshes a
bounded page of one account's eligible read-only text history through its verified own-device
pairing. Both devices need their own saved login for the same Matrix account, with the exact
authenticated user ID and HTTPS homeserver API base. The request carries an opaque pairing-scoped proof without the login
details. Unverified, unavailable and ambiguous accounts stay separate. Messages-only pairings,
older peers and Incognito cannot perform the scoped refresh.

The response reports the committed cursor and whether history is preparing, transferring, or
caught up. Repeating the call resumes from the saved checkpoint. It uses the same projected
accounts, conversations, messages and tombstones as ordinary Device Sync. The scoped checkpoint
is committed with the applied rows. Ordinary sync keeps its independent peer cursor and ignores
older changes for the account until it reaches the scoped checkpoint. A changed stream generation
or an older source cursor pauses the refresh and preserves the copy. A downgrade to an app without
scoped checkpoints can briefly display older peer history as the whole-peer stream catches up.
Returning to a compatible app resumes from the ordinary cursor if it advanced without a matching
scoped checkpoint, so the remaining changes can be replayed safely.
The refresh creates no live notifications, provider operations, or jobs, and carries no processing
ownership. The [Device Sync plan](plan/device-sync.md) describes the account handoff gate.

## Direct Mux chats

Direct Mux chats share the messages and files addressed to the selected recipient. A messages-only
link gives the other device access only to that chat. Share a combined Device Sync invitation only
with another device you own because it also grants access to eligible account history.

The exact direct chat with a verified device on a combined pairing appears under **Me** by default.
An explicit local **Not me** decision takes precedence. Each device keeps its own chat and send
route, including when several devices appear under **Me**. The online tile for a device that
already belongs to **Me** opens the same merged chat. An online connection supplies device
presence and does not report a map location. Losing the connection preserves that placement. Revoking the pairing removes the default placement and leaves saved chat history
readable. The placement never changes message direction or delivery state.

## User-curated state

Combined history and messages pairings sync eligible contact merges and splits automatically.
An existing combined pairing starts sharing after the update without another invitation. A peer
on older software can share whenever it accepts the same contact decision protocol. Devices with
only one pairing grant keep their existing history and chat behavior. Incognito pauses transfer.

Mux initially shares saved manual person merges and splits only when each identity has an exact
Telegram or Discord provider identity verified independently on both devices through a local
Global direct conversation. The projection carries opaque identity keys and the decisions.
It never transfers a contact record, display name, account identifier, or Graph row identifier.
Custom-profile, excluded, archived, blocked, hidden, forgotten, and self identities are out of
scope. Another person with the same name stays separate.

A received decision remains pending until every identity in its component is eligible. On
compatible devices, overlapping eligible local and peer decisions use one deterministic order.
A local edit made after receiving a peer decision follows it. Offline edits have the same
order on both devices, with a split taking precedence over a merge at the same clock. A later
split keeps its sides apart until an explicit later
merge joins them. A decision touching an ineligible local component remains pending.
An older peer continues using the earlier format and its overlap checks. Its snapshots cannot
replace a verified ordered snapshot.

Accepted decisions affect the same Graph grouping as local decisions and are never exported by
the receiving device. A newer complete snapshot carries splits and withdrawals, including when
the owner undoes a decision. A failed, incomplete, oversize, older, or reset snapshot leaves the
last verified decisions in place. A temporary failure to refresh the Graph retries from saved
decisions. Revoking the pairing removes that peer's decisions from local grouping.

Manual group merges and splits, archive state, reminders, mute, drafts, labels, and profile
membership stay local. The active profile and the [learned reply bank](suggested-replies.md) stay
device-local.

### Chat pins

Combined history and messages links share explicit pin and unpin actions for eligible
Global chats by default. Both devices need the same verified provider account and the same
conversation bound to that account's receiver. Mux checks both locally and sends
only pairing-specific opaque tags. Hidden, blocked, requested, archived, merged, and
custom-profile chats, ambiguous routes, person pins, and read-only history copies stay out.
Pin order stays local. Existing pins whose origin is unknown and provider-controlled pins
stay local until the user explicitly pins or unpins an eligible chat in Mux.

Each device keeps its own edits and the peer's last verified complete snapshot separately.
The newer recorded action wins for the same chat. An unpin wins an exact tie, and an
explicit action after seeing a peer's change supersedes it. A newer complete snapshot
withdraws entries that no longer qualify. A replay or incompatible revision leaves the
last verified snapshot intact. Revocation removes the peer's influence. Incognito pauses
transfer and hides peer pin effects. Applying a pin affects the local Inbox and never
contacts the provider.

<a id="inbox-follow-ups"></a>
### Matters

The own-device link for history and messages also shares eligible **Matters** in Global
when both devices support it. **Sync now** requests the same transfer as automatic sync. Existing
compatible links start sharing without another pairing step. The link retains any prior choice to
stop sharing these records and keeps any existing coordinator and saved history. New links agree
on one conflict coordinator. If existing coordinator choices disagree, Mux
keeps both copies and reports that Matter sync is paused.
Both devices can create and edit Matters offline, then share the saved changes when they
reconnect. Existing Matters enter as separate records. A title, a name, or a due date cannot
prove that two existing records concern the same affair.

Changes to separate fields combine. Concurrent changes to the same field keep both versions
and their origin. Done and dismissed follow-ups stay closed when a concurrent text edit arrives.
An explicit reopen that observes the closure can reopen the follow-up. A conflicting lifecycle
choice stays available for review. Dismissal leaves the follow-up in history.

For conflicting text, Review shows both original versions and their origin on
the coordinator. Choosing an original resolves the current conflict and shares
the choice with the paired devices. This review does not send conflict text to
the configured Mux AI provider. Mac and Android retain their independent reads,
editors, and ordinary Matter sync.

The shared state covers the title, progress, content, summary, next action, due date and lifecycle.
Account and source identifiers, evidence links, attachments, read position, triggers, scheduled
Mux AI instructions, approvals, and execution records stay on the device. A Matter with
out-of-scope evidence is unavailable for transfer. Incognito pauses transfer and model use.
Replicating a Matter never runs a trigger or sends a message. Older and messages-only peers
keep their existing Device Sync behavior.
