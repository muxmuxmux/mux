# Suggested replies

`mux` offers short replies to an incoming message:

- **System suggestions:** Android's own smart replies and actions on message notifications. The
  phone generates them, not `mux`. On by default.
- **Learned suggestions:** replies `mux` learns on the device from the user's own short sent
  messages, ranked for each incoming message by a small, explainable model, and shown only when
  the model is confident. On by default; the user can turn them off.
- **Mux AI suggestions:** an approved incoming batch can leave one short reply suggestion for the
  exact openable chat and its latest incoming message. It appears before learned choices in that
  chat while **Show in chats** is enabled, including when learned suggestions are off.

Nothing is ever sent automatically. A suggestion is sent only by the user's tap on it in a
notification or on a chip in a chat. Long-press a chip to copy it into the empty composer for
editing (see [safety.md](safety.md)). Everything learned
stays in `most.db` on the device and never leaves it; it is not synced (see [sync.md](sync.md)).

## System suggestions (Android)

Each message notification lets the system add its own suggestions:

- The Reply action allows generated replies (`setAllowGeneratedReplies(true)` on the action and on
  its `RemoteInput`).
- The notification allows system-generated contextual actions
  (`setAllowSystemGeneratedContextualActions(true)`), such as opening an address in Maps.
- The notification is a MessagingStyle notification with the conversation's recent messages, so the
  system has context (see [apps.md](apps.md#android-notifications)).

Whether suggestions appear depends on the phone. The system's suggestions come from the
notification assistant: Google's Android System Intelligence on Pixel phones **[unverified]**, and
on the user's Galaxy S23 Ultra (Android 17, One UI) Android's own `ExtServices` assistant
(`android.ext.services.notification.Assistant`), with reply and action generation on
(`nas_generate_replies`, `nas_generate_actions`, at most 3) and System UI's smart suggestions on
(`ssin_enabled`), as `dumpsys notification` and `device_config` show. Whether One UI's notification
shade draws them is **[unverified]**. On other phones the switch changes nothing visible.

**Ours and the system's do not combine.** In AOSP System UI an app's own choices
(`RemoteInput.setChoices`) replace the assistant's generated replies: when a notification has
choices, the generated ones are not shown, whatever `setAllowGeneratedReplies` says; contextual
actions are separate and still show. This is from the AOSP source (`SmartReplyStateInflater`),
not observed on a device **[unverified on One UI and Pixel]**. So, with ours given priority:

- when learned suggestions clear the threshold for a message, the Reply action carries them as its
  choices (at most 5), and only they show;
- when none clears it (or learned suggestions or **Show in notifications** are off), the action
  carries no choices, so the system's generated replies may appear;
- generated replies and contextual actions are allowed either way, unless the user turned them off.

**System suggestions in notifications** (Settings → Messaging → Suggested replies, on by default) turns both
flags off when off. A system suggestion is sent only when the user taps it, through the same Reply
action as typed text.

## Learned suggestions

### Merged person chats

A person's suggestions use the newest eligible chat message across their direct conversations in
the active profile. Changing the composer's send network keeps the same suggestions. A chip fills
the draft; the composer uses the route the user selects when sending.

The device considers at most 120 recent scoped chat messages. Once 30 eligible settled outgoing
texts are available, repeated phrases in the newest 30 add weight to their groups in the reply
bank. Personal and global candidates use the same language rules, confidence threshold and
curation, with one suggestion per phrase group. Pending, failed, redacted, and non-text messages
do not train this contact weighting. The contact sample is kept only for the request. The open
composer keeps its suggestion list until the newest message, profile, or reply bank changes.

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
  - a short synonym list shipped with `mux`, in English and Slovak, kept small and generic: ok,
    okay, k; yes, yeah, yep; no (counted as English, since a Slovak "no" means "yeah"); áno, hej, jj; thanks, thx, thank you; ďakujem, dík, diky, vďaka;
    you're welcome, np, no problem; hi, hey, hello; ahoj, čau; good night, gn; dobrú noc; haha,
    lol; sorry, sry; prepáč; on my way, omw; neviem; idk; and a few more;
  - otherwise a small edit distance between the normalised forms: one edit for forms of 5 or more
    letters, two for 9 or more. Short forms ("ok", "on") never merge by distance.
- **Display form:** the variant the user sent most often, with his casing and emoji ("Okay!" if
  that is what he types mux).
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
- **Live:** each sent message updates the bank at once, when it is stored (whether sent from `mux`,
  a notification or another device). A message is counted once, by its native ID.

### What is learned

The bank notes what each of the user's messages answered: the latest message before it in the
conversation, when that came from someone else within 6 hours (only his first message after it
answers it). It keeps only counts of that message's features (below), never its text:

- per reply group, for each eligible short reply;
- in a **baseline** over every answered message, whatever the reply: short, long, a photo or a
  voice note. The baseline is what lets the model tell that a long message or a link usually gets a
  long reply, so no short suggestion fits.

### The decision model

For an incoming message the model considers the top N candidates by score (N is 10, 20 or 30;
default 20) plus every pinned reply, gives each a **confidence**, and shows the best ones whose
confidence clears the threshold, at most 5 (a fixed limit, not a setting). Most messages show none, one or
two. It runs in the core, on the device, with no model file.

**Features of the incoming message**, from its text and kind, in memory only:

| Feature | How |
|---|---|
| length, link | short (3 words or fewer), long (over 12 words or 80 characters); a link in it |
| question, yes/no question, open question | a `?`, or a question word; a yes/no question starts with a verb ("are", "can", "do", "ideš", "máš", …) rather than "what", "when", "kedy", "čo", … |
| greeting, thanks, apology | word lists in English and Slovak |
| time or scheduling | today, tomorrow, tonight, at, dnes, zajtra, večer, weekdays, a clock time |
| on my way, late | "on my way", "omw", "už idem"; "late", "running late", "meškám" |
| photo, attachment, location | the message's kind (photo, video, sticker; file, audio, voice; location) |
| reaction | their latest message is a reaction |
| language | the conversation's language: the most common detected language of its last 20 messages |
| time of day | morning (5–11), day (11–17), evening (17–22), night, in the phone's time zone |
| contact | the conversation's stable key (learned like any other feature) |
| time since the user's last reply | under an hour, under a day, longer |

**Features of each candidate:** its intent, language, how often it answered a message, and the
features of the messages it answered.

### Confidence

The confidence of a candidate is the model's estimate of the chance that the user would answer
this message with this reply group. It is a tempered naive-Bayes posterior over the candidates
plus **something else**, the class of every answered message that no candidate answered (long
replies, media, one-off phrases):

- each class starts from how many messages it answered (a pinned reply counts one more);
- each feature of the message multiplies in how often that feature came before the class, as an
  m-estimate pulled towards the baseline rate (m = 2), so a class with little history stays neutral;
  each feature counts at the power 0.7, which keeps naive Bayes from being overconfident. A feature
  the baseline never saw (a new contact) says nothing;
- the small hand-made table of intent fits adds its weight (×0.5, in log odds): a yes/no question
  favours affirmative and negative replies, thanks favours "you're welcome", a greeting a greeting,
  an apology acknowledgements, a photo praise, love and laughter, the night "good night";
- the posteriors are normalised over the candidates and something else, so the confidences of one
  message add up to at most 1;
- half of it comes from the similar messages' vote (below), which also sums to 1, so the blend
  still does.

A suggestion shows only when:

- its confidence is at least the threshold (**Only show confident suggestions**, default **10 %**);
- the message supports it: its features and intent fit favour it over an average answered
  message, or at least 2 similar answered messages got it. A frequent reply such as "ok" therefore
  never shows on frequency alone;
- it is in the conversation's language, or has no language (with no known language, any);
- it is not the group of the user's own last message in the conversation;
- it is the best of its intent (other replies compare by group), so never three kinds of "ok".

When something else is likely, as after a long message, a link or media without a question that
the user usually answers at length, nothing shows. Each suggestion carries its top reasons
("answered 14 messages", "you answered 6 similar messages with this", "often answers questions",
"fits yes/no questions").

### Similar messages

Besides the features, the model remembers each message the user answered as a **vector** and what
he answered it with: the reply group, or **something else** (a long reply, media, a one-off
phrase). For an incoming message it finds the most similar answered ones and lets them vote.

- **Vectors:** built in the core from the message's text with no model file: its normalised words
  and their letter trigrams, hashed into 512 numbers and scaled to unit length, so "are u coming
  to the party?" sits close to "Are you coming to the party tonight?". The text itself is never
  stored; only the vector, the group it was answered with, the conversation's stable key, the
  message's features and the time are (data-model.md "Reply bank").
- **Vote:** the 12 most similar answered messages with a similarity of at least 0.25 vote for
  what answered them, each with its similarity squared, half again as much from the same
  conversation; something else starts with one vote, so a few weak neighbours stay humble.
- **Blend:** a candidate's confidence is half the naive-Bayes posterior and half the vote. Two or
  more similar answered messages also count as the message's support, and add the reason "you
  answered 6 similar messages with this".
- **Regression:** a softmax regression over the same vectors and features learns online from each
  answered message. On the replay it did not beat the vote, with the lexical vectors or with the
  language model's, so its weight is 0. A calibration that gives it weight trains it on the answered
  messages in order; with weight 0 it is not trained.
- **Live and rebuilt:** each answered message is added when the user's reply is stored, once by
  the reply's native ID; Rebuild and the backfill recompute all of them. Clear all learned data
  deletes them.

### Language model

**Language model** (off by default) adds meaning to the vectors: a static multilingual embedding
table, [minishlab/blink-multilingual-64M](https://huggingface.co/minishlab/blink-multilingual-64M)
(MIT, 100+ languages, Slovak and English among them). There is no ML runtime and no LLM: a text is
split into the model's WordPiece tokens in the core, in Go, and its vector is the normalised mean of
its tokens' rows, 256 numbers.

- **Download:** when the user turns it on, the core fetches the model's two files (its
  `tokenizer.json`, 8 MB, and `model.safetensors`, 256 MB) once, from the revision pinned in
  `deps.lock`, and checks each size and SHA-256. On Android it downloads only while the phone is on
  Wi-Fi or Ethernet; it waits for Wi-Fi, stops when the phone leaves it and starts over on the next
  Wi-Fi. On macOS it downloads at once.
- **Trimmed:** the core keeps only the tokens written in Latin (with its extensions), Cyrillic,
  symbols and emoji, about 115,000 of 250,000, each row as 8-bit integers with a scale, in one file
  of about 31 MB (`models/blink-multilingual-64M.most` in the data folder), and deletes the
  downloaded files. Words in other scripts are unknown to it and add nothing. While it is on, the
  core keeps the table in memory, about 40 MB.
- **Joined, not replacing:** with the model ready, a message's vector is the lexical vector and the
  model's side by side, weighted so that the similarity of two messages is 0.7 times the lexical
  similarity plus 0.3 times the model's. The lexical vectors catch the user's own spellings and
  typos; the model adds paraphrases and other languages ("Prídeš večer?" near "Coming tonight?").
- **Until it is ready** (not downloaded, waiting for Wi-Fi, or failed), the lexical vectors serve
  alone, as before. When it becomes ready, the core rebuilds the bank once in the background, so
  every stored vector comes from the same embedder; the stored vectors name it (data-model.md
  "Reply bank").
- **Turning it off** deletes the model's file and rebuilds the vectors with the lexical ones alone.

**Calibration.** The default threshold comes from replaying the user's own history in time order:
for each message he answered, the model ranks with only what it had learned before it, and a shown
suggestion is a hit when its group is the one he replied with. On the calibration of 2026-11-24
(357 answered messages, 161 of them with a short reply; the first 50 only learned, 307 replayed),
with the similar messages blended in:

| Threshold | Messages with a suggestion | Hit (same group) | Same intent |
|---|---|---|---|
| none | 79 % | 7 % | 10 % |
| 5 % | 33 % | 12 % | 16 % |
| 10 % | 16 % | 15 % | 19 % |
| 15 % | 11 % | 12 % | 15 % |
| 20 % | 7 % | 10 % | 15 % |
| 30 % | 4 % | 18 % | 18 % |
| 40 % | 2 % | 20 % | 20 % |

Naive Bayes alone, on the same replay, showed a suggestion for 24 % of the messages at 10 % with
8 % hits, and for 5 % at 40 %. Only 31 of the 307 replayed messages were answered with a phrase the
bank already held as a candidate, so no model reaches more than about 10 % of all answered
messages on this history. The default of 10 % shows chips for about one answered message in six,
right about one time in seven, the best hit rate of the thresholds that still show regularly.
`replies.Calibrate` runs the replay, `replies.CalibrateWith` with the similar messages and a
chosen embedder.

The language model was chosen on a second replay of 2026-11-25 (319 replayed messages): shown
messages and hits (a shown chip was his reply), at three thresholds.

| Model | 5 % | 10 % | 20 % |
|---|---|---|---|
| Naive Bayes alone | 127 shown, 8 hits | 76, 7 | 32, 2 |
| + lexical vectors (the default) | 102, 12 | 47, 8 | 21, 2 |
| + language model vectors alone | 98, 10 | 47, 4 | 19, 2 |
| + both, 0.7 lexical and 0.3 model (Language model on) | 97, 11 | 45, 7 | 19, 2 |
| + language model vectors and the regression (0.5 and 0.2) | 74, 8 | 35, 5 | 18, 4 |

On this history, which is mostly English and short, the model's vectors alone do worse than the
lexical ones and joined with them about the same; differences of one or two hits are within
chance. That is why the model is joined rather than replacing, and off by default: it costs a
264 MB download and 31 MB of storage for paraphrases and other languages the replay barely
contains.

The model takes well under 5 ms per message on a phone: it scores at most 30 candidates against
about ten features and compares one vector with each answered message, from an in-memory copy of the bank that is re-read after each change.
`go test -bench Rank ./replies` measures it.

### Where learned suggestions appear

- **In a chat:** when the last message of the target chat is someone else's, a row of chips sits
  above the composer, one per suggestion. The target chat is the channel in the channel view, and
  the chat the Send dropdown targets in the person and merged group views; the suggestions are
  ranked for that chat, with its language and contact. Tap a chip to send its text to the selected
  existing chat, exactly as if the user had typed it and pressed Send; in the mux assistant chat it
  is the user's next message, so there only phrases without action words are offered (see
  [mux-ai.md](mux-ai.md#prompt-injection-safety)). Chips show only in chats whose Send works now, so a read-only,
  disconnected or history-only chat shows none. Long-press the chip to edit the text in the composer. The row hides while the user
  types, replies to or edits a message, and once the user sends. **Show in chats** turns it off.
- **In notifications:** the suggestions become the Reply action's choices
  (`RemoteInput.setChoices`), next to any system suggestions. Tapping one sends it, like typed text,
  then marks the chat read the way the Reply action does; once the user has replied, the choices go.
  In Incognito, **Reply · sends a read receipt** explains what a successful send can release in
  a chat with receipt support. [Incognito](chat-networks.md#incognito) describes the receipt scope.
  **Show in notifications** turns suggestions off.

### Incoming Mux AI suggestions

Mux AI uses only the eligible evidence in its incoming batch. It suggests a reply only when it can
write a useful, ready-to-send response grounded in that conversation. A suggestion belongs to the
exact active profile, account, chat and incoming message that allowed it. It is saved when the
batch succeeds and expires after 24 hours. A newer message, edit, redaction, reply, or change in
eligibility hides it. Mux checks the same information again when the user uses the chip.
The composer reads it through `replies.incoming` with the profile, chat and incoming item IDs.

These suggestions stay on the device that processed the batch. They do not become notification
choices or learned suggestions and are only copied into a draft by the user's long-press.

### Shown this week

Each time learned suggestions show for an incoming message, in a chat's chip row or as a
notification's choices, the core notes that message's native ID, where it showed (`chat` or
`notification`) and when; a message counts once however often its chat is opened. Only those three
fields are kept, never the text or the suggestions, and notes older than 30 days are dropped. The
Settings page counts the messages of the last 7 days. Like the bank, the notes stay on the device
and **Clear all learned data** deletes them.

### Battery

Suggestions are computed only when a message notification is posted or a chat is opened (and when
a new message arrives in the open chat). Each sent message updates the bank once, when it is
stored. There is no timer and no background loop (see [battery.md](battery.md)).

### Backfill and Rebuild

- **Backfill:** at the first start with learned suggestions on (new installs, and existing ones
  where the user never turned them off), and at the first start after the model's layout changes
  (the `model_version` preference), the core scans the stored messages of the last 2 years in the
  background, never on the main thread, with progress on the Settings page. It takes about a tenth
  of a second on a typical history. Turning learned suggestions on again later starts it when the
  bank was never built. **Rebuild from my messages** runs the same scan.
- A rebuild is idempotent: it recounts every group from the stored messages, so two rebuilds give
  the same bank. Pinned replies and deleted groups are kept, with their flags.
- **Clear all learned data** deletes every tracked group, count, deletion and pinned reply. The
  switches keep their state; with learned suggestions still on, new sends start a new bank.
- The data is the user's own: deleting a chat or an account keeps the bank, whose per-contact
  counts simply stop matching anything.

## Settings → Messaging → Suggested replies

The page opens from Settings → Messaging; Settings → Notifications has a **Suggested replies in
notifications** shortcut to it.


The page explains that learned replies stay on this device and that incoming Mux AI uses the
approved provider.

- **What it learned:** shown while learned suggestions are on, so the user can see the model
  working: "Learned from 277 of your replies across: WhatsApp 76, Slack 60, Messenger 51, …" (the
  bank's counted messages, by the network of each sent message, largest first; a message whose chat
  was deleted counts in the total only), "Shown 12 times this week" (below), and the current
  threshold ("Showing suggestions at least 10% sure").
- **System suggestions in notifications:** on by default.
- **Show in chats** (on): shows learned and available incoming Mux AI suggestions in the composer.
- **Learned suggestions:** on by default. Under it, shown while it is on:
  - **Show in notifications** (on), with the same threshold as chats;
  - **Candidates to consider:** 10, 20 or 30 (20);
  - **Only show confident suggestions:** a slider from **Fewer** to **More**, with its value ("Only
    when at least 10% sure"): the threshold from 80 % down to 5 %, in steps of 5 (10 %). At most
    5 suggestions show at once; that limit is not a setting.
  - **Live examples**, under the slider: the user's last 10 chats whose latest message is someone
    else's, the newest chat of each network first and then the newest of the rest, so several
    networks show. Each has the network icon, the contact's (or chat's) name, the last incoming
    message on one line, and the chips that would show at the slider's current value; the other
    candidates are greyed out with their confidence. They follow the slider as it moves. The core
    reads them once while the page is open (and again when the bank changes), off the main thread,
    with every candidate's confidence, and the page applies the slider itself. They are the
    user's own messages, shown only on his device, and never logged.
  - **Fading half-life:** 7, 14, 30, 60, 90, 180 or 365 days (60).
  - **Language model** (off): "Compares messages by meaning, in 100+ languages. Downloads 264 MB
    once on Wi-Fi and keeps 31 MB." Under it, while it is on, its state: "Waiting for Wi-Fi",
    "Downloading… 45%", "Preparing…", "Ready · 31 MB" or "Download failed: …" (it tries again
    when turned off and on, or at the next start).
- **Rebuild from my messages**, with progress, and **Clear all learned data**, which asks first.
- **Try a message:** a field for an incoming message; it lists the candidates the model would
  consider, each with its confidence and reasons ("Yes · 62%"). The ones that would not show are
  greyed out and marked "hidden", so the slider can be tuned. Nothing is sent.
- **Current suggestions:** the learned candidates, ranked by score, each with its display form,
  uses, last used, score, language and variants, and **Pin** and **Delete**.
- **Pinned replies:** add, edit and remove phrases. They never expire.
- **All tracked phrases:** every group, faded and single-use ones included, with the same details
  and its state (suggested, faded, 1 use, pinned, deleted); **Delete**, or **Restore** for a
  deleted one.

## Core API

- `replies.settings` answers the settings; `replies.set` changes any of `system`, `learned`,
  `chats`, `notifications`, `candidates`, `half_life_days`, `min_confidence` (5 to 80) and
  `language_model`, and answers the settings. Turning `learned` on when the bank was never built starts the backfill.
- `replies.status` answers the settings, the rebuild's progress (`running`, `scanned`, `total`,
  `built_ts`), the counts (`groups`, `candidates`, `pinned`, `deleted`), `learned_from` (how many
  of the user's messages the bank counted) with `learned_by_network` (`network`, `uses`, largest
  first), `shown_week`, the incoming messages that got learned suggestions in the last 7 days, and
  `language_model`: its `state` (`off`, `waiting_wifi`, `downloading`, `preparing`, `ready` or
  `failed`), the bytes `done` of `total`, the kept file's `size` and the last `error`.
- `replies.list` answers the groups, the candidates only or (`all`) every group, each with `id`,
  `text`, `intent`, `lang`, `uses`, `last_ts`, `score`, `pinned`, `deleted`, `state` and
  `variants` (`text`, `uses`).
- `replies.suggest` answers the suggestions (`text`, `group_id`, `intent`, `confidence`, `why`) and
  the detected `lang` for a conversation's latest incoming message (`conversation_id`), only those
  that show; for a merged person chat (`person_id` and `profile_id`); or, for a typed `text` (Try a message), every candidate considered, with `hidden` on
  those under the threshold. It answers none while learned suggestions are off.
- `replies.examples` (`limit`, default 10) answers the live examples: each with
  `conversation_id`, `network`, `title`, the last incoming `text`, and every candidate considered,
  best first, with its `confidence` and `supported` (the message supports it), with no threshold
  applied. Nothing of it is logged.
- `replies.pin` (`text`, or `group_id`), `replies.unpin`, `replies.edit_pin` (`group_id`, `text`),
  `replies.delete`, `replies.restore` (`group_id`), `replies.rebuild` and `replies.clear`.
- The `replies.progress` event carries the rebuild's progress, and `replies.changed` follows any
  change of the bank.
- Each `item.added` event that notifies carries `system_replies` (true or false), the learned
  `replies` (a list of texts, when learned suggestions and **Show in notifications** are on) and
  `reply_note`, the Reply action's Incognito note, or "".
