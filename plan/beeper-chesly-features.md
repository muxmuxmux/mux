# Beeper and Chesly: feature research for `most` (2026-11-23)

Research only. It is not a requirement until it moves into the root docs. Items marked
**[unverified]** come from secondary sources, from inference, or were not documented on the
vendors' pages.

## 1. Summary

- **Beeper** (https://www.beeper.com, owned by Automattic since April 2024) is a closed-source
  chat-only client for Desktop (macOS, Windows, Linux), iOS, iPadOS and Android. Since the July 2025
  relaunch, 10 networks run **on-device** through embedded mautrix bridges. The other 8 run only
  through **Beeper Cloud**, which is being deprecated. iMessage works only in Beeper Desktop on a Mac.
  Beeper has no email. Its paid features are Send Later, Chat Reminders, Incognito, voice
  transcription (OpenAI Whisper), Merge Chats, Labels, AI in chats and more accounts. Free users
  get 3 Blasts.
- **Chesly** (https://chesly.app, Chesly, Inc.) is the product Matus means; he confirmed the URL.
  It is a newer inbox for chats and email, for iPhone, iPad, Mac, Android, web and Even Realities
  G2 glasses. It is **fully server-side**: its privacy policy says "Chesly is a bridge, so message
  data lives on our servers in a form our systems can read". The App Store listing says it "runs
  on the Matrix protocol". Chesly Plus adds AI sort, AI notifications, Ghost Mode (its name for
  Incognito), Send Later, translation, voice-note transcription and calls. Its AI uses OpenAI,
  TypeSafe and Soniox.
- **Pricing is the same for both:** free gets 5 accounts, 1 per network. Plus is $9.99/mo or
  $99.99/yr for 10 accounts, 3 per network. The top tier (Beeper Plus Plus, Chesly Max) is
  $49.99/mo or $499.99/yr. Beeper's top tier has no limits; Chesly Max allows 50 accounts, 10 per
  network.
- **For `most`:** almost everything both products sell can be built on-device on bridgev2.
  - These need no cloud: Incognito, reminders, snooze/archive, Blasts, merged chats, labels,
    multi-account, mark unread, and send later with a local scheduler.
  - The cloud-flavoured features are transcription, translation, AI sort and AI notifications, and
    summaries. They need a cloud service only if they are built the way the vendors built them.
    On-device models (whisper.cpp, Apple Speech and Translation, ML Kit, Gemini Nano and Apple
    Foundation Models) avoid that.
  - The real gaps are these:
    - **Calls:** bridgev2 does not bridge calls.
    - **Server-side send later:** the device-off case. The Telegram connector does not expose
      `schedule_date`, and `most` must not patch upstream.
    - **iMessage on Android:** Chesly does it by relaying through a Mac and its servers.

## 2. Comparison table

Legend for `most`: **Have** means documented or built now. **P1/P2/P3** means planned at that
priority. **None** means not planned.

| Feature | Beeper | Chesly | `most` today / planned | Implementation note for `most` |
|---|---|---|---|---|
| Unified chat inbox | Yes, 19 networks | Yes, 20 including AI bots | Have (P1 networks) | bridgev2 + `localmx` |
| Email in the inbox | **No** | Yes: Gmail, Outlook, iCloud, IMAP | Have: Gmail. P2: IMAP/POP3 | Native IMAP/SMTP, no server |
| On-device connections | Yes for 10 networks; 8 Cloud-only | **No**: all server-side | Have: all on-device | Core design. Chesly is the opposite |
| Multiple accounts per network | Plus: 3/network; Plus Plus: unlimited; on-device only | Free 1, Plus 3, Max 10 per app | Several Gmail accounts at P1; chat multi-login not specified | bridgev2 supports many `UserLogin`s per connector; WhatsApp limits each number to 4 linked devices |
| Send later | Plus; app must stay running | Plus; server-side, so it works with the device off **[unverified]** | P2 (`outbound.md`) | Local `scheduled_send` + AlarmManager. Native Telegram schedule is not exposed by the connector (§3.1) |
| Incognito (no read receipts or typing) | Plus; receipts + typing toggle; per-device | Plus "Ghost Mode": receipts + online/last seen; typing not mentioned | P2 (`outbound.md`) | Don't call `HandleMatrixReadReceipt` / `HandleMatrixTyping` / `HandleMatrixViewingChat`. No server |
| Voice-note transcription | Plus; OpenAI Whisper; cloud **[unverified]** | Plus; OpenAI (transcripts), Soniox (dictation); cloud | None | whisper.cpp on device, or Apple `SpeechAnalyzer` on macOS. Cloud only if OpenAI is chosen |
| Video transcription | Not documented | Not documented | None | Extract audio, then the same pipeline |
| Translation | Desktop "Translate messages with AI" (Plus) | Plus; Apple on-device, OpenAI fallback | None | Apple Translation framework / ML Kit on-device translation: no cloud |
| AI sort / priority inbox | No ("Low Priority" is manual) | Plus: AI sort, also for email | None | On-device LLM (Gemini Nano, Apple Foundation Models), or rules. Cloud LLM conflicts with no-server |
| AI / smart notifications | No (mute, Low Priority) | Plus: Relaxed/Balanced/Strict + plain-language rules | None | Same as AI sort. Rule-based VIP/mute needs no AI |
| AI assistant in chat | Desktop: @ChatGPT / @Apple Intelligence (Plus) | AI bots as networks (OpenAI Dots, Grok Bot, Muse) | None | Cloud API unless on-device. Low value |
| AI summaries | Not documented | Roadmap ("summarizing") | None | On-device LLM, or cloud (conflicts) |
| Chat reminders ("remind me") | Plus; presets, "until a reply", optional archive; synced | Not documented | None (sync.md lists pins/archive/mute only) | Local timer + reminder flag; sync via the P2 op log |
| Snooze | Same as Reminders (+ archive) | Not documented | None | Reminder + archive, as Beeper does |
| Archive | Free; auto-unarchives on new message; local to Beeper | Yes (App Store notes) | Have flag (data-model), synced at P2 | Connectors don't sync archive to networks (no archive `HandleRoomTag` in WA/TG/Meta) |
| Low priority | Free (manual) | AI sort instead | None | Local flag. bridgev2 has `m.lowpriority` tags, but connectors ignore them |
| Pin | Free | Yes | Have (hub pins) | WA and Telegram map the favourite tag to the network pin via `HandleRoomTag` |
| Mute | Free | Yes | Have flag | `MuteHandlingNetworkAPI`: WA, TG and Meta sync mute to the network |
| Mark unread | Free; syncs across Beeper devices | Not documented ("Mark All as Read" only) | None | `MarkedUnreadHandlingNetworkAPI`: only WhatsApp syncs among P1; IMAP `\Seen` for Gmail (§3.6) |
| Labels / custom views | Plus: unlimited labels; Free: 1 | Channels filter (Discord/Slack/Reddit), VIP | Hub filters (views.md) | Local; sync via op log |
| Blasts (one message → many chats) | 3 free, then Plus; Labels as recipients; 1 attachment | Not offered | P2 (`outbound.md`), stricter | Per-chat sends via `QueueMatrixEvent`, throttled. No server |
| Merge one person's chats | Plus: suggestions by phone, email or 2+-word name, + manual | Yes: suggested + manual "Merge Chats" | Have: P1 core (people.md) | Already beyond both: person-centric including email |
| Unified search | Free: chats, media, messages, filters | Yes: chats + email; "meaning-based" via TypeSafe | Have: FTS5 | Semantic search would need on-device embeddings |
| Reactions, edit, delete, replies | Yes, per network | Yes | Have (`localmx`) | bridgev2 edit/reaction/redaction APIs |
| Polls | Not documented in help **[unverified]** | Yes: WhatsApp, Signal groups | None | `PollHandlingNetworkAPI`: WA, TG and Meta implement it |
| Voice/video calls | No | Plus: WhatsApp, Telegram, Signal (LiveKit relay for some) | None | Not in bridgev2. Would need a native VoIP stack per network |
| Statuses / stories | Not documented | WhatsApp status, Instagram stories | None | WhatsApp status is a broadcast chat in whatsmeow **[unverified]** |
| Keyboard shortcuts | Desktop: full list (Cmd+?), customizable | Mac: Option-Up/Down, Cmd-3…9, Return | Not specified | UI only |
| Message requests / blocking | Not documented | Instagram follow requests | None | `MessageRequestAcceptingNetworkAPI`, `UserBlockingNetworkAPI` |
| Drafts sync | Not documented | Yes | P2 "later" (sync.md) | Op-log sync |
| Note to self | Not documented | Yes | None | Local-only conversation |
| Developer API / MCP | Desktop API + MCP, local REST | Hosted MCP, CLI, REST + webhooks (paid) | None | A local socket is possible. A hosted API conflicts with no-server |
| Multi-device | Each device logs in; chat state syncs E2EE | Server holds everything | Each device logs in; curated state syncs at P2 | Same model as Beeper |
| Smart glasses | No | Even Realities G2 | None | Out of scope |
| Web client | No | web.chesly.app | None | Needs a server: conflicts |
| Pricing | Free / $9.99 / $49.99 per month | Free / $9.99 / $49.99 per month | Personal, free | — |

## 3. Detail: the requested features

### 3.1 Send later

**Beeper** (Plus or Plus Plus):

- Desktop has a timer button that takes natural-language times. Android uses a long-press on Send.
  iOS uses "+" then Schedule.
- A scheduled message shows as a placeholder, and you can reschedule it, send it now or delete it.
  To change the text, you delete the message and schedule a new one.
- **It is scheduled locally:** "you must leave the app you used to schedule it open and running
  (foreground or background)", and the device must be on and online.
- The placeholder and the edit option exist only on the device that created the message. The
  message syncs once it is sent.
- The 2025 relaunch post says it works on "any network".
- An older quick-reference said it was Desktop only and that "the app does not need to be running".
  That predates on-device and is superseded.
- Beeper does not use Telegram's native scheduling **[unverified]**. Its documented requirement
  that the app keep running implies a local scheduler.

**Chesly** (Plus or Max):

- "Write it now and deliver it at the right moment, on any connected app."
- Chesly's bridges run on its servers, so the send almost certainly happens server-side and works
  with the phone off **[unverified]**.

**Networks:**

- Telegram has a native scheduled-messages API: `messages.sendMessage` with `schedule_date`, plus
  `messages.getScheduledHistory` and `sendScheduledMessages`.
- The pinned mautrix-telegram v0.2611.0 only *mentions* scheduling, in error strings
  (`SCHEDULE_DATE_TOO_LATE`: "last known limit of 1 year and a few hours"). Its send path never sets
  `ScheduleDate`, and `TelegramClient.client` is unexported. So `most` cannot reach native
  scheduling without patching upstream, which the rules forbid.
- WhatsApp, Messenger and Google Messages have no client-visible schedule API **[unverified]**.
  Gmail's schedule-send is not available over IMAP or SMTP (`outbound.md`).

**For `most`:**

- Local scheduling as `outbound.md` already plans is the only path that needs no upstream change
  and no server.
- Drop or defer the "use native where supported" branch for Telegram until upstream exposes it.
- The device-off case stays a known limit, the same as Beeper's.

### 3.2 Incognito (no read receipts, no typing indicators)

Matus's definition: Incognito suppresses **read receipts and typing indicators**.
Online/last-seen is listed separately below.

| | Read receipts | Typing indicators | Online / last seen |
|---|---|---|---|
| **Beeper "Incognito Mode"** (Plus) | Suppressed. The chat shows "Unread until you reply", with a "Mark as read" button | Optional toggle ("Show recipients I'm typing") | Not documented |
| **Chesly "Ghost Mode"** (Plus) | Suppressed ("open a chat without sending read receipts") | **Not documented.** The App Store says you can *see* others' typing | "or showing you're online"; App Store: "without sending read receipts or last-seen status" |
| **`most` incognito** (P2, `outbound.md`) | Suppressed; withheld receipts can be flushed later | Suppressed | Handled per connector, where it can be |

So Beeper matches Matus's definition, with typing as an opt-in sub-toggle. Chesly covers receipts
and presence, but doesn't say it covers typing.

Beeper behaviours to note:

- Incognito is enabled per device and does not sync. Mark-as-read and replies do sync.
- Replying marks the chat read on the network.
- Slack and Discord have no read receipts at all.

**What each network lets a client suppress.** The bridgev2 hooks listed here are verified in the
pinned connector source.

| Network | Read receipts | Typing | Online / last seen |
|---|---|---|---|
| WhatsApp | Yes: receipts are client-sent (`HandleMatrixReadReceipt`). A reply implies read. Disabling receipts globally in WhatsApp's privacy settings is reciprocal | Yes: `HandleMatrixTyping` sends `ChatPresence`. Avoid `send_presence_on_typing` | Yes: the connector sends `PresenceAvailable` only in `HandleMatrixViewingChat`. If `localmx` never sends viewing-chat, the user stays "unavailable". Sending a message may still update last seen **[unverified]** |
| Telegram | Yes: `messages.readHistory` is explicit | Yes: `setTyping` is explicit | Partly. Online is set by `account.updateStatus`, which the connector never calls. Telegram may still mark an active session online **[unverified]**. Users can hide last seen with privacy settings (reciprocal) |
| Messenger / Instagram | Yes: mark-read is explicit (`HandleMatrixReadReceipt`) | Yes: explicit | "Active status" is an account setting. Whether a connected session shows active is **[unverified]** |
| Google Messages (RCS/SMS) | Partly. `HandleMatrixReadReceipt` marks read on the phone, which sends RCS receipts. Reading on the phone itself still sends them | Yes: `SetTyping` is explicit, RCS only | Not applicable |
| Signal (P2) | Yes: client-sent | Yes: client-sent | Not applicable |
| Slack / Discord | No receipts exist | Yes | Presence is shown per session **[unverified]** |
| Email | Not applicable, but tracking pixels act as receipts: block remote images | Not applicable | Not applicable |

### 3.3 Audio and video transcription

**Beeper** (Plus):

- It transcribes **voice messages only**; video is not mentioned. It uses **OpenAI Whisper**, the
  same model as Beeper's "Talk to Type" dictation.
- The help page doesn't say whether it runs on-device or in the cloud. Beeper's on-device
  networks keep messages off its servers, so the audio is likely sent to a Beeper or OpenAI
  endpoint **[unverified]**.
- It has no language list. Whisper auto-detects the language, and you can override it per message
  ("Transcription Language") or set a default.
- Desktop and Android have manual and automatic modes. iOS documents only manual.
- Transcripts sync to the other devices, usually within a few seconds.

**Chesly** (Plus):

- "Show as text" under a voice message, or auto-transcribe every incoming one.
- The privacy policy says **OpenAI** gets "selected voice-message audio… when you request a
  transcript". Dictation and voice replies use **Soniox**, which "does not keep the audio or text".
  Both are cloud.
- It has no language list. The app UI comes in 7 languages.
- Video is not documented.

**For `most`:**

- On-device options:
  - whisper.cpp with a small or base multilingual model on both platforms. That costs APK size and
    CPU.
  - macOS 26 `SpeechAnalyzer` / `SpeechTranscriber`.
  - Android on-device `SpeechRecognizer`. It can't take file input on every version
    **[unverified]**.
- Video: extract the audio track and run the same pipeline.
- A cloud API (OpenAI) would be the first outbound data flow to a non-network third party. It
  should be an explicit opt-in, if it is offered at all.

### 3.4 Multiple accounts per network

**Beeper:**

- Free: 1 per network, 5 in total.
- Plus: 3 per network, 10 in total.
- Plus Plus: unlimited.
- Multi-account works **only on on-device connections**. Cloud-only networks are limited to one
  account: Google Messages, Slack, Discord, LINE, Google Chat, Snapchat, GroupMe and Reddit. The FAQ
  contradicts itself on Slack.
- Former Texts users get 3 per network free. Accounts can be given nicknames.

**Chesly:**

- Free: 5 accounts, 1 per app.
- Plus: 10 accounts, 3 per app.
- Max: 50 accounts, 10 per app.
- Several Slack workspaces can be connected with one sign-in.
- When you downgrade, your existing accounts stay connected.

**For `most`:**

- bridgev2 natively supports several `UserLogin`s per connector. `most` already plans several
  Gmail accounts.
- The UI must name each account, the way Beeper's nicknames do. Each identity must be keyed per
  login (gmessages already uses per-login participant IDs).
- Limits:
  - WhatsApp allows 4 linked devices per number, and every device running `most` uses one.
  - Each Google Messages pairing is one phone.
  - Add Meta accounts one at a time, days apart (safety.md).

### 3.5 Blasts

**Beeper** (3 free Blasts, then Plus):

- A Blast sends one message to many existing chats, possibly on different networks. Each
  recipient gets a normal message in their own chat, no group is created, and recipients can't
  see each other.
- Recipients can be individual chats or whole Labels, deduplicated across Labels.
- The message can carry text and **one attachment**.
- Your copy is marked with a Blast indicator on every device. A Blast queues while offline and
  sends on reconnect without duplicates. Failed chats can be retried one at a time.
- The help page documents **no personalization, recipient cap, rate limit or anti-spam rules**
  **[unverified]**.

**Chesly:** no blast feature is documented.

**`most`** (P2, `outbound.md`) is stricter and richer than Beeper:

- `{first_name}` personalization.
- Per-recipient channel choice.
- A preview before sending.
- Per-recipient delivery and read status.
- Email gets individual messages.
- Mandatory throttling with randomized delays of tens of seconds and an hourly cap.
- A warning above about 20 Meta recipients.
- Never sends to identities with no prior conversation.

Worth borrowing from Beeper:

- Labels as recipient sets.
- Retry only the failed chats.
- Offline queueing that survives a restart without duplicates.

### 3.6 Chat reminders

**Beeper** (Plus):

- "Remind Me" from a chat's context menu, with presets or a custom time from 1 minute up to a
  specific date.
- The chat comes back to the Inbox with a Reminder label.
- An "until a reply" option fires early when a new message arrives; "Regardless" doesn't.
- A setting archives the chat when a reminder is set, which works as snooze.
- Reminders sync across devices. For on-device accounts, chat state syncs through Beeper,
  zero-access encrypted.
- The local Desktop API exposes `set_chat_reminder` / `clear_chat_reminder`.

**Chesly:** none documented **[unverified]**.

**For `most`:**

- A purely local `reminder(thread_key, due_ts, until_reply)` with the same timers as send later.
- Sync it as user-curated state through the P2 op log.
- No server or network support is needed.

### 3.7 Mark unread

**Beeper:**

- Free, on all platforms. On iOS it is a swipe action, and unarchive is done by marking unread.
- Mark-read and mark-unread sync across Beeper devices.
- Help doesn't say whether the unread mark is written to the network. Beeper is built on bridgev2,
  so it presumably reaches only the networks whose connector implements `HandleMarkedUnread`
  **[unverified]**.

**Chesly:** not documented. Only "Mark All as Read" appears in its release notes.

**Per network, in the pinned connectors (verified in source):**

| Network | Mark unread reaches the network? | Network → `most`? |
|---|---|---|
| WhatsApp | **Yes**: `HandleMarkedUnread` → app-state `BuildMarkChatAsRead(unread)` | Yes: `events.MarkChatAsRead` is handled |
| Instagram | No outbound handler | igconnector handles a remote marked-unread |
| Telegram | **No**. The API has `messages.markDialogUnread`, but the connector doesn't implement it, so the mark stays local | **[unverified]** |
| Messenger | No: local only | **[unverified]** |
| Google Messages | No: local only | No |
| Gmail (native) | **Yes**: clear IMAP `\Seen` on the thread's messages | Yes, via IDLE / flag sync |
| iMessage (P2) | Beeper does it through Accessibility automation of Messages.app | chat.db |

For `most`:

- Keep a local `marked_unread` flag on the conversation, and forward it where the connector
  supports it.
- Sync it at P2 for the local-only networks.
- Marking read must respect Incognito. Marking *unread* never sends a receipt.

## 4. Networks and accounts

### Beeper

Sources: help "Which Chat Networks Can You Connect", "Beeper Connection Types", and the home page.

| Network | Connection | Status / notes | Platforms |
|---|---|---|---|
| WhatsApp | On-device or Cloud | Official, stable | Desktop, iOS, Android |
| Telegram | On-device or Cloud | Stable | All |
| Signal | On-device or Cloud | Username-only accounts: Cloud only | All |
| Messenger | On-device or Cloud | Stable | All |
| Instagram | On-device or Cloud | Stable | All |
| X | On-device or Cloud | Stable | All |
| LinkedIn | On-device or Cloud | Stable | All |
| Google Voice | On-device or Cloud | Stable | All |
| Tumblr | On-device or Cloud | Added Sept 2026 **[unverified]** | All |
| WeChat | On-device or Cloud | Listed | All |
| Google Messages | **Cloud only** | 1 account | All; pairing guide is Android-centric |
| Discord | Cloud only | 1 account | All |
| Slack | Cloud only | 1 account (FAQ is inconsistent) | All |
| Google Chat | Cloud only | 1 account | All |
| LINE | Cloud only | 1 account | All |
| Snapchat | Cloud only | On-device "coming soon" | All |
| GroupMe | Cloud only | Listed | All |
| Reddit | Cloud only | Listed | All |
| Viber | Not stated **[unverified]** | Listed on home page and help | **[unverified]** |
| iMessage | On-device, Mac only | Automates Messages.app; no plans for other platforms | Beeper Desktop on macOS only |
| ChatGPT Dots, Grok Bot | **[unverified]** | AI bots listed on home page | **[unverified]** |
| Email | — | **Not supported** | — |

Help publishes no beta or deprecated labels. Beeper Cloud as a whole is "gradually deprecated".

### Chesly

Source: `connect-chat-apps`, the Android 1.3 post and the home page. Every connection runs on
Chesly's servers.

| Network | Login | Status | Platforms |
|---|---|---|---|
| WhatsApp | Pair code or QR (multi-device); the phone need not stay online | GA | iOS, Android, Mac, web |
| Telegram | Phone + code (+ 2FA password) | GA | All |
| Signal | QR linked device | GA | All |
| Messenger, Instagram | In-app sign-in | GA | All |
| Discord, Slack (multiple workspaces), Google Chat, X, LinkedIn, Reddit | In-app sign-in | GA (Reddit added Oct 2026) | All |
| Google Messages | In-app sign-in | GA | All |
| TikTok | In-app sign-in | Listed | **[unverified]** |
| Snapchat | In-app sign-in | **Beta** (Android 1.3) | Android at least |
| LINE, WeChat | Add account | **Beta** (Android 1.3) | Android at least |
| OpenAI Dots, Grok Bot, Muse (AI agents) | Add account | **Beta** | All |
| iMessage | Through a Mac (macOS 15+) left on, or Chesly Link (beta) on an older Mac (macOS 12+) | GA / beta | Reaches every device, including Android and glasses |
| Gmail / Google Workspace | App password | GA | All |
| Outlook | Microsoft OAuth | GA | All |
| iCloud, Yahoo, ProtonMail, other IMAP | App password / IMAP | GA | All |

Platforms: iPhone, iPad, Mac, Android, web and Even Realities G2. Windows is on the roadmap.

### `most` (for reference; see `chat-networks.md` and `roadmap.md`)

- **P1:** Messenger, WhatsApp, Telegram, Google Messages, Gmail (several accounts), Google
  Contacts.
- **P2:** Signal, Discord, LinkedIn, Slack, iMessage (macOS), IMAP/POP3, Google Calendar, Zoom.
- **P3:** Instagram, LINE, X, Google Voice, Google Chat, Teams.
- **None:** Tumblr, WeChat, Viber, Snapchat, GroupMe, Reddit and TikTok have no bridgev2 connector
  in `most`'s plan.

## 5. Sources

Beeper:
- https://www.beeper.com/
- https://www.beeper.com/changelog
- https://blog.beeper.com/2025/07/16/the-new-beeper/
- https://help.beeper.com/beeper-plus
- https://help.beeper.com/en_US/beeper-plus/beeper-plus-and-beeper-plus-plus-faqs
- https://help.beeper.com/en_US/beeper-plus/account-limits-everything-you-need-to-know
- https://beeper.helpjuice.com/beeper-plus/send-later-getting-started-guide
- https://help.beeper.com/how-to-schedule-messages-on-beeper (older, superseded)
- https://beeper.helpjuice.com/en_US/beeper-plus/incognito-mode-getting-started-guide
- https://help.beeper.com/en_US/beeper-plus/voice-transcriptions
- https://help.beeper.com/en_US/beeper-plus/how-to-send-a-blast-in-beeper
- https://help.beeper.com/en_US/beeper-plus/chat-reminders-getting-started-guide
- https://help.beeper.com/en_US/beeper-plus/ai-in-beeper-chats
- https://help.beeper.com/en_US/beeper-plus/merge-chats-getting-started-guide
- https://help.beeper.com/quick-references/how-to-create-and-manage-labels
- https://help.beeper.com/en_US/ios/beeper-ios-managing-your-inbox
- https://help.beeper.com/desktop/beeper-desktop-how-to-navigate-beeper-with-keyboard-shortcuts
- https://help.beeper.com/en_US/chat-networks/which-chat-networks-can-you-connect-in-beeper
- https://help.beeper.com/using-on-device-chat-network-connections-in-beeper
- https://help.beeper.com/en_US/chat-networks/new-imessage-on-macos-getting-started-guide
- https://developers.beeper.com/
- https://www.bloomberg.com/news/articles/2024-04-09/wordpress-com-owner-acquires-beeper-messaging-app-at-heart-of-apple-spat

Chesly:
- https://chesly.app
- https://chesly.app/plus
- https://chesly.app/beeper-alternative
- https://chesly.app/roadmap
- https://chesly.app/help
- https://chesly.app/help/connect-chat-apps
- https://chesly.app/help/use-chesly-on-g2
- https://chesly.app/unified-inbox
- https://chesly.app/privacy
- https://chesly.app/blog/imessage-merged-chats-and-polls
- https://chesly.app/blog/calls-statuses-and-ai-sort
- https://chesly.app/blog/speed-bubbles-and-chesly-link
- https://chesly.app/blog/calls-statuses-and-snapchat-on-android
- https://apps.apple.com/us/app/chesly/id6760231731

Connector capabilities (verified in the local Go module cache, the versions pinned in
`deliverable/deps.lock`):
- `maunium.net/go/mautrix@v0.33.0/bridgev2/networkinterface.go`: `ReadReceiptHandlingNetworkAPI`,
  `TypingHandlingNetworkAPI`, `ChatViewingNetworkAPI`, `MarkedUnreadHandlingNetworkAPI`,
  `MuteHandlingNetworkAPI`, `TagHandlingNetworkAPI`, `PollHandlingNetworkAPI`.
- `go.mau.fi/mautrix-whatsapp@v0.2611.0/pkg/connector/{client.go,handlematrix.go,handlewhatsapp.go}`.
- `go.mau.fi/mautrix-telegram@v0.2611.0/pkg/connector/{client.go,handlematrix.go,humanise/errors.go}`.
- `go.mau.fi/mautrix-meta@v0.2611.0`, `go.mau.fi/mautrix-gmessages@v0.2611.0`.
- Telegram scheduled messages: https://core.telegram.org/api/scheduled-messages
