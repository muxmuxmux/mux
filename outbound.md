# Outbound features (P2)

Message blasts, incognito mode and send later are P2. Their tables are listed in
[data-model.md](data-model.md).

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

Send later schedules a message per conversation or per person, and also works for blasts.

- Where the network supports scheduling natively, `most` uses it, so the send happens even when the
  device is off. Telegram schedules messages server-side; whether bridgev2 exposes it is
  **[unverified]** and is checked per connector.
- Otherwise the core schedules the send locally, in `scheduled_send`.
  - On Android, `AlarmManager.setExactAndAllowWhileIdle` wakes the foreground service, which needs
    the `SCHEDULE_EXACT_ALARM` or `USE_EXACT_ALARM` permission.
  - On macOS, a timer in the login-item helper fires the send.
- If the device was off or offline at the due time, `most` sends on the next start and marks the
  message "sent late", or asks first, depending on a user setting.
- Scheduled messages show in the conversation as pending bubbles that can be edited, sent now or
  cancelled.
- Scheduled email is sent with plain SMTP at the due time, because Gmail's native schedule-send is
  not available over IMAP and SMTP.
