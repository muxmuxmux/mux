# iMessage (P2, macOS only)

iMessage is available only on macOS, through the user's own Mac.

- The Swift helper runs beeper/platform-imessage (Swift, MIT). It reads
  `~/Library/Messages/chat.db` and sends through Accessibility and AppleScript.
- iMessage needs the Full Disk Access and Accessibility permissions.
- It is not a bridgev2 connector. The helper pushes items into the core through the `ingest` API.
- iMessage handles are phone numbers or emails, so iMessage identities auto-merge with other
  identities that share them.
- If platform-imessage turns out impractical to embed, the helper reads `chat.db` directly as
  read-only SQLite and sends with AppleScript.
- Routes that reach iMessage without a Mac are not used.
