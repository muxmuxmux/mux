# iMessage (macOS)

On the Mac, choose **Accounts → Add account → iMessage**. The setup screen explains that
Messages history must already be available in Apple Messages on this Mac and that mux needs
**Full Disk Access** in **System Settings → Privacy & Security**. After granting access, reopen
mux if macOS asks and choose **Start syncing** or **Retry** in the iMessage account. Mux reads the
local Messages database in read-only mode only after Start syncing. A missing local history
store tells the user to open Messages and set it up on this Mac. An access denial shows the
Full Disk Access instructions and keeps Retry available. It imports iMessage chats, both direct and group,
and checks for new rows in bounded pages while mux is open. Phone numbers and email addresses join
existing people through the normal identity rules. SMS and RCS remain separate.

iMessage is not a bridgev2 connector. The Swift helper pushes its items into the core through the
`ingest` API. Mux does not use routes that reach iMessage without a Mac.

Messages are read history. Open the Messages app to send. Mux does not request Accessibility or
Automation. Attachment names are shown when available. Mux does not copy attachment files. It reads plain text, secure keyed archives, and the plain
NSString payload of common macOS typedstream archives. Unsupported encodings are skipped. The Messages database is a private Apple format and an
unsupported schema shows a retryable source error.

When Apple Messages supplies text and attachments together, the local timeline shows its
attachment names and [Device Sync](sync.md) shares only the independently stored original text.
For a Mac paired for history, an extra bounded page of the existing read-only Apple Messages
import recovers original text for earlier imports when the source and saved message still
match. The regular import cursor stays independent. Source rows that Mux cannot verify stay
unchanged.

The native reader keeps the Swift host independent of Beeper's private framework shims and
pre-release build dependencies. Access is governed by the macOS privacy settings for the installed mux app.
