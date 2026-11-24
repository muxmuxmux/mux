# Suggested replies

`most` offers short replies to an incoming message in two ways:

- **System suggestions:** Android's own smart replies and actions on message notifications. The
  phone generates them, not `most`. On by default.
- **Learned suggestions:** replies `most` learns on the device from the user's own short sent
  messages, ranked for each incoming message by a small, explainable model. Off until the user
  turns them on.

Nothing is ever sent automatically. A suggestion is sent only by the user's tap on it in a
notification or a long-press on a chip in a chat (see [safety.md](safety.md)). Everything learned
stays in `most.db` on the device and never leaves it; it is not synced (see [sync.md](sync.md)).

## System suggestions (Android)

Each message notification lets the system add its own suggestions:

- The Reply action allows generated replies (`setAllowGeneratedReplies(true)` on the action and on
  its `RemoteInput`).
- The notification allows system-generated contextual actions
  (`setAllowSystemGeneratedContextualActions(true)`), such as opening an address in Maps.
- The notification is a MessagingStyle notification with the conversation's recent messages, so the
  system has context (see [apps.md](apps.md#android-notifications)).

Whether suggestions appear depends on the phone. Google's Android System Intelligence (Pixel and
other phones with it) and Samsung's One UI are known to supply smart replies for messaging
notifications **[unverified]**. On other phones the switch changes nothing visible.

**System suggestions in notifications** (Settings → Suggested replies, on by default) turns both
flags off when off. A system suggestion is sent only when the user taps it, through the same Reply
action as typed text.

## Learned suggestions

### The reply bank

The reply bank holds the short replies the user has sent, grouped by similarity.

- **Source:** the user's own sent messages (`from_me` items of kind `message`) on every chat
  network. Email and GitHub items are never read.
- **What is kept:** a text message (`m.text`) of at most 40 characters and at most 6 words, on one
  line. Anything with a digit (phone numbers, one-time codes, times, addresses), an `@` (email
  addresses, mentions) or a link is skipped. Edits, reactions, media, stickers and locations are
  skipped. Nothing else of a message is stored.
- **Normalisation:** case, surrounding whitespace, and punctuation are ignored; repeated letters
  collapse ("okkk" is "ok", "😂😂😂" is "😂"); emoji variation selectors and skin tones are
  ignored ("👍🏽" is "👍"); diacritics are folded ("ďakujem" is "dakujem"); laughter ("hahaha",
  "hehe") is one form.
- **Grouping:** close variants form one group:
  - a short synonym list shipped with `most`, in English and Slovak, kept small and generic: ok,
    okay, k; yes, yeah, yep; áno, hej, jj; thanks, thx, thank you; ďakujem, dík, diky, vďaka;
    you're welcome, np, no problem; hi, hey, hello; ahoj, čau; good night, gn; dobrú noc; haha,
    lol; sorry, sry; prepáč; on my way, omw; neviem; idk; and a few more;
  - otherwise a small edit distance between the normalised forms: one edit for forms of 5 or more
    letters, two for 9 or more. Short forms ("ok", "on") never merge by distance.
- **Display form:** the variant the user sent most often, with his casing and emoji ("Okay!" if
  that is what he types most).
- **Language:** each variant's language is detected cheaply in the core from its letters and a
  short word list per language (Slovak, Czech, English, German, and Cyrillic scripts). A group's
  language is its variants' most common detected language. Forms like "ok", "👍" or "haha" have no
  language and fit any conversation. Czech and Slovak count as one. The core detects languages
  itself because it ranks for notifications without the UI; the app's ML Kit identifier is not
  used.
- **Per contact:** each group counts its uses per conversation (by its stable key, `conv:<native
  id>`), for ranking.
- **Intent:** each group gets an intent class from the synonym list and keywords: affirmative,
  negative, acknowledgement, thanks, welcome, greeting, farewell, apology, laugh, love, praise,
  talk later, on my way, unsure, emoji or other.

### Eligibility and fading

- **Score:** each group has a decayed score, the sum over its uses of 0.5^(age / half-life). The
  half-life is 60 days by default, from 7 to 365 days.
- **Candidates:** a group is a candidate when it has at least **2** uses and its score is at least
  **0.5**, and it is not deleted. A group whose score falls below 0.5 fades out of the candidates;
  it stays tracked, with its history, and comes back when it is used again.
- **Pinned replies:** phrases the user adds are always candidates and never fade.
- **Deleted:** Delete suppresses a group: it is never a candidate and new uses do not bring it back,
  until the user restores it or pins the same phrase.
- **Live:** each sent message updates the bank at once, when it is stored (whether sent from `most`,
  a notification or another device). A message is counted once, by its native ID.

### What is learned

For every eligible reply, the bank also notes what it answered: the latest message before it in
the conversation, when that came from someone else within 6 hours. It keeps only counts of that
message's features per reply group (below), never its text.

### The decision model

For an incoming message the model picks the best few suggestions (default 3, from 1 to 5) out of
the top N candidates by score (N is 10, 20 or 30; default 20), plus every pinned reply. It runs in
the core, on the device, with no model file.

**Features of the incoming message**, from its text and kind, in memory only:

| Feature | How |
|---|---|
| question, yes/no question, open question | a `?`, or a question word; a yes/no question starts with a verb ("are", "can", "do", "ideš", "máš", …) rather than "what", "when", "kedy", "čo", … |
| greeting, thanks, apology | word lists in English and Slovak |
| time or scheduling | today, tomorrow, tonight, at, dnes, zajtra, večer, weekdays, a clock time |
| on my way, late | "on my way", "omw", "už idem"; "late", "running late", "meškám" |
| photo, attachment, location | the message's kind (photo, video, sticker; file, audio, voice; location) |
| reaction | their latest message is a reaction |
| language | the conversation's language: the most common detected language of its last 20 messages |
| time of day | morning (5–11), day (11–17), evening (17–22), night, in the phone's time zone |
| contact | the conversation's stable key |
| time since the user's last reply | under an hour, under a day, longer |

**Features of each candidate:** its intent, language, uses (global, and with this contact), and its
decayed score, which carries recency.

**Score** of a candidate for a message, the sum of:

- frequency and recency: ln(1 + decayed score);
- this contact: 0.6 × ln(1 + uses in this conversation);
- what was learned: for each feature of the message, 0.8 × ln of how much likelier that feature is
  before this group than before any reply (an m-estimate, so a group with little history scores
  neutral), each term clamped to ±1.5;
- a small hand-made table of intent fits, such as a yes/no question favouring affirmative and
  negative replies, thanks favouring "you're welcome", a greeting favouring a greeting, an apology
  favouring acknowledgements, a photo favouring praise, love and laughter, the night favouring
  "good night";
- 0.3 for a pinned reply.

**Shown suggestions:**

- only candidates in the conversation's language, or with no language; with no known language,
  any;
- never the group of the user's own last message in the conversation;
- diverse: at most one per intent (other replies compare by group), so never three kinds of "ok";
- ranked by score, best first. Each suggestion carries its top reasons ("used 14 times", "often
  answers questions", "fits a yes/no question"), which Settings shows.

The model takes well under 5 ms per message on a phone: it scores at most 30 candidates against
about ten features, from an in-memory copy of the bank that is re-read after each change.
`go test -bench Rank ./replies` measures it.

### Where learned suggestions appear

- **In a chat:** when the last message of the target chat is someone else's, a row of chips sits
  above the composer, one per suggestion. The target chat is the channel in the channel view, and
  the chat the Send dropdown targets in the person and merged group views; the suggestions are
  ranked for that chat, with its language and contact. Tapping a chip puts its text in the composer; a
  long-press sends it at once, as the user's explicit action. The row hides while the user types,
  replies to or edits a message, and once the user sends. **Show in chats** turns it off.
- **In notifications:** the suggestions become the Reply action's choices
  (`RemoteInput.setChoices`), next to any system suggestions. Tapping one sends it, like typed text,
  then marks the chat read the way the Reply action does; once the user has replied, the choices go.
  When the chat is in Incognito or Manual mode, the Reply action's label says what replying
  reveals: "Reply · sends a read receipt" in Manual mode, and "Reply · marks read on WhatsApp"
  (Signal, Instagram) in Incognito, where those networks mark a chat read whenever the user sends
  (see [chat-networks.md](chat-networks.md#incognito)). **Show in notifications** turns it off.

### Battery

Suggestions are computed only when a message notification is posted or a chat is opened (and when
a new message arrives in the open chat). Each sent message updates the bank once, when it is
stored. There is no timer and no background loop (see [battery.md](battery.md)).

### Backfill and Rebuild

- Turning learned suggestions on for the first time scans the stored sent messages of the last 2
  years, off the main thread, with progress on the Settings page. **Rebuild from my messages** runs
  the same scan.
- A rebuild is idempotent: it recounts every group from the stored messages, so two rebuilds give
  the same bank. Pinned replies and deleted groups are kept, with their flags.
- **Clear all learned data** deletes every tracked group, count, deletion and pinned reply. The
  switches keep their state; with learned suggestions still on, new sends start a new bank.
- The data is the user's own: deleting a chat or an account keeps the bank, whose per-contact
  counts simply stop matching anything.

## Settings → Suggested replies

The page says at the top: "Everything here is learned and kept on this device. It never leaves it."

- **System suggestions in notifications:** on by default.
- **Learned suggestions:** off by default. Under it, shown while it is on:
  - **Show in chats** (on);
  - **Show in notifications** (on);
  - **Candidates to consider:** 10, 20 or 30 (20);
  - **Suggestions to show:** 1 to 5 (3);
  - **Fading half-life:** 7, 14, 30, 60, 90, 180 or 365 days (60).
- **Rebuild from my messages**, with progress, and **Clear all learned data**, which asks first.
- **Try a message:** a field for an incoming message; it shows the suggestions the model would pick,
  each with its reasons. Nothing is sent.
- **Current suggestions:** the learned candidates, ranked by score, each with its display form,
  uses, last used, score, language and variants, and **Pin** and **Delete**.
- **Pinned replies:** add, edit and remove phrases. They never expire.
- **All tracked phrases:** every group, faded and single-use ones included, with the same details
  and its state (suggested, faded, 1 use, pinned, deleted); **Delete**, or **Restore** for a
  deleted one.

## Core API

- `replies.settings` answers the settings; `replies.set` changes any of `system`, `learned`,
  `chats`, `notifications`, `candidates`, `show` and `half_life_days`, and answers the settings.
  Turning `learned` on for the first time starts the backfill.
- `replies.status` answers the settings, the rebuild's progress (`running`, `scanned`, `total`,
  `built_ts`) and the counts (`groups`, `candidates`, `pinned`, `deleted`).
- `replies.list` answers the groups, the candidates only or (`all`) every group, each with `id`,
  `text`, `intent`, `lang`, `uses`, `last_ts`, `score`, `pinned`, `deleted`, `state` and
  `variants` (`text`, `uses`).
- `replies.suggest` answers the suggestions (`text`, `group_id`, `intent`, `why`) and the detected
  `lang` for a conversation's latest incoming message (`conversation_id`), or for a typed `text`.
  It answers none while learned suggestions are off.
- `replies.pin` (`text`, or `group_id`), `replies.unpin`, `replies.edit_pin` (`group_id`, `text`),
  `replies.delete`, `replies.restore` (`group_id`), `replies.rebuild` and `replies.clear`.
- The `replies.progress` event carries the rebuild's progress, and `replies.changed` follows any
  change of the bank.
- Each `item.added` event that notifies carries `system_replies` (true or false), the learned
  `replies` (a list of texts, when learned suggestions and **Show in notifications** are on) and
  `reply_note`, the Reply action's Incognito note, or "".
