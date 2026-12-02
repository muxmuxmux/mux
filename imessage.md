# iMessage (macOS)

On the Mac, choose **Accounts → Add account → iMessage** and grant mux **Full Disk Access** in
**System Settings → Privacy & Security**. Return to Accounts and retry. Mux reads the local
Messages database in read-only mode after opt-in. It imports iMessage chats, both direct and group,
and checks for new rows in bounded pages while mux is open. Phone numbers and email addresses join
existing people through the normal identity rules. SMS and RCS remain separate.

iMessage is not a bridgev2 connector. The Swift helper pushes its items into the core through the
`ingest` API. Mux does not use routes that reach iMessage without a Mac.

Messages are read history. Open the Messages app to send. Mux does not request Accessibility or
Automation. Attachment names are shown when available. Mux does not copy attachment files. It reads plain text, secure keyed archives, and the plain
NSString payload of common macOS typedstream archives. Unsupported encodings are skipped. The Messages database is a private Apple format and an
unsupported schema shows a retryable source error.

The native reader keeps the Swift host independent of Beeper's private framework shims and
pre-release build dependencies. Both approaches require the OS's Messages data access grant on macOS 27.
