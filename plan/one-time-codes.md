# One-time codes plan

Find one-time codes (OTP, 2FA, verification, login codes) in incoming SMS/RCS, email, WhatsApp,
Telegram, Signal and other chats. Show each code where it can be used at once: a notification with a
**Copy 123456** button, an in-app banner, and optionally the clipboard. This is reference
material. Behaviour that becomes intended goes into the root docs ([views.md](../views.md),
[apps.md](../apps.md), [safety.md](../safety.md), [roadmap.md](../roadmap.md)).

Facts marked **[unverified]** must be checked on the phone before code depends on them.

## 1. Prior art

### Apple (iOS, iPadOS, macOS)

- **Security Code AutoFill** (iOS 12, macOS Mojave). When an SMS with a code arrives in Messages,
  the QuickType bar above the keyboard offers "From Messages 123456" in any field marked as a
  one-time-code field (`textContentType = .oneTimeCode`), or one the system guesses is. One tap
  fills it. Nothing is copied to the clipboard. On the Mac, Safari offers codes that the iPhone
  forwards through Text Message Forwarding.
- **Mail codes (iOS 17, macOS Sonoma).** The same suggestion is offered for codes in Apple Mail.
- **Delete After Use** (iOS 17; "Clean Up Automatically" before 17.4). Settings → Passwords →
  Password Options → Verification Codes. A message or email whose code was autofilled is deleted
  afterwards. Only autofilled codes count: a code the user copies by hand stays. The first time,
  iOS asks whether to turn it on. Deleted messages go to Recently Deleted.
- **iOS 26 / macOS Tahoe** extends this to third-party apps. Codes are taken from WhatsApp, Gmail
  and other apps' notifications, and on the Mac third-party browsers can fill them. Per WhatsApp's
  docs, iOS reads the code from the push notification, so it does not trigger while WhatsApp is in
  the foreground. Only numeric codes of 3 to 8 digits are detected. Settings has a per-app list of
  apps that may supply codes. The details come from press and Meta's docs **[unverified]**.
- **Domain-bound codes.** `@example.com #123456` as the last line binds a code to a site (shared
  with WebOTP). Apple then offers the code only on that domain.

What makes it great: zero taps beyond the suggestion, no clipboard, the suggestion appears exactly
where the code is needed, and it cleans up. Weaknesses: it is invisible until the field is focused,
and it does not work for alphanumeric codes.

### Google Messages

- An SMS with a code gets a **Copy** action button (shown as "Copy 123456" **[unverified wording]**)
  in its notification, in place of Reply. Tapping it copies the code without opening the app. This
  comes from Android's conversation actions (an AOSP `CopyCodeActivity` handles a "copy" action
  and shows a toast).
- **Auto-delete OTPs after 24 hours:** Messages settings → Message organization. It deletes
  detected OTP messages after 24 hours, used or not.
- With "Autofill with Google" turned on, **verification code autofill** offers codes from Google
  Messages in OTP fields of apps and Chrome (Settings → Google → Autofill → SMS verification codes
  **[unverified on current versions]**).

### Gmail

- Since September 2026 Gmail for Android and iOS shows a **Copy code** button under the subject of
  2FA emails, in the list and in the email. It copies without opening the email. There is no such
  button in Gmail's notifications; commenters asked for one.

### WhatsApp

