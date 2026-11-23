# Outbound features

Message blasts and incognito mode are P2. Send later on the device is P1; network-native scheduling
is P2. Their tables are listed in [data-model.md](data-model.md).

## Message blasts

A blast composes one message once and sends it to a list of persons or groups.

- Each recipient gets an individual 1:1 message on that person's reply channel: the channel last
  used, or one chosen per recipient (see [views.md](views.md#reply-channel)). A blast never creates
  a group, and never starts a new 1:1: a "new chat" channel is not offered to a blast.
- The body supports `{first_name}` personalization.
- Before sending, a preview lists each recipient's channel and resolved text.
- The UI shows each recipient's delivery and read status, and can retry failed sends.
- Email recipients get individual emails, never one email with every recipient in To or BCC.

### Ban safety

Ban safety is mandatory, because Meta's WhatsApp and Messenger detect bulk sends:

- Sends are throttled per network with randomized delays of tens of seconds, and a hard cap per hour.
- A warning appears when a blast has more than about 20 recipients on Meta networks.
- A blast never sends to an identity the user has no prior conversation with.

## Incognito mode

The global Incognito toggle is built and described in
[chat-networks.md](chat-networks.md#incognito): while it is on, `most` never forwards read receipts
or typing notifications to the network, and chats are marked read only locally. The rest of this
section is P2:

- Per-conversation overrides of the global toggle.
- When incognito is switched off, the user chooses whether the withheld read receipts are sent or
  stay unsent.
- The UI tells the user that sending a reply implicitly marks the chat read on most networks
  (WhatsApp, Messenger).
- The UI tells the user that some networks (Telegram) show "online" and "last seen" from any active
  session, regardless of receipts. Each connector is checked for whether presence can be suppressed,
  through bridgev2 presence settings and Telegram's privacy settings.
- For email, incognito also blocks remote images, which are blocked by default anyway.

## Send later

Send later schedules one message in one conversation for a time the user picks.

### Send later on the device (P1)

- The composer's Send menu has a **Send later…** entry. It asks for a date and time and schedules
  the composer's text on the composer's channel. The composer then clears.
- Only what the user explicitly scheduled is ever sent; nothing is scheduled automatically.
- The core keeps the queue in `scheduled_send` (see [data-model.md](data-model.md)) and sends each
  message at its due time through the same path as Send.
- On Android, the app sets an exact alarm for the next due message with
  `AlarmManager.setExactAndAllowWhileIdle`, which wakes the foreground service and the core even in
  Doze. It uses `USE_EXACT_ALARM` (granted at install for this sideloaded app) and, where that is not
  granted, `SCHEDULE_EXACT_ALARM`; if neither is allowed, it falls back to an inexact
  `setAndAllowWhileIdle` alarm, and the Scheduled list says sends may be late.
- On macOS, a timer in the login-item helper fires the send.
- Whenever the core starts, it sends everything that is due. A message sent more than two minutes
  after its time is marked **sent late**.
- A **Scheduled** screen, reached from the hub menu, lists every pending message with its
  conversation, time and text. Each can be edited (text and time), sent now or cancelled. Sent,
  failed and cancelled messages stay listed for a week, with the error for a failed one.
- Scheduled email is sent with plain SMTP at the due time, because Gmail's native schedule-send is
  not available over IMAP and SMTP.

### Network-native scheduling (P2)

Where the network supports scheduling natively, `most` will use it, so the send happens even when
the device is off. Telegram schedules messages server-side; whether bridgev2 exposes it is
**[unverified]** and is checked per connector.
