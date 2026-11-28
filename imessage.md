# iMessage (macOS)

On the Mac, choose **Accounts → Add account → iMessage** and grant mux access to Messages in
**System Settings → Privacy & Security**. Return to Accounts and retry. Mux reads the local
Messages database in read-only mode after opt-in. It imports iMessage chats, both direct and group,
and checks for new rows in bounded pages while mux is open. Phone numbers and email addresses join
existing people through the normal identity rules. SMS and RCS remain separate.

Messages are read history. Open the Messages app to send. Mux does not request Accessibility or
Automation. Attachment names are shown when available. Mux does not copy attachment files or
interpret private binary message bodies. The Messages database is a private Apple format and an
unsupported schema shows a retryable source error.