- Business authentication templates have fixed text: "*<code>* is your verification code.",
  optionally "For your security, do not share this code." and a footer "This code expires in N
  minutes." (1 to 90). The text is localised per language. The buttons are **Copy code** (copies),
  **One-tap autofill** (Android: opens the business's app with the code) and **Zero-tap** (Android
  broadcast to the business's app).

### Android platform

- **SMS Retriever API** (Play services). An app receives only SMS addressed to it by an 11-character
  app hash in the message, with no permission. **SMS User Consent API.** An app asks to read the
  next single SMS with a code, within 5 minutes, after a consent sheet. Both serve an app verifying
  its own user's phone number. Neither lets `most` see codes meant for other apps, so neither is
  useful here.
- **Android 13+ clipboard.** The system shows its own confirmation with a preview whenever an app
  copies. Apps should not add their own toast on 13+, or the user sees two. A clip flagged
  `ClipDescription.EXTRA_IS_SENSITIVE` (`android.content.extra.IS_SENSITIVE`) shows dots in that
  preview and in keyboards' clipboard chips. Android 13+ clears the clipboard after a time on its
  own (about an hour **[unverified]**).
- **Android 10+ clipboard access.** Only the focused app or the default keyboard can *read* the
  clipboard. Writing from the background is allowed **[unverified on Android 15/16 and One UI]**.
- **Android 15 sensitive notifications.** Android System Intelligence classifies notifications.
  Notifications with a 2FA code are withheld from notification listeners that lack
  `RECEIVE_SENSITIVE_NOTIFICATIONS`, a role|signature permission. Such listeners see "Sensitive
  notification content hidden" instead (this broke KDE Connect and Phone Link). The workaround on
  a personal phone is `adb shell cmd appops set --user 0 <package> RECEIVE_SENSITIVE_NOTIFICATIONS
  allow`. Whether that survives app updates is **[unverified]**.
- **Android 16** also redacts detected OTP notifications on the lock screen.
- **Android 17 SMS OTP protection.** Delivery of SMS in SMS Retriever or WebOTP format is delayed by
  3 hours for apps that are not the intended recipient, whatever their target SDK. For apps that
  *target* API 37, every standard SMS that contains an OTP is delayed by 3 hours: the
  `SMS_RECEIVED` broadcast is withheld and SMS provider queries are filtered. The default SMS app
  and companion apps are exempt.

### Others

- **Beeper.** There is no OTP feature that the search found.
- **1Password.** It fills TOTP after filling a password, and on some clients copies it automatically.
  It clears the clipboard after 90 seconds by default. A staff answer says an auto-copied OTP is
  cleared after 30 s and the previous clip restored **[unverified]**.
- **Bitwarden.** "Copy TOTP automatically" after autofill, and a "Clear clipboard" setting (10 s to
  5 min, or Never; off by default). Users report it does not clear keyboards' clipboard histories.
- **F-Droid OTP helpers** (e.g. OTP Helper, SecureOTP). They use a notification listener to
  auto-copy codes and post their own copy notification. On Android 15 they need the appops grant.

### Extraction heuristics compared

Reviewed after a calendar "Updated invitation" email was offered as a code. The current rules are in
[views.md](../views.md#one-time-codes).

- **Apple.** Apple documents no rules ("iOS detects when an SMS message contains a one-time code",
  https://developer.apple.com/documentation/security/one-time-codes). Observers found that a keyword
  such as "code" is needed and codes are numeric (https://www.benthamsgaze.org/?p=2664). For iOS 26's
  codes from other apps' notifications, only numeric codes of 3–8 digits are detected
  (https://developers.facebook.com/documentation/business-messaging/whatsapp/templates/authentication-templates/keyboard-suggestions).
  The domain-bound last line is `@example.com #123456` (https://github.com/WICG/sms-one-time-codes).
- **Android SMS Retriever / User Consent / WebOTP.** These are formats, not detectors. Retriever
  needs at most 140 bytes, the code and an 11-character app hash
  (https://developers.google.com/identity/sms-retriever/verify). User Consent needs a 4–10 character
  alphanumeric string with a digit, delivered within 5 minutes
  (https://developers.google.com/identity/sms-retriever/user-consent/request). WebOTP's last line is
  `@host #code` (https://developer.chrome.com/docs/identity/web-apis/web-otp).
- **AOSP's notification OTP detector** (Android 15 sensitive notifications,
  `NotificationOtpDetectionHelper` in ExtServices,
  https://android.googlesource.com/platform/packages/modules/ExtServices/+/refs/heads/main/java/src/android/ext/services/notification/NotificationOtpDetectionHelper.java):
  - candidates of 5–8 letters or digits with a digit, or exactly 4 digits, or `123 456`;
  - rejects dash dates, 10-digit phone numbers, 19xx/20xx years, and three lowercase letters in a row;
  - needs a context word within 50 characters, in the same or the previous sentence: pin, passcode,
    TAN, otp, 2fa, two-factor, login, auth, code, secret, verify, one-time, access, validate.
    "confirm"/"confirmation" were removed because confirmation numbers are not codes;
  - checks only message, email and social notifications, and only English.
- **Gmail's Copy code chip** (September 2026, Android and iOS) sits under the subject and sometimes
  in the list; Google publishes no criteria
  (https://www.androidauthority.com/gmail-copy-2fa-codes-inbox-3713263/,
  https://9to5google.com/2026/09/19/gmail-copy-code/). Google Messages' OTP detection is described
  as machine learning, with no published rules.
- **Open source.**
  - XposedSmsCode (https://github.com/tianma8023/XposedSmsCode) needs a keyword first, takes 4–8
    digits within 30 characters, and ranks 6 digits, then 4, then other numbers, then alphanumerics.
  - OTP Helper (https://github.com/jd1378/otphelper) has many languages' phrases, skips amounts and
    currencies, and ignores "discount code", "barcode" and the like. It strips addresses, domains
    and "Ending 1234" first.
  - MessAuto (https://github.com/hxhlb/MessAuto) needs a configurable trigger keyword.
- **What they share:** a keyword is always required; a 30–50 character window; 4–8 digits;
  6 digits ranked first; exclusions for dates, phones, years, amounts, card endings and links.
- **What none has:** calendar and meeting exclusions. AOSP even counts "pin" and "access", so a
  dial-in "Access code: 123 456" plausibly passes. `most` adds:
  - calendar mail and meeting exclusions;
  - weak keywords (PIN, TAN);
  - the 1,000-character email window;
  - Tracking's numbers;
  - a 10-minute freshness;
  - user rules.

### Great and annoying

- **Great:**
  - the code is visible without opening anything;
  - one tap (or zero) gets it where it is needed;
  - the user stays in the app they were logging into;
  - the code names its service;
  - used codes do not pile up.
- **Annoying:**
  - two notifications for one code (the native app's and the aggregator's);
  - a copy action that opens the app or leaves the shade open;
  - a double "Copied" toast on Android 13+;
  - auto-copy clobbering something the user had copied;
  - codes left forever in clipboard history;
  - false positives: a "Copy 2026" button on a date, or an amount;
  - codes on the lock screen.

## 2. Sources in `most`

| Source | Path | Latency into `most` | Before the native app's notification? |
|---|---|---|---|
| SMS / RCS | gmessages long-poll via Google's relay, from Google Messages on the same phone | ~1–3 s after Google Messages has it **[unverified]** | **No.** Google Messages receives first and posts its own notification (with Copy) before relaying |
| Gmail | IMAP IDLE on All Mail | Gmail's IDLE push is usually seconds, sometimes tens of seconds **[unverified]** | Often **yes or the same**; Gmail's FCM push is not faster in general **[unverified]** |
| WhatsApp | whatsmeow linked device; the server fans out to every device | Sub-second while connected | Often the same; can be **before** when the WhatsApp app waits for FCM. Codes rarely matter for WhatsApp itself; businesses send codes for their own apps |
| Telegram | gotd session; "Telegram" (service account 777000) login codes, and the "Verification Codes" chat of Telegram Gateway for third parties | Sub-second | The same. A Telegram login code in `most` is useful when logging in Telegram Desktop or a new phone |
| Signal | linked device | Sub-second | The same. Few services send codes over Signal |
| Messenger, Instagram, Discord, Slack, X, LinkedIn | connectors | Sub-second to seconds | Rare sources of codes; the same detector covers them |
| Other apps' notifications | `NotificationListenerService` (P3) | Instant, by definition just after the app's own notification | **No.** On Android 15+ OTP notifications are hidden from `most` without the appops grant |
| Native SMS read (P3) | `READ_SMS` + `ContentObserver` or `SMS_RECEIVED` | Instant | The same time as Google Messages. Only while `most` targets SDK ≤ 36: at target 37 OTP SMS arrive 3 h late (§1) |

- **Telegram login codes.** Telegram's own login code is a high-value secret: it logs a new
  session into the account. Telegram is reported to invalidate a code it sees forwarded in a chat
  **[unverified]**. `most` never sends or forwards codes, so this matters only as a rule: no
  "share code" action.

## 3. Detection

### Pipeline

1. **Normalise** the text: plain text (email summary/plain part, or HTML converted to text),
   NFKC, collapse whitespace, map typographic dashes to `-`, strip zero-width characters.
2. **Gate** on keywords. No keyword means no code, except for WhatsApp authentication templates,
   and senders known for codes.
3. **Candidates**: tokens that look like codes:
   - 4–8 digits: `123456`;
   - grouped digits: `123-456`, `123 456`, `12 34 56`, which are joined;
   - prefix forms: `G-123456` (Google), which copies `123456`, while the issuer becomes Google;
   - alphanumeric, 4–10 characters, uppercase letters with at least two digits: `A7K9Q2`. A word
     is never a code.
4. **Reject** false positives (below).
5. **Score** each candidate and keep the best one if it passes the threshold.
6. **Issuer** and **expiry** extraction.

### Keywords

The keywords are matched case-insensitively, diacritics-insensitively and on word boundaries:

| Language | Strong (code nouns) | Context |
|---|---|---|
| English | code, passcode, OTP, one-time password, one time pin, verification code, security code, login code, sign-in code, confirmation code, authentication code, 2FA, PIN, TAN | verify, confirm, sign in, log in, expires, valid, do not share, don't share |
| Slovak | kód, overovací kód, overovací, jednorazový kód, jednorazové heslo, bezpečnostný kód, prihlasovací kód, autorizačný kód, PIN, SMS kód | platný, platnosť, overenie, prihlásenie, neposkytujte, nezdieľajte, nikomu |
| Czech | kód, ověřovací kód, jednorázový kód, jednorázové heslo, přihlašovací kód, autorizační kód | platný, ověření, přihlášení, nesdělujte |
| German | Code, Bestätigungscode, Sicherheitscode, Verifizierungscode, Einmalpasswort, TAN, mTAN | gültig, Anmeldung, nicht weitergeben |
| Spanish, French, Italian, Polish, Hungarian | código, code de vérification, codice, kod weryfikacyjny, kód (HU "kód", "ellenőrző kód") | válido, valable, valido, ważny, érvényes |

The table can grow; each language is a data entry, not code.

### False positives

A candidate is rejected when:

- **Amounts:** next to a currency (`€ $ £ Kč EUR USD CZK`, `,-`) or with a decimal separator
  (`1 234,56`, `12.50`);
- **Dates and times:** `2026`, `12.11.2026`, `11/12`, `14:30`, and a 4-digit year 1900–2099 not
  right after a code keyword;
- **Phone numbers:** a leading `+`, 9 or more digits with phone grouping, or "tel"/"call"/"volajte"
  nearby;
- **Order, tracking and reference numbers:** after "order", "objednávka", "č.", "#", "invoice",
  "faktúra", "tracking", "zásielka", "AWB", "ref", "variabilný symbol", "VS", "IBAN", or longer than
  8 digits;
- **URLs and email addresses:** inside them;
- **Card fragments:** "ending in 1234", "**** 1234", "končiacou na 1234";
- **Not now:** history, the user's own messages, and items older than 15 minutes when they arrive.

### Scoring

Scores add up: keyword on the same line +3, keyword within 40 characters +2, typical length (6
digits) +1, a "do not share" or expiry phrase +1, a code-heavy sender (short code, alphanumeric SMS
sender ID, `no-reply@`/`noreply@`/`security@`/`verify@`, Telegram 777000 or the Verification Codes
chat, a WhatsApp business account) +1, alone on its line or bold (`*123456*`, `<b>`, big font) +1,
more than one candidate −1, a reject context −∞. **High** is ≥ 5, **medium** is 3–4, and below
that nothing is shown. Only high codes are auto-copied; medium codes still get the Copy button.

### Issuer (service name)

The issuer is taken from the first of these that gives a name:

1. A pattern: "Your <X> code", "<X> verification code", "<X>: 123456", "code for <X>", "kód pre <X>",
   "[<X>]", or the `G-` prefix (Google).
2. An SMS alphanumeric sender ID ("Revolut", "AirBank").
3. The email `From` display name, or else the second-level domain ("accounts.google.com" → Google).
4. The WhatsApp business name, or the chat's title.
5. Otherwise the conversation's title.

### Expiry

Matched phrases: "valid for 10 minutes", "expires in 5 min", "within 15 minutes", "platný 10
minút", "platnosť 5 min", "gültig für 10 Minuten", "expire dans 10 minutes", WhatsApp's "This code
expires in N minutes.", plus seconds and hours. Without one, a code expires after **10 minutes**.

### Email (Gmail)

- The detector runs on the email's plain text: the text part, else the HTML converted by the same
  converter as the summary. It checks the subject too ("Your code is 123456", "123456 is your
  Microsoft code").
- In HTML, a candidate inside a visibly emphasised element gets the "alone/bold" bonus: font-size
  ≥ 20 px, `<strong>`/`<b>`/`<h1-3>`, letter-spacing, or a lone table cell. That covers the big
  styled code box most services use.
- Hidden preheader text is ignored: it is dropped already.

### Test corpus

`deliverable/core/otp/testdata/corpus.jsonl` holds one case per line: source, sender, text (or
HTML), and the expected code, issuer and expiry, or none. The cases are synthetic but use real
phrasing. They cover:

- English and Slovak first, then Czech, German, Spanish, French, Polish and Hungarian;
- Google `G-`, Microsoft, Apple, Revolut, banks (TAN), Telegram's login message, the WhatsApp
  template, and an HTML Gmail code box;
- negatives: an amount, an order number, tracking, a date, a phone number, a meeting time, a card
  ending, a PIN reminder with no code, and chat banter with numbers.

The test asserts every expected outcome. A failure prints the case. The corpus is the place to add
every false positive found in use.

## 4. UX

### 4.1 Heads-up notification, recommended

- A code item is posted as its own notification on a new **"One-time codes"** channel (high
  importance; the user can change its sound and visibility). It replaces the item's usual message
  notification, so `most` posts one notification per code, not two.
  - **Title:** the code in large text, grouped ("123 456"). **Text:** "Revolut · SMS" (issuer ·
    source). **Subtext:** "Expires in 10 min".
  - **Copy 123456** is the main action. **Mark read** follows the chat's receipt policy.
- **Copy does not open `most`.** The action starts a translucent, no-UI `CopyCodeActivity` that
  copies the code (marked sensitive), withdraws the notification and finishes. Starting an
  activity collapses the shade, so the user is back in the app where they were logging in
  **[unverified on One UI]**. A broadcast receiver would leave the shade open, and Android 12+ no
  longer lets apps close it.
- **No own toast on Android 13+,** because the system shows its confirmation. On Android 10–12 a
  short "Code copied" toast.
- The notification is withdrawn at expiry (`setTimeoutAfter`), when the code is copied, and when
  the conversation is read anywhere.
- **Lock screen:** the public version reads "Verification code · Revolut", with no code. The Copy
  action requires unlocking (an activity intent does from the lock screen;
  `setAuthenticationRequired(true)` on API 31+).
- **Duplicate with Google Messages.** For SMS, Google Messages has already notified with its own
  Copy. `most` still posts (Matus's inbox is `most`). Turning off Google Messages' notifications
  is the user's choice.

### 4.2 In-app banner

While `most` is in the foreground and a code arrives in a chat other than the one on screen, a
banner slides in at the top:

- a large monospace code, the issuer and source ("Revolut · SMS · expires in 9:41");
- **Copy** and **✕**, tap-to-open-chat on the rest.

It stays until it is dismissed, copied or expired, and it never steals focus. With auto-copy on
(§4.3) the banner says "Copied" instead of offering Copy. While `most` is in the foreground the
banner replaces the notification.

In the chat itself, the code in the bubble is underlined and tap-to-copy. A small **Copy code**
chip is shown under the bubble until expiry.

### 4.3 Auto-copy

- **How:** the app writes the clip with `EXTRA_IS_SENSITIVE`, so the system's preview and the
  keyboard's chip show dots. Gboard and Samsung Keyboard then offer the recent clip as a one-tap
  chip in the suggestion strip **[unverified durations]**. That is the closest Android gets to
  Apple's QuickType suggestion for a sideloaded app.
- **Trade-offs:**
  - it overwrites the user's current clip, and the app cannot read it back from the background to
    restore it;
  - keyboard clipboard histories keep the code;
  - every app that can read the clipboard (the focused app, the keyboard) sees it;
  - an unlocked phone lying on a table would hold codes for anyone.
- **Clearing:** `clearPrimaryClip()` from the background is blind: it would also clear something the
  user copied after the code. So `most` does not clear the clipboard; it relies on Android 13's
  automatic clearing and the sensitive flag. Bitwarden and 1Password clear blindly and users
  complain.
- **Recommendation:** auto-copy is **off by default**, a single switch. The notification's Copy is
  one tap, and keeps the clipboard under the user's control. With auto-copy on, only high-confidence
  codes are copied, only while the phone is unlocked, and never for Telegram's own login code.

### 4.4 Keyboard / autofill integration

- **AutofillService:** Android allows **one** autofill service system-wide. Matus uses Bitwarden;
  `most` taking that slot would lose password autofill. Android 14's Credential Manager allows
  several providers, but only for passwords, passkeys and sign-in credentials, not OTP fields.
  **Not feasible** as a default; not built.
- **A custom keyboard:** no.
- **Gboard's "SMS verification codes":** this is Google's own path (Google Messages + Play services).
  A third-party app cannot feed it.
- **What works:** the sensitive clip and the keyboard's clipboard chip (§4.3).

### 4.5 Lifecycle

- **Copy** marks the code used. The notification and banner go away, and the bubble's chip shows
  "Copied".
- **Read state:** copying changes nothing: the message stays unread, no read receipt is sent and
  email is not marked `\Seen`, whatever the receipt mode. A local-only read would be undone for
  email by the next flag sync, so it is not done for any source. A later open of the chat follows
  the normal policy. This keeps the rule simple: a copy never reaches the network.
- **Expiry:** at the stated expiry (or 10 minutes) the banner and the notification disappear, the
  bubble's chip goes, and the code is no longer offered. The message itself stays.
- **Delete after use** (like Apple) would delete the SMS or move the email to Trash on the network
  after a copy. It is **not built now**: it is an automatic action on the network, and Google
  Messages already offers "Auto-delete OTPs after 24 hours" natively. It can be revisited as a P3
  opt-in for SMS and email only.
- **Hub:** a code message previews like any other message. Like Gmail's list, which shows a code
  with its Copy button, the hub is behind the unlocked phone.

### 4.6 Security

- **Never log codes.** The detector logs only "code detected" with the item id, confidence and
  length, never the digits or the text. The event field is `otp`, which the log redactor already
  masks (`code`, `otp` keys).
- **Previews:** the lock-screen version names only the service. The heads-up notification shows
  the code, because that is the point. Hub previews and the search index keep the message as it
  is: masking them would need a schema change to the FTS triggers for little gain on the user's
  own device.
- **Notification listener (P3).** It needs the Android 15 appops grant, documented in the
  connection doctor. Without it, OTP notifications from other apps are invisible to `most`.

### 4.7 macOS (later)

- A menu-bar popover when a code arrives (the code, the issuer, Copy), and a `UNNotification`
  with a Copy action through the Swift helper. `NSPasteboard` with the
  `org.nspasteboard.ConcealedType` marker, which clipboard managers honour.
- On iOS 26 / Tahoe, Apple's own code AutoFill already picks codes from Messages and Mail.

## 5. Settings

On Settings → **Notifications**:

| Setting | Default |
|---|---|
| **One-time codes**: detect codes and show Copy | On |
| **Copy codes automatically** | Off |

Everything else (sound, lock-screen visibility) is the "One-time codes" channel's own Android
settings.

## 6. Implementation sketch

### Core (Go)

- **`core/otp`** holds a pure package:
  `Detect(in Input) *Code` where `Input{Text, Subject, Sender, SenderName, Network, Title}` and
  `Code{Value, Display, Issuer, ExpiresIn, Confidence, TelegramLogin}`. It has no I/O,
  table-driven keywords, and the corpus tests.
- **Hook:** `sink.ItemAdded` in `core/api/sink.go`, the one place every source's new items pass
  through. For an incoming item that notifies (or is held) and is less than 15 minutes old, it
  runs `Detect` on the message's full body (an email's subject and plain text). It adds
  `"otp": {code, display, issuer, network, expires_at, confidence, auto_copy}` to the `item.added`
  event. There is no separate event.
- **Settings:** `otp_codes` and `otp_auto_copy` in `settings.get` / `settings.set_privacy`, stored
  as `otp_off` and `otp_auto_copy` in the core's settings.
- **Store:** no schema change. The code travels only on the event.

### App

- **`CodeNotifications.kt`:** the `codes` channel. `Notifications.onItemAdded` hands an event with
  `otp` to it, and it posts the code notification in place of the message notification. It also
  does the automatic copy when the keyguard is unlocked.
- **`CopyCodeActivity`:** translucent, `excludeFromRecents`, `noHistory`, `taskAffinity=""`. It
  copies with `EXTRA_IS_SENSITIVE`, cancels the notification and finishes. It changes no read
  state.
- **Shared Compose (`OneTimeCodes.kt`):**
  - `OneTimeCodeBanner` above every screen, fed by `item.added` events;
  - `OneTimeCodeState`, which remembers handled codes;
  - `OneTimeCodeClipboard`, which the Android app sets to its sensitive copy;
  - later, the bubble's Copy chip.

### Milestones

1. Detector and corpus tests (Go), and the event.
2. Android notification with Copy, `CopyCodeActivity`, the channel, the lock-screen version and
   expiry.
3. The in-app banner (built). The bubble's Copy chip is later.
4. Auto-copy (off by default), with no clipboard clearing.
5. Later: the notification-listener source with the appops note, macOS, and Delete after use as
   an opt-in.

### Open questions, with the choices taken

1. **Auto-copy by default?** Taken: off, with an opt-in switch.
2. **Does copying mark the message read?** Taken: no; it changes no read state, sends no receipt and
   sets no `\Seen`.
3. **Delete after use?** Taken: not now; Google Messages' native 24-hour auto-delete covers SMS.
4. **One notification or two for SMS?** Taken: `most` always posts its own; muting Google Messages
   is up to Matus.
5. **Mask codes in the hub preview and search?** Taken: no; only the lock-screen version hides the
   code.
6. **Default expiry without stated text?** Taken: 10 minutes.
