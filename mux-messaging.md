# Mux messaging

Two instances of Mux on the same local network can open a private chat with one another. To pair
your own devices, create a [Device Sync invitation](sync.md) and verify the fingerprint on the
joining device. Share this invitation only with your own devices because it grants both direct Mux
messages and eligible account history. An older **Messages only** invitation still grants direct
messages after verification. Existing messages-only links keep that scope. Removing the device
revokes its pairing grants.

Open **Message** next to a paired device that grants direct messages to start its chat. Text, photos, and files use
the ordinary chat composer. Each attachment can be up to 8 MiB. A sent item remains pending
while the peer is unreachable. Mux retries to the same paired recipient using the same message
ID. An attachment gets time to upload in proportion to its size, up to about a minute and a half. When a
reachable peer still does not accept it, the wait before the next upload doubles after each failure, up to
10 minutes. Opening Mux, a network change on Android, a manual sync or sending another message tries it
again at the next check. A queued attachment whose saved file is no longer on this device is marked as failed and is
not retried, and the messages queued after it still send. A message counts as delivered when the receiving device commits it and acknowledges that
ID. This does not indicate that anyone read it. Incognito pauses sending and receiving.

Both devices authenticate each other by their pinned certificates before exchanging any
messages or attachments. The encrypted connection ends in the two Mux instances, with no
intermediary service. Received text and verified attachment bytes are stored locally for
display. This protection applies to this Mux conversation only. Encryption on other networks
depends on the account and conversation.

Removing a link stops future delivery and leaves already saved messages available. Mux neither
fetches media from a remote URL nor accepts a filename as a local path.

## Optional features

Mux messaging has no provider login, directory, public discovery, calls, presence, typing, read
receipts, group chats, broadcasts, or provider settings. Use Device Sync settings to manage its
paired devices.
