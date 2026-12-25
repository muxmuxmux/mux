# Email

Email is a native source, not a bridge. It keeps email shapes in the store and is never converted
into Matrix events.

## Earlier mail in a person chat

The merged person chat can look behind the account's usual saved range without changing
its sync checkpoint. Use a short read-only IMAP request per connected account in the
active profile. Search Gmail's All Mail and the Inbox and supported Sent folder of an
Outlook or generic IMAP account. Only exact linked email addresses can enter the provider
query. Check the received headers for a direct exchange between that account and the
selected person before requesting the body, and check again before storing it. Skip
already stored mail, drafts, unrelated correspondents and group mail. POP3 has no
targeted search route.

One pass imports a bounded page of previously uncached messages into their normal
local email threads. It never creates a provider conversation, changes server flags,
triggers arrival rules or notifications, or adds new unread badges.

## Gmail (P1)

`mux` supports several Gmail accounts at once, each its own account.

- **Protocol:** IMAP (`imap.gmail.com:993`) and SMTP (`smtp.gmail.com:465`), using Gmail's IMAP
  extensions: `X-GM-THRID` (thread id), `X-GM-MSGID` (stable message id) and `X-GM-LABELS` (labels).
  These fields need raw fetch items.
- **Libraries:** `emersion/go-imap` v1, `go-message`, `go-smtp` and `go-sasl`. go-imap v1 returns
  raw fetch items; the v2 beta client rejects the `X-GM-*` items.
- **Push:** IMAP IDLE, one connection per account, on All Mail (the mailbox with the `\All`
  special-use attribute), so received, sent and archived messages all arrive. On Android, IDLE runs
  in the same foreground service as the bridges. A dropped connection reconnects with backoff; a
  rejected login marks the account `BAD_CREDENTIALS` and is not retried in a tight loop.
- **First sync:** a new account fetches the newest 200 messages of All Mail. Later syncs fetch every
  message newer than the last one seen. Flags and labels of the last 30 days are refreshed on
  connect and every 15 minutes, and those of every stored message on connect and every 6 hours, so
  older messages never keep a stale read state.
- **Threads:** each `X-GM-THRID` is one conversation of kind `email_thread`, titled with the thread's
  subject. Each message is one `email` item keyed by its `Message-ID`, so a sent message that comes
  back through IMAP is the same item. When the server holds several copies of a message, the item
  follows the newest one.
- **Authentication:** each fetched message keeps the result of its topmost `Authentication-Results`
  header, the one the user's mail server added (`mx.google.com` for Gmail): the DMARC result and
  the From domain it was checked for. Tracking uses it as its anti-phishing gate (see
  [tracking.md](tracking.md#the-authentication-gate)), and sender logos keep the latest Gmail
  verdict per sender address and domain (see
  [sender-logos.md](sender-logos.md#authenticated-senders)). One shared helper of the email source
  parses it (`sources/gmail/authresults.go`); headers lower in the message are never used.
- **Participants:** every address in `From`, `To` and `Cc` is a `gmail` identity whose native ID is
  the lowercased address and whose `email` key is that address. The account's own address is the
  account's login, so it belongs to the self person. An address the user marked as their own (see
  [people.md](people.md#marking-yourself)) belongs to the self person too.
- **Google Docs notifications.** Google Docs relays such as `d+…@docs.google.com` and the known Docs
  comment and Drive share notification mailboxes are service routes. Keep their displayed authors,
  addresses, and Reply-To values on each email. Their service addresses and displayed authors supply
  no contact identity or merge evidence. On upgrade, rebuild contact grouping without the generated
  mail identities for these routes. The messages, reply addresses, and saved decisions about real
  contacts remain available.
- **Direction:** an email counts as sent by the user when its sender is the account's address, it
  is in the sent folder, or its sender is an address the user marked as their own. Marking and
  unmarking an address updates the stored email from it, so reply learning, "you replied" markers
  and thread direction follow the mark.
- **Sending:** a message typed in an email thread is a reply-all over SMTP, with the threading
  headers (`In-Reply-To`, `References`) that keep it in its thread and a `Re:` subject. It is sent
  only when the user taps Send.
- **Send status:** Gmail, Outlook and configured SMTP keep the submitted email in the thread.
  **Failed** means submission stopped before the end of DATA or the SMTP server explicitly
  rejected the message. **Unconfirmed** means the final DATA reply was lost or unusable, leaving
  acceptance unknown. A positive final DATA reply means **Sent**, even if connection cleanup
  fails. A provider Sent copy from the same account and with the exact Message-ID can confirm the
  same local email. On startup, a pending email whose previous process recorded no outcome
  becomes **Unconfirmed**. This recovery does not queue another submission.
- **Retry:** before the first submission, save its original profile, account, sender, SMTP
  submission identity and full envelope, including any Bcc recipients. Bcc is envelope-only.
  Keep the exact MIME bytes in protected storage, including the subject, threading headers,
  stable Message-ID and attachments. Retry a definite failure with those bytes and envelope
  through the same submission identity, updating the original email.
- **Replying to one message:** an email's **Reply** and **Reply all** answer that message, not the
  thread's latest: Reply goes to its `Reply-To` or sender, Reply all also to everyone else on it
  except the user. The reply carries that message's `In-Reply-To` and `References` and is sent from
  the account that received it.
- **New email:** a new message with recipients, a subject and a body starts a new thread. It is
  stored at once in a new `email_thread` conversation of the sending account. When Gmail files the
  sent message in All Mail, the item moves by `Message-ID` into the conversation of its Gmail thread
  and the provisional conversation is removed.
- **Sending account:** for a new email to a contact, the default is the send-capable account last used for
  that address, otherwise the first available account in Gmail, Outlook, IMAP and POP3 order.
  The user can pick another.
  In the New conversation picker, a directly typed email address opens the ordinary contact
  conversation page with an inline email composer for that exact recipient. It shows the
  accessible contact name and picture when the exact address has one unambiguous local match,
  and the address when it does not. The timeline shows stored mail from or sent to that address
  in the active profile. Opening it creates no contact, conversation, draft or send. The sender
  choices are the active profile’s connected email accounts that support sending, including IMAP
  and POP3 accounts with SMTP configured. The last eligible account used for that address is the
  default when known, otherwise the first eligible account. The conversation shows when no sender
  is available. Sending requires an explicit tap and rechecks the selected account. An autosaved
  draft stays in the account that created it, even if the user chooses a different sender for
  delivery. The composer shows the draft account when it differs from the sender.
- **Drafts** sync with Gmail's Drafts mailbox (the `\Drafts` special-use mailbox), text only:
  - **Kinds:** a draft that replies in a Gmail thread is that thread's composer draft in `mux` (the
    channel view's draft of the email thread). A draft of a new email is a standalone draft with its
    account, To, Cc, Subject and body, which the Drafts view lists.
  - **Export:** a draft typed in `mux` is saved to Gmail 10 seconds after typing stops, never on
    every keystroke: the new version is appended to Drafts with `\Draft`, and the previous version
    moves to Trash. A reply draft carries the thread's `In-Reply-To` and `References` and goes to
    the reply-all recipients. Clearing the draft in `mux` deletes it in Gmail; sending removes it.
    A save or deletion that failed, or that closing `mux` cut short, is kept and made again at
    the next import.
  - **Closing:** closing a new email keeps everything typed so far as its draft, including text typed
    just before closing. Sending or **Discard** removes the draft, and no later save brings it back.
  - **Import:** Gmail's drafts are read on a connection of their own, as a poll (see
    [battery.md](battery.md#polls)): every 5 minutes while the app is open, the screen is on or the
    phone is charging, once when the app opens, and otherwise only at the poll passes the wake policy
    allows. The first read is due 10 seconds after the account starts. While the phone is idle,
    changes made to drafts in Gmail, and repeats of failed saves and deletions, therefore wait for
    the next of these.
    A draft deleted in Gmail is deleted in `mux` unless it was edited there since.
  - **Identity:** each saved draft is remembered by its Gmail UID and its `Message-ID`. When Gmail
    does not show a just-saved draft at once, the `Message-ID` still finds it: the next import learns
    its UID, and a draft deleted in Gmail before its UID was known is still recognised as deleted,
    so no draft is left orphaned or saved twice.
  - **Conflicts:** the newest edit wins. When both sides changed since the last sync, the Gmail
    version is kept and the `mux` version is saved as a separate standalone draft, so no text is
    lost.
  - **Scope:** drafts carry text only; attachments of Gmail drafts are not imported and `mux`
    does not attach files to drafts. Draft messages in All Mail are never shown as emails. Only email
    drafts sync; chat drafts stay on the device.
  - The person view's composer, while it targets **Email · <address>**, keeps the new email as a
    standalone draft (recipient, subject and text, saved shortly after typing pauses). Returning to
    the address continues that draft; sending removes it, and clearing the text and subject deletes
    it.
  - A **Reply** or **Reply all** started from an email bubble in the person view writes into that
    email thread's draft, the same draft as the thread's channel view, so it syncs like any reply
    draft. Closing the reply bar keeps that draft; sending removes it.
- **Archive** removes the Inbox label. A thread is archived in `mux` when none of its messages
  carries the Inbox label and at least one of them is from someone else; a thread of only the user's
  own messages stays visible.
- **Read state** syncs through IMAP `\Seen` both ways: opening a thread sets `\Seen` on its unseen
  messages, and a message read elsewhere stops counting as unread at the next sync.
- **Unread count:** as in Gmail's Inbox, only Inbox threads count as unread. A thread's unread count is
  the number of its unseen messages while it is in the Inbox, and 0 once it is archived: mail that
  filters skip the Inbox with, or that was archived unread, stays unseen in Gmail but is not unread
  in `mux`. Its messages keep their real `\Seen` state, so moving the thread back to the Inbox
  counts them again.

- **Deletions:** a message expunged from All Mail on the server (deleted, moved to Trash or Spam
  elsewhere) is removed from `mux` at the next check: on an expunge reported during IDLE and at
  every full refresh. A thread left without messages is removed too.
- **Waking:** when the device reports a network change, the screen turning on or the end of Doze,
  each Gmail connection is checked: IDLE is ended, and a connection that does not answer within
  10 seconds is closed and reconnected at once. An account waiting to reconnect retries right away,
  unless its login was rejected.

### Messages that fail to store

Gmail, Outlook and generic IMAP sync every mailbox they read (All Mail or the Inbox, Sent
Items or the Sent mailbox) the same way. A message counts as synced only once it is stored or
quarantined, and one message never stops the messages after it.

- **Retry:** a message that fails to store for a transient reason, such as a database error or a
  body the server did not return, goes on that mailbox's retry list in the account's source
  state, with its UID, attempt count and error class. Later messages keep arriving. Each later
  pass fetches it again once its backoff has passed: 1, 4, 16 and then 60 minutes after the
  failure. A message the server returned without its body is fetched again on its own, the way a
  large message is (see Attachments under [Rendering](#rendering)). A message gone from the
  server leaves the list. A new UIDVALIDITY clears it.
- **POP3:** the Inbox follows the same rules, with the message's UIDL in place of its UID. A message
  the server refuses to hand over counts as one it did not return (`missing`), and it is
  quarantined only once the server has handed over another message since: until then the fault
  may be the server's, and the message is tried again every hour. A message of the initial sync
  that is stored late still arrives without a notification.
- **Unreadable messages:** a message that can never be read is quarantined at once: its MIME
  does not parse, or its header exceeds the 256 KiB preview limit. A message that still fails on
  its fifth attempt is quarantined too. Quarantine stores a placeholder `email` item titled
  **Unreadable message** whose text notes the message's raw size, when the server gave it. It goes into the account's
  **Unreadable messages** conversation for that mailbox, one per mailbox. It keeps the message's
  UID, flags and labels, so read state and the account's usual actions still apply to the
  message on the server. No original is cached and it never notifies.
- **Log:** a pass that leaves messages on a retry list warns once per error class, with the
  account, the number of messages and the class (`store` or `missing`). A quarantined message
  warns with the account, its UID and its raw size only. Neither names subjects, addresses or
  message text.

### Lookback for Tracking

When Tracking is turned on, and again on its **Scan again** (see
[tracking.md](tracking.md#lookback)), each Gmail and Outlook account searches its server once for
likely bookings and orders of the last two years (Tracking's setting): Gmail with `UID SEARCH X-GM-RAW` on All Mail,
Outlook with `UID SEARCH SINCE` and an OR of `SUBJECT` and `BODY` phrases. It uses a separate,
short-lived, read-only connection (`EXAMINE`, `BODY.PEEK`), fetches at most the newest 600 matches
not stored yet, and stores them like a first sync: in their threads, silently, with their
authentication result. It runs as a poll, never in Doze or offline, and resumes after an
interruption because stored messages are skipped by Message-ID.

### Actions

Email threads and single messages offer these actions. Each runs only on the user's tap, takes
effect in `mux` at once and is applied to Gmail over IMAP, queued until the connection is up, also
across a restart of `mux`:

| Action | On Gmail | On a thread |
|---|---|---|
| Delete | moves the message to Trash (the `\Trash` mailbox) | every message |
| Archive | removes the Inbox label | every message |
| Move to Inbox | adds the Inbox label | every message |
| Mark read | sets `\Seen` | every unseen message |
| Mark unread | clears `\Seen` | the latest message from someone else |
| Star, Unstar | sets or clears `\Flagged` | star: the latest message; unstar: every message |
| Label, Remove label | adds or removes a user label (`X-GM-LABELS`) | every message |
| Move to label | adds the label and removes the Inbox label | every message |
| Report spam | moves the message to Spam (the `\Junk` mailbox) | every message |

- The labels offered are the account's own Gmail labels, listed from IMAP at each connect.
- Marking an email or a thread unread keeps the view open and shows the unread divider at the
  marked message. The mark stays through refreshes and leaving the view. A later opening clears
  the mark according to the read-receipt policy, as does an explicit **Mark read**.

### Report an email

The email bubble and full-screen reader offer the same outlined octagon with an exclamation
mark and the accessible name **Report email**. The popup checks the
selected message and its receiving account. The choices start unchecked. **Apply** runs only the
selected actions and reports their outcomes separately.

- **Scope.** Archive, Report spam, Not spam and Hide act on the provider thread of the selected email,
  never on other threads. Gmail's thread is its `X-GM-THRID`. Outlook, IMAP and POP3 threads are
  the reply chain on the same account (`Message-ID`, `In-Reply-To`, `References`); a message with
  none of those headers joins by its normalized subject only together with the same participants
  on the same account. Other threads shown in the same person or group view are untouched. The
  choice names its scope: **Archive this email** for a one-message thread, otherwise **Archive
  this thread (4 emails)**. In a view that shows several threads, such as the person view, the
  popup also shows the thread's subject.
- **Unsubscribe** is offered when the selected email's cached headers pass the authentication
  gate and provide a trusted unsubscribe method. The popup describes an email sent from the
  receiving account or a browser page the user needs to finish. The action uses the selected
  email's method. The thread menu still offers the sender's usual Unsubscribe flow.
- **Mute this thread in mux** silences future alerts in this thread on this device. Mail still
  arrives. The action creates no rule for other messages from the sender.
- **Archive** appears while a message of the thread is in an active Inbox with a verified archive
  route. Gmail removes the Inbox label from every message of the thread, found on the server with
  `UID SEARCH X-GM-THRID`. Outlook moves the thread's Inbox messages to its existing IMAP Archive
  folder, retaining the local messages. **Report spam** moves every message of a Gmail thread to
  Spam. It requires the account's Spam mailbox and server support for IMAP UID MOVE. Outlook Junk
  is outside the popup's supported routes.
- **Generic IMAP** finds its Junk and Archive folders only by their RFC 6154 special-use
  attributes (`\Junk`, `\Archive`) in the server's folder list, never by name. **Report spam**
  moves the thread's Inbox messages to the `\Junk` folder and **Archive** moves them to the
  `\Archive` folder. The move uses IMAP `UID MOVE` where the server offers MOVE. Otherwise `mux`
  copies the messages, marks the originals `\Deleted` and removes them with `UID EXPUNGE` where
  the server offers UIDPLUS, or with `EXPUNGE` only when no other Inbox message is already
  marked `\Deleted`; if one is, the action fails before anything is copied. A server without the
  folder gets the local fallback instead: the thread is hidden in `mux` on this device and the mail
  stays on the server. The choice's description says beforehand which will happen, and the result
  says which happened: "Moved to Junk on the server" or "Hidden in mux: this server has no Junk
  folder" (likewise for Archive).
- **Hide this thread in mux** is the choice for POP3 accounts. POP3 has no server folders and
  `mux` never deletes POP3 mail, so the popup says so: the thread leaves the `mux` Inbox on this
  device and the mail stays on the server. A new message in the thread brings it back.
- **Not spam** appears for an email `mux` moved to Spam or Junk on an IMAP server (Gmail's
  `[Gmail]/Spam` included) while the server still shows it in its `\Junk` mailbox, found by its
  `Message-ID`. It moves the message back to the Inbox with a standard IMAP move, and the next
  sync brings it back into `mux`. This is best effort: Gmail does not document how a move out of
  Spam affects its spam filtering **[unverified]**, and other servers may treat it only as a
  folder move. The popup never waits for this check: it opens with everything else at once,
  shows a small spinner where **Not spam** would be while the server is asked, adds the choice
  when the answer is yes, and leaves it out without an error when the answer is no, the check
  fails or it takes longer than 10 seconds.
- When Gmail's **Report spam** is selected, the available Archive option becomes checked and
  disabled. Its description explains that moving to Spam removes the thread from Inbox. Clearing
  Spam restores the user's previous Archive choice. **Apply** issues one move to Spam for these
  effects and runs any selected independent actions. The core verifies the exact account,
  mailbox and thread before changing it. The thread leaves the Inbox view at once and returns if
  the server does not confirm the change. A confirmed action is kept when another action fails.
- **After Apply.** When every selected action succeeds, the popup closes and a short
  confirmation appears ("Reported as spam", "Archived", "Hidden in mux", "Moved to Inbox",
  "Unsubscribed" or "Muted"). When the thread left the Inbox and the view has nothing else to
  show, the view closes and returns to the previous screen: an email channel view always, and a
  person or group view when that thread was its only conversation on any network. A person or
  group view with other chats or threads stays and shows what remains. When an action fails or
  its outcome is unconfirmed, the popup stays open with each action's result, and failed actions
  can be selected again.
  When a confirmed move removes the last email from a thread, Inbox and Past remove that thread
  even if saving its local report receipt fails. A stale navigation entry to the removed thread
  says the conversation is unavailable and offers **Back**.
- **Already handled.** Reporting an email that `mux` already moved to Spam or Trash, that left
  the Inbox, or whose sender is already unsubscribed shows that state ("Already reported as
  spam", "Already in Trash", "Already archived", "Unsubscribed") instead of an error, and offers
  only the actions that still apply, such as Mute. An email that is no longer in `mux` for
  another reason says "This email is no longer in this mailbox". `mux` offers no **Block sender**
  here: it has no block of its own for email (see [Unsubscribe](#confirmation-and-after)).
- **Errors.** Only a real failure, such as an unreadable stored email or a mismatched account,
  shows "Couldn't check the available actions" with what failed and a **Retry** button.

### Login

An account logs in through the generic login UI (see [login-and-health.md](login-and-health.md))
with an app password, the only method. The credential goes to the secret store (see
[data-model.md](data-model.md#secrets)), never the database, the settings file or the log.

- **App password:** the user enters the Gmail address and a 16-character app password. IMAP logs in
  with `LOGIN` and SMTP with `AUTH PLAIN`. The login is verified against IMAP before the account is
  saved; a rejected password asks again. The step shows how to create an app password: turn on
  2-Step Verification, then create one at `myaccount.google.com/apppasswords`.
- There is no Google sign-in (OAuth): it would need the user's own Google Cloud project and OAuth
  client, which is not worth its setup here.
- **Calendar invites:** `text/calendar` parts are indexed as activity keys (see
  [dedup.md](dedup.md)). A meeting request shows its details and response actions in the email.
  If the matching event hides the invitation from the hub, its details still offer the response.
  See [Replying to meeting invitations](calendar-meetings.md#replying-to-meeting-invitations).

## Outlook (P1, at the user's request)

`mux` supports several Outlook accounts at once, each its own account: personal Microsoft accounts
(outlook.com, hotmail.com, live.com, msn.com) and, where the work tenant allows it, Microsoft 365
work or school accounts. Outlook runs the same email code as Gmail: the same items, rendering,
attachments, read state, notifications, replies and new emails. Only what Outlook's IMAP server lacks
differs, as listed below.

### Why OAuth

Outlook cannot use an app password the way Gmail does:

- Microsoft ended Basic authentication (a username and password sent to the server) for
  outlook.com accounts on 16 September 2024, for every protocol: "Basic Authentication no longer
  available to access any Outlook account". POP and IMAP clients must use Modern Authentication
  (OAuth 2.0) instead ([Microsoft
  support](https://support.microsoft.com/en-US/support/known-issues/modern-authentication-methods-now-needed-to-continue-syncing-outlook-email-in-non-microsoft-email-ap)).
- App passwords count as Basic authentication there. Users report that IMAP logins with an app
  password get `NO LOGIN` from `outlook.office365.com` since about 1 October 2024, and a Microsoft
  support answer of February 2026 says IMAP and POP are blocked at the server for username-and-
  password apps even though Outlook's settings page still offers them. Microsoft's app-password page
  still says app passwords work with IMAP, but no current report of that working was found.
  SMTP with an app password may still work **[unverified]**; it is not used.
- Microsoft 365 work accounts lost Basic authentication for IMAP and POP in October 2022. Basic
  authentication for SMTP AUTH stays until December 2026, when it is turned off by default for
  existing tenants; the final removal date is to be announced in the second half of 2027. OAuth
  SMTP is not affected.

So Outlook signs in with OAuth 2.0 (XOAUTH2 over IMAP and SMTP). That needs a Microsoft Entra app
registration with a client ID, and `mux` never creates one (see [safety.md](safety.md)). The user
registers their own, following [outlook-setup.md](outlook-setup.md). Until a client ID is entered,
the Outlook login stops at its first step and nothing is sent to Microsoft.

- Public client IDs of other mail apps (for example Thunderbird's) would work technically, but using
  another publisher's registration breaks Microsoft's terms and that publisher's, and the consent
  screen would name the other app. `mux` does not use them.
- Microsoft Graph mail would need the same app registration and adds nothing that IMAP lacks for
  this source, so it is not used.

### Login

- **Steps:** the first step asks for the Outlook address and the client ID of the user's own app
  registration (filled in from the last time). The second step opens Microsoft's sign-in page in the
  login webview (see [login-and-health.md](login-and-health.md)), with the address as the login hint.
  The user signs in and consents there, with whatever second factor the account uses.
- **Flow:** the authorization code flow with PKCE (S256) against the `common` endpoint
  (`login.microsoftonline.com/common/oauth2/v2.0/authorize`). The redirect URI is
  `https://login.microsoftonline.com/common/oauth2/nativeclient`. The webview reads the `code` (or
  the `error`) from the redirect's address and hands it to the core, which checks the `state` and
  redeems the code with the PKCE verifier. No client secret exists or is needed.
- **Scopes:** `https://outlook.office.com/IMAP.AccessAsUser.All`,
  `https://outlook.office.com/SMTP.Send`, `offline_access` and `openid`.
- **Verification:** the new token logs in to IMAP before the account is saved; a rejected login
  shows Microsoft's answer and asks again.
- **Tokens:** the refresh token goes to the secret store (see [data-model.md](data-model.md#secrets))
  under the account, never the database, the settings file or the log. The client ID of the user's
  registration is kept under `outlook/oauth_client_id`. Access tokens live only in memory, are renewed
  a few minutes before they expire, and a renewed refresh token replaces the stored one. When
  Microsoft refuses the refresh token (revoked, expired after about 90 days unused, password
  changed), the account turns red with "log in again".
- **Personal or work:** the ID token's tenant tells them apart. The personal-account tenant
  (`9188040d-6c67-4c5b-b112-36a304b66dad`) uses `outlook.office365.com:993` and
  `smtp-mail.outlook.com:587`; any other tenant uses `outlook.office365.com:993` and
  `smtp.office365.com:587`. SMTP on port 587 starts TLS with STARTTLS.
- **Work accounts** work only when the tenant allows it: IMAP and authenticated SMTP must be on for
  the mailbox, and the tenant must let users consent to the app (or an admin consents for it).
  Whether a given tenant allows this is **[unverified]** until tried.

### What differs from Gmail

Outlook's IMAP server has none of Gmail's extensions: no thread IDs, no labels and no All Mail.

- **Push:** IMAP IDLE on the Inbox, one connection per account, with the same reconnect, backoff,
  waking and `BAD_CREDENTIALS` handling as Gmail.
- **First sync:** the newest 200 messages of the Inbox and the newest 50 of Sent Items. Later syncs
  fetch every newer message. Sent Items is read on connect and every 15 minutes, so replies sent
  from other Outlook apps join their threads.
- **Mailboxes** are found by their special-use attributes (`\Sent`, `\Trash`, `\Junk`, `\Archive`,
  `\Drafts`), else by Outlook's English names (Sent Items, Deleted Items, Junk Email, Archive,
  Drafts).
- **Threads** come from `References` and `In-Reply-To`: a message joins the conversation of any
  stored message it refers to, else the thread of the first `References` entry, else a thread of its
  own. A new email sent from `mux` stays in its own conversation, which replies join.
- **Participants** are `outlook` identities, keyed by the lowercased address with its `email` key,
  so they merge with the same person's Gmail and chat identities by email.
- **Sent copies:** Outlook files a message sent over SMTP in Sent Items itself, with the same
  `Message-ID` **[unverified]**; a sent copy whose `Message-ID` is already stored is not stored again.
- **Archive and leaving the Inbox:** a message that leaves the Inbox elsewhere (archived, moved to
  a folder, deleted) stays in `mux` as archived, because the Inbox connection cannot tell where it
  went. **Delete** in `mux` still deletes it.
- **Unread count** and archive state follow the Gmail rules, with "in the Inbox" meaning in
  Outlook's Inbox folder.
- **Drafts** stay on the device: Outlook drafts are not imported, and drafts typed in `mux` are not
  saved to Outlook.
- **Actions:**

| Action | On Outlook | On a thread |
|---|---|---|
| Delete | moves the message to Deleted Items (`\Trash`) | every message in the Inbox |
| Archive | moves the message to Archive (`\Archive`) | every message in the Inbox |
| Mark read | sets `\Seen` | every unseen message |
| Mark unread | clears `\Seen` | the latest message from someone else |
| Star, Unstar | sets or clears `\Flagged` (Outlook's flag) | star: the latest message; unstar: every message |
| Report spam | moves the message to Junk Email (`\Junk`) | every message in the Inbox |

  Move to Inbox and labels are not offered: Outlook has folders, not labels, and `mux` does not
  track messages outside the Inbox. Messages that are not in the Inbox (sent copies, archived
  messages) change only in `mux`.

### Look

- Outlook's colour is Microsoft's Outlook blue, #0078D4 **[unverified as the official value]**.
- Microsoft's marks are not in Simple Icons, so Outlook uses the app's own glyph (an envelope with
  an "O" tile), like LinkedIn and Slack, in both the one-colour and the colour icons: white on the
  Outlook blue in colour. Microsoft's own Outlook logo is not bundled.
- Each Outlook account is one rail entry, like a Gmail account (see
  [views.md](views.md#channel-rail)), titled with its address.

## Unsubscribe

Newsletters and other list mail name in their headers how to stop receiving them. `mux` offers
**Unsubscribe** for such mail, on Gmail and Outlook alike. It acts only on the user's tap and after
a confirmation, never by itself and never in the background.

### Detection

- **Headers:** `List-Unsubscribe` (RFC 2369) is a comma-separated list of URIs, each in angle
  brackets. The first `https:` URI and the first `mailto:` URI are kept, in either order. Anything
  else is ignored: `http:` and other schemes, text outside brackets, an unclosed bracket, a
  `mailto:` without an address. `List-Unsubscribe-Post: List-Unsubscribe=One-Click` (RFC 8058)
  marks the `https:` URI as one-click.
- **Which message decides:** the sender is the `From` address of the thread's latest email from
  someone else. The latest stored email from that address, in any thread and on any account,
  decides whether Unsubscribe is offered and how. Its headers are read from its cached raw message;
  without one, nothing is offered.
- **Authentication gate:** Unsubscribe is offered only when that email passed DMARC for its own
  `From` domain, by the same rule as Tracking (see
  [tracking.md](tracking.md#the-authentication-gate)): the topmost `Authentication-Results` header,
  written by the account provider's receiving server, says `dmarc=pass` with an aligned
  `header.from` (`AuthResult.Authenticated` in `sources/gmail/authresults.go`). A fail, `none`, an
  unaligned pass or no header offers nothing, so a spoofed email can never make `mux` send a request
  or an email.
- **Privacy:** unsubscribe URIs carry tokens that identify the user. They are read from the cached
  message only when needed, are not stored anywhere else, and are never logged; errors name at most
  the host. Only the URI of the browser way goes to the app, to open it.

### The ways, in order

The first way the email offers is used:

1. **One-click** (an `https:` URI with the one-click header): the core sends an HTTPS `POST` to the
   URI with the body `List-Unsubscribe=One-Click` (`application/x-www-form-urlencoded`). The request
   carries no cookies and no credentials, a neutral `User-Agent` (`Mozilla/5.0 (compatible)`), and
   times out after 15 seconds. It follows at most 3 redirects, each only to `https:` and only one
   that keeps the `POST` (307 or 308); a redirect to `http:`, or one that would turn the request into
   a `GET`, fails it. Any `2xx` answer is success; anything else fails with its status.
2. **Email** (a `mailto:` URI): an email from the account that received the message, to the
   `mailto:` address, with the URI's `subject` and `body` (each "unsubscribe" when absent), sent
   through the normal sending path (see [Sending](#gmail-p1)) like any new email. The confirmation
   says it sends an email from that account.
3. **Web page** (an `https:` URI without the one-click header): the page opens in the in-app browser
   (see [links.md](links.md)), where the user finishes. The core never fetches it, because a `GET` to
   such a link can confirm the address to the sender or need the user's input.

### Confirmation and after

- **Confirmation:** "Unsubscribe from <sender>?" with "mux will ask <domain> to stop sending you
  these emails." For an email it adds "This sends an email from <account>."; for a web page,
  "<domain>'s unsubscribe page opens in the browser." Two check boxes, both off: **Also archive
  their emails** and **Mute their future emails**. Nothing happens before **Unsubscribe** is tapped.
  A failed one-click request or email shows its error and records nothing.
- **Unsubscribed:** the sender is marked "Unsubscribed on <date>" (for a web page, "Unsubscribe page
  opened on <date>"), shown as a line at the top of every email thread whose latest email from
  someone else is theirs. The mark is user-curated state that survives restarts (see
  [data-model.md](data-model.md#unsubscribed-senders)).
- **Archive:** with the box checked, every email thread on the receiving account whose emails from
  others all come from that sender is archived, as Archive would (see [Actions](#actions)).
- **Mute:** a muted sender's new emails still arrive and count as unread, but never notify. The
  thread's "⋯" offers **Mute sender** or **Unmute sender** once the sender is unsubscribed.
- **Still receiving:** senders may take days to stop. When an email from the sender arrives more than
  7 days after the unsubscribe, the thread's line becomes "Still receiving after unsubscribing on
  <date>", with **Mute** (while not muted) and **Report spam** (the thread's Report spam, see
  [Actions](#actions)). `mux` has no block or filter of its own for email.
- Unsubscribe stays in the thread's "⋯" after unsubscribing, labelled **Unsubscribe again…**, while
  the latest email still offers it.

### Several senders at once

The hub's multi-select offers **Unsubscribe…** (see [views.md](views.md#multi-select)) for selected
email threads. It finds each distinct sender whose latest email offers Unsubscribe and passes the
authentication gate, and shows one confirmation: the senders by name, how many are one-click, how
many send an email from which account, and how many need their web page, which are skipped there and
can be opened from their own thread. The same two check boxes apply to every sender. Each sender is
handled in the order above; the snackbar says how many were unsubscribed and how many failed.

## Rendering

- **Summary:** every email has a one-line plain-text summary, "Subject — first lines", which
  notifications, hub previews and search use. It comes from the plain-text part, or from the HTML
  when that is all the email has (or when its text part is really HTML): tags, style and script
  blocks, comments, hidden preheader text and zero-width padding are dropped (a zero font size
  hides text only when nothing inside sets a size again: on a row of inline-block columns it only
  closes the gaps, and the columns' text stays), entities decoded,
  whitespace collapsed, quoted history and signatures removed, and the result truncated. Only real
  HTML tags count as markup: plain text keeps its angle brackets, and `<https://…>` links and
  `<name@host>` addresses lose only their brackets. Stored summaries that still hold markup or
  bracketed links are cleaned once when the core starts.
- The bubble and full-screen reader use the same subject and participant layout. Received mail
  shows its sender outside the bubble in the standard clickable sender row. The header groups
  recipients by uniquely matched visible contact, with their name and local avatar. Opening a
  participant shows the addresses used on the message and provides copy and contact profile actions.
  Bcc is available only for the user's own outgoing mail when the cached header retains it.
  **Report email** is available beside the subject. Which participants a bubble lists follows
  [Thread participants](#thread-participants). The thread profile lists every participant of the
  thread with their address and roles. See [views.md](views.md#bubbles).
- **Plain-text emails** show as a text bubble with quoted text and signatures stripped, using an
  email_reply_parser port (`Teamwork/mailstrip`). URLs in the text are links.
- **HTML emails** render in the same bubble as the subject on Android and macOS, through the
  platform's web engine. The view is mounted when its bubble comes on screen. The list reuses views
  as it scrolls.
- **Stable preview height:** an inline HTML body reserves 60% of the screen height, capped at
  480 dp, from the moment the bubble appears. Loading, fitting to width, and image arrival leave
  that height fixed. A progress indicator shows while the body is prepared. A cached-text
  fallback uses the same space. Body content that exceeds the
  preview fades out with **Show more**, which opens the full-screen viewer.
- **Measuring:** the web view measures the fitted content to tell whether it exceeds the fixed preview.
  Viewport-relative and percentage heights and minimum heights, such as `100vh` wrappers and
  `height="100%"` tables, become automatic so the preview frame does not stretch the email.
- **Quoted history** stays collapsed behind **Show quoted text**. For HTML previews this action is
  in the message menu. The core splits the HTML at the
  quote markers mail clients use: Gmail's `div.gmail_quote`, `blockquote type="cite"` (Apple Mail,
  Thunderbird), `div.moz-cite-prefix`, Yahoo's `div.yahoo_quoted` and Outlook's `div#divRplyFwdMsg`
  with everything after it.
- **The core** prepares the HTML from the cached raw MIME: it inlines `cid:` images as `data:` URIs
  and splits off the quoted history.
- **The app sanitizes** that HTML with the OWASP Java HTML Sanitizer before rendering. Unlike a
  safelist that allows or drops whole `style` attributes, it parses inline CSS property by property,
  so layout tables and inline styles survive while `url()`, `expression()` and positioning that could
  overlay the app are dropped. The policy:
  - keeps text formatting, lists, tables with their layout attributes, links, images and inline
    styles from a safe CSS property set;
  - drops scripts, styles sheets, forms and inputs, iframes, objects, embeds, `meta` and `base`, all
    event-handler attributes, and every URL whose scheme is not `http`, `https`, `mailto`, `tel` or
    (for images) `data:image`;
  - removes tracking pixels: images sized 1×1 or smaller and images from known tracker hosts. They
    stay removed even after remote images are loaded.
- The visible email body can paint as soon as its page is ready to draw. Fit and size callbacks
  apply only to the current page. A recycled web view stays blank until that email is ready.
- **Sandbox:** the web view has JavaScript, file access, content access and storage off. The page
  carries the core's Content-Security-Policy, which forbids scripts, frames and forms and, unless
  remote images were allowed, every remote load; the web view also blocks network loads until then.
  On macOS the email viewer uses an ephemeral web data store, separate from account sign-in.
  The live view supports native selection and accessibility. A preview temporarily uses a rendered
  snapshot when the timeline clips it or a Compose control covers it.
- **Remote images** are blocked by default. One prompt covers the whole view, never one per email:
  when any email in a thread or a person view has blocked remote images, a small banner at the top
  of the timeline offers:
  - **Load once:** remote images load for the blocked emails already displayed in this view at
    the time of the tap, until the app restarts. This works even without a mapped sender. Emails
    that appear later stay blocked until approved. The core also records the exact selected
    emails so a shop email's product pictures may be fetched for its order's chat (see
    [shopping.md](shopping.md#chat-pictures)).
  - **Always load in this thread:** an email thread can remember this choice for its exact account
    and active profile. Images load for current and future emails in that thread when it is opened
    in that profile, including emails from different or unmapped senders. **Stop always loading**
    in the thread removes this choice. Individual load-once and verified-contact approvals still
    apply. Until the app can read the thread choice, regular blocking rules apply.
  - **Always for this contact:** this is offered only when every blocked email in the banner
    maps to the same exact sender identity, verified against its From address and mail network.
    Approval applies to that sender identity across accounts on that network. A linked identity,
    recipient, display label, or unmapped automated sender cannot receive that approval.
  - Tracking pixels stay removed either way.
- A person approved for remote images shows "Remote images: always load" with **Revoke** in their
  contact profile's **⋮ → Remote images** dialog.
- **Links** never open inside the web view. Tapping one opens it at once, in the in-app browser or
  the browser app (the system browser on macOS). A suspicious link shows the warning sheet first.
  Long-pressing or right-clicking a link shows its full address in the link sheet (see [links.md](links.md)). The core compares each
  link's text in the email's HTML with its address, and a link in an email that failed DMARC always
  warns (see [links.md](links.md#suspicious-links)). Plain-text emails' links behave the same.
- **Width:** an HTML email's bubble uses the timeline's full width. The HTML body runs edge to edge
  within the bubble.
- **Fit to width:** an inline email never scrolls sideways. It lays out at the bubble's width, with
  images limited to that width and long words and URLs wrapping. When its content is still wider (a
  fixed 600 px newsletter table), the core of the page is scaled down with CSS `zoom` so it fits
  exactly; the measured height is that of the scaled page, and the scale is remembered with the
  height so the email opens at once at its fitted size next time.
- **Gestures:** the inline web view takes no gestures of its own, so one-finger drags always scroll
  the timeline. A tap reaches the email (links, see below). A two-finger pinch opens the full-screen
  viewer, which zooms and pans natively with sharp text. **Open email** in the message actions also
  opens the viewer. Long-press the body to open message actions, or a link to open link actions. Zooming in place
  inside the timeline was rejected: a zoomed web view has to own drags to pan, which takes scrolling
  away from the list, and scaling its picture blurs the text.
- **Attachments** show under the email's body, one card each: a file-type icon, the file name and
  its size. Images shown inside the HTML through `cid:` are not listed, unless the email also marks
  them as attachments.
  - Gmail, Outlook and generic IMAP keep the original of a message up to 256 KiB on the wire.
    For larger messages, the core fetches the MIME structure, headers and bounded sections of
    the body. It keeps plain text, HTML, small calendar parts and small images referenced by the
    HTML. It records each deferred attachment's original part number and wire size separately.
    A missing MIME structure can leave a header-only preview.
  - **Previews:** an image attachment shows a thumbnail and a PDF its first page, but only when the
    email's raw MIME is already cached on the device; otherwise the card shows the icon. Nothing is
    downloaded for a preview.
  - **Tap** opens the attachment in the system viewer. The core takes it from the cached raw MIME,
    or else fetches just that MIME part over IMAP (`BODY.PEEK[<part>]`) on a separate connection.
    A deferred part uses the saved mailbox, UID and UIDVALIDITY of its own account, including
    Sent Items. If that exact location is no longer valid, the download reports an error.
    The card shows progress and writes the decoded file to app storage, up to 50 MB.
  - **Long-press or "⋯"** offers Save to Downloads, Share and Open with.
  - Saved attachment files are a cache, removed with the app's other caches.
- **Dark mode:** the HTML body has a light background in both themes. Inverting colours breaks many
  designed emails and their images, so `mux` does not transform them.

On Mac, **Open email** opens the reader inside the conversation pane. Plain text
can be selected and copied. Back returns to the same timeline and scroll position.
The reader closes when its source row disappears or the active profile changes.
For an eligible live email, Mux AI can use the current message through the existing
permission and privacy checks. Opening the reader does not send anything. If the
in-app assistant overlaps native HTML, the affected view uses its scrollable
snapshot until the overlap ends. Native HTML text selection resumes when the
live view returns.

## Thread participants

An email thread's participants are shown once and then only where they change, so a long thread
does not repeat the same recipient list on every bubble.

- **Participants of a message:** every address in `From`, `To` and `Cc`, plus `Bcc` when it is
  known. Bcc is known only on the user's own sent mail whose cached header retains it. Addresses
  compare by their normalised form. An address listed in several fields takes the first of From,
  To, Cc and Bcc.
- **Roles for comparison:** From and To count as one role, so a reply that swaps sender and
  recipient is not a change. Cc and Bcc are their own roles. The sender of a message keeps the
  role they had on the previous message, so a Cc participant who replies is not a change. A chip shows the role the
  participant has on that message (From, To, Cc or Bcc).
- **Unknown is not removed:** a message whose Bcc is unknown keeps the Bcc participants of the
  message before it, unless they appear in From, To or Cc. The user's own address keeps its
  previous role on a message that does not list it, such as a blind copy or a mailing list.
- **Baseline:** the thread's first visible message by time defines the baseline participants.
  The first bubble lists them in full, and the thread profile marks them as the thread's original
  participants.
- **Change points:** a later bubble shows participant chips only when its participants differ
  from the previous visible message's. The chips state the difference from the **baseline**, not
  from the previous message:
  - **added:** "+ Carol (Cc)" for a participant not in the baseline;
  - **removed:** the baseline participant's name struck through, marked "removed";
  - **moved:** "Bob: To → Cc" for a baseline participant whose role changed.

  A change point whose participants equal the baseline again shows one "Original participants"
  chip. Later messages that keep the same participants show no chips, so each change is marked
  once, on the first bubble where it happens.
- **The user's own addresses** (the account address, addresses marked as the user's own and the
  self person's addresses) count as one participant, "You". The baseline list and a per-message
  list show "You" only under Cc or Bcc. A change chip for the user appears only when the user's
  role differs from the baseline, for example "You: To → Cc".
- **Without a thread:** views that show emails from several threads, such as the person view and
  Blast results, show each message's full participant list grouped by role ("To", "Cc", "Bcc"),
  with the same rule for the user's own addresses. The full-screen reader always shows the
  message's full list.
- Each name opens the participant's addresses and roles, with Copy and the contact profile when
  the address uniquely matches a visible contact.
- The core computes the baseline and the change points for the whole thread in the active
  profile, so a timeline that has loaded only recent messages still compares against the real
  first message.

## Message segmentation

Signature extraction (see [Signatures](#signatures)) reads only what the sender wrote in that
message, so the core first splits each email into its parts. One shared reader does it for every
email provider, current and future (`mailtext.Segment`), on the HTML body when there is one and on
the plain text otherwise.

- **Parts.** Every line is one of: the author's **new text**, their **signature** container, their
  **mobile signature** container, a **quoted reply** (with its depth: a quote inside a quote is
  depth 2) or a **forwarded message**. Quoted and forwarded lines are grouped into blocks, each with
  the line that introduces it ("On 2 Mar, Bob wrote:") when there is one.
- **By client, in HTML:**
  - Gmail: `div.gmail_quote` (and `gmail_quote_container`) is a quote, or a forward when it starts
    with "Forwarded message"; `div.gmail_signature` is the signature.
  - Outlook on the web, new Outlook and Outlook mobile: `div#divRplyFwdMsg` and `div#appendonsend`
    start the history, which runs to the end of the message; `div#Signature` is the signature and
    `div#ms-outlook-mobile-signature` the mobile signature.
  - Outlook desktop: the top-bordered `div` that holds the From:, Sent:, To:, Subject: block starts
    the history.
  - Apple Mail: `blockquote type="cite"`; `div#AppleMailSignature` is the signature (often only
    "Sent from my iPhone").
  - Thunderbird: `div.moz-cite-prefix` and everything after it, `div.moz-forward-container`, and
    `div.moz-signature`.
  - Yahoo: `div.yahoo_quoted`; `ymail_android_signature` is the mobile signature.
  - Any other `blockquote` is a quote.
- **In any text** (plain text, and HTML lines no marker claimed):
  - `>` quoting, line by line, with its depth. Text between quoted lines is new (inline replies), as
    is a "Bob wrote:" line's text after its quote.
  - The "On … wrote:" line, also wrapped over up to three lines, in English, German ("Am … schrieb
    …:"), Slovak ("… napísal(a):", "Dňa … napísal(a):"), Czech ("… napsal(a):", "Dne …"), French,
    Spanish, Italian, Dutch, Portuguese, Polish and the Scandinavian languages. Gmail's Slovak and
    Czech form starts with the date ("po 2. 3. 2026 o 9:00 Bob <bob@…> napísal(a):"). Everything
    after it is history, unless `>` lines follow it.
  - Outlook's header block: a From: line followed within a few lines by Sent: or Date: and To: or
    Subject:, in the same languages (Von:/Gesendet:/An:/Betreff:, Od:/Odoslané:/Komu:/Predmet:,
    Od:/Odesláno:/Komu:/Předmět: …), with the underscore line above it. Everything from it on is
    history.
  - `-----Original Message-----` and its translations, and the forward separators ("----------
    Forwarded message ---------", "Begin forwarded message:", "Weitergeleitete Nachricht",
    "Preposlaná správa", "Přeposlaná zpráva", "Anfang der weitergeleiteten Nachricht:").
- **First email or reply.** A message is a **forward** when it carries a forwarded block or its
  subject starts with a forward prefix (Fwd:, FW:, WG:, TR: …), a **reply** when it quotes a message,
  has `In-Reply-To` or `References`, or its subject starts with a reply prefix (Re:, AW:, Odp: …),
  and otherwise a **first email**.
- Segmentation is used only to read signatures; rendering keeps its own quote split (see
  [Rendering](#rendering)).

## Signatures

Within an email's new text (see [Message segmentation](#message-segmentation)), `mux` finds the
sender's signature and how sure it is of it (`mailtext.Detect`). Signatures inside quoted or
forwarded blocks belong to other people and are never read as the sender's.

- **What is taken off first.** From the end of the new text: mobile clients' stock lines ("Sent from
  my iPhone", "Get Outlook for Android", "Sent from Yahoo Mail", "Odoslané z iPhonu", "Odesláno z
  iPhonu", "Von meinem iPhone gesendet" and the like, and the mobile signature containers), and legal
  disclaimers: a last paragraph of at least 100 characters with the words disclaimers use
  (confidential, intended recipient, privileged, received this in error, consider the environment,
  vertraulich, dôverné, důvěrné …). Neither is ever part of a signature.
- **Where it starts,** looked for in the last 20 lines, from the bottom up:
  1. a mail client's signature container (Gmail's `gmail_signature`, Outlook's `#Signature`,
     Thunderbird's `moz-signature`, Apple Mail's `AppleMailSignature`);
  2. the `-- ` delimiter line (RFC 3676), or `__`;
  3. a closing line, alone or with a first name ("Best regards,", "Thanks,", "Cheers", "Mit
     freundlichen Grüßen", "Viele Grüße", "S pozdravom", "S pozdravem", "Ďakujem", "Děkuji",
     "Cordialement", "Saludos", "Met vriendelijke groet", "Pozdrawiam" and others); the signature is
     what follows it, and "Thanks!" as the last line has none;
  4. a trailing block of two to eight short lines after a blank line, holding a phone number, an
     address, a link or the sender's name;
  5. **repetition**, the strongest signal: the run of last lines that also ended the sender's
     earlier emails (one changed line may sit between them). It finds a signature with no delimiter
     at all, and it extends one the structure found.

  Body text is never part of it: the block starts after its last line longer than 90 characters
  and after its last closing line. A block of more than 12 lines (16 under a container or a
  delimiter) is not a signature, and neither is a block with a mailing footer's words
  (unsubscribe, privacy policy, "you are receiving this email", "do not reply", a tracking or order
  number, ©).
- **Confidence.** Structure gives a base: 0.55 for a container or a delimiter, 0.35 for a closing
  line, 0.2 for a short-line block or repetition alone, plus 0.1 when it holds contact details and
  0.1 when a line names the sender (the words of their display name or address); more than 12
  lines costs 0.15 and a lone name without details 0.1. Each earlier email that ended with the same
  lines (the median over its lines) then halves the remaining doubt: confidence = 1 − (1 − base) ×
  0.5^repeats, at most 0.99.
- **Fingerprint.** Lines are compared folded (case, accents, punctuation and spacing ignored) and
  kept only as short hashes. A signature's fingerprint is the hash of its sorted line hashes, so
  the same signature in any email has the same fingerprint.
- **Whose.** Signature details are kept only for people: not for bulk mail (see
  [sender-logos.md](sender-logos.md#automated-senders)), not for role and machine addresses
  (`noreply@`, `notifications@`, `info@`, `support@`, `sales@` and the like, and GitHub's system
  addresses), and only when the user has written to the sender or the signature names the sender.
  The user's own emails are not read.

## Signature fields

From each signature `mux` reads the sender's contact details (`mailtext.Extract`). Every field
carries a confidence for that one signature; the same field in the signatures of several of the
sender's emails raises it (see [people.md](people.md#email-signatures)).

| Field | How it is read | Confidence |
|---|---|---|
| **Name** | The line near the top that names the sender (the words of their display name or address), the fullest one; when the sender's display name further down is their organisation's, the first line's person name | 0.85; 0.55–0.6 for a first-line name |
| **Title** | A line, or the part of the name line after `|`, with a role word (CEO, Founder, Manager, Engineer, Counsel, konateľ, ředitel, Geschäftsführer …); "VP, Product" stays one title | 0.7–0.75 |
| **Company** | A line with a legal form (Inc., LLC, Ltd, GmbH, s.r.o., a.s. …) or an organisation word, "<title> at <company>", "<title> \| <company>", or the sender's organisation display name | 0.6–0.75 |
| **Phone** | Every number of 7 to 15 digits, with its label before or after it: mobile (M, Mobile, Cell, Handy, mobil), work (T, Tel, Phone, Office, W), direct (D, Direct) or fax (F, Fax); an unlabelled number is mobile when libphonenumber says so. Lines with company or bank IDs (IČO, DIČ, VAT, IBAN, registration numbers) and dates give no number. A number with its country code is kept when valid; one without is read with the shared phone normalisation (see [people.md](people.md#keys)) and kept only when it is a valid number in a hinted region: the signature's own country, the sender's country-code domain, then the user's default region (North American numbers are tried in both the US and Canada) | 0.8 labelled, 0.6 unlabelled, 0.1 less without a country code |
| **Other email** | Any address in the signature except the sender's own and role or machine addresses | 0.8 |
| **Website** | A link that is not a profile, a mail or calendar service, a shortener or an image | 0.7; 0.55 for a bare domain |
| **LinkedIn, X, GitHub** | `linkedin.com/in/<name>`, `x.com/<handle>` or `twitter.com/<handle>`, `github.com/<login>` | 0.8–0.85 |
| **Location** | A line with a postal code and a city the on-device gazetteer knows, joined with a street line (and a suite line) above and a country line below, or a "City, Country" or "City, ST" line; "Address:" labels are dropped | 0.7 for a street address, 0.6 for a postal code and city, 0.55 for a city |

- **Repetition.** A field seen in the signatures of n of the sender's emails has confidence
  1 − (1 − c) × 0.5^(n − 1), where c is its confidence in one signature.
- Signature fields are kept per sender, never the emails' text (see
  [data-model.md](data-model.md#email-signatures)).

## Reading signatures

- **The setting.** Settings → People & contacts → **Email signatures**, "Read contact details from
  email signatures, on this device", is one global switch for every email provider, current and
  future (Gmail, Outlook, generic email). It is on by default. Turning it off deletes everything read
  from signatures and the identities it made (see [people.md](people.md#email-signatures)); the
  user's Link and Not right decisions stay. Turning it on reads everything again.
- **New mail** is read soon after it arrives (about 30 seconds after a new email from someone else),
  and every 30 minutes as a poll (see [battery.md](battery.md#polls)), up to 200 emails a pass.
- **Older mail** is read in the background from the newest down, 200 emails a pass, only while the
  phone is charging or not in use (screen off, battery saver off, not in Doze); on the Mac at any
  time. It resumes where it stopped.
- **What it reads.** The cached raw message when there is one, else the stored text and its quoted
  part (an older email whose raw message is not on the device). Bulk mail and the user's own email
  are skipped.
- **What it keeps,** per sender address only (see [data-model.md](data-model.md#email-signatures)):
  the hashes of the last lines of their emails, how many emails ended with each, their signatures'
  fingerprints and confidences, and the fields read; never an email's text. Each email is read once.
- When the reader changes in a way that reads differently, it reads everything again.
- The log says only how many emails were read, never an address or a field.

## Notifications

On Android an email thread's notification is a conversation with its senders, laid out like Gmail's
(see [apps.md](apps.md#android-notifications)). It applies to every email source (Gmail, Outlook,
generic email). The rest is as for a chat: one notification per thread, the network's small icon,
the profile header, Reply and Mark read, the lock-screen version that names only the network and
the count, and the grouping under the profile's summary.

- **Sender:** the From display name, or the address when it has none, or else the item's sender
  name.
- **Subject:** the email's subject, or "(no subject)".
- **Body:** the email's stripped plain text (quoted history and signatures removed, see
  [Rendering](#rendering)), whitespace runs within a line collapsed and blank-line runs kept to one,
  cut at a word boundary to at most 600 characters with an ellipsis. An email without stored text
  uses its summary.
- **Picture:** each email shows its sender's contact or network photo, sender logo, or letter avatar,
  with the network badge (see [sender-logos.md](sender-logos.md#picture-priority) and
  [apps.md](apps.md#android-notifications)). When the in-app thread shows multiple participant
  pictures, the private notification's conversation picture and shortcut show their collage.
  Other email notifications use the newest sender's picture.
- **One new email:** the title is the sender and the message shows the subject at regular weight, then the
  body. A thread with a participant collage is a group conversation even with one unread sender.
- **Several new emails in the thread:** each email is a message from its sender, the subject at regular weight;
  the newest also shows its body. With more than one sender, the conversation's title lists the
  distinct senders, newest first, joined with commas. Up to the last 7 emails show.
- A reply sent from the notification, or why it failed, shows as the user's own message.

## Auto-replies and out of office

Every email source (Gmail, Outlook, generic IMAP and POP3) recognises automatic replies on the
device from the message's own headers, subject and text. Nothing is fetched or sent for it.

- **Auto-reply:** a received email is an auto-reply when any of these holds:
  - `Auto-Submitted: auto-replied` (RFC 3834);
  - `Auto-Submitted` with another value other than `no` (such as `auto-generated`) on a message
    that answers another one (it has `In-Reply-To` or `References`) or carries one of the subject
    prefixes below. A stand-alone automatic message, such as a one-time code, receipt or
    notification, is not an auto-reply;
  - an `X-Autoreply` or `X-Autorespond` header whose value is not `no` or `false`;
  - `Precedence: auto_reply`;
  - a subject that starts with "Automatic reply:", "Auto-Reply:", "Autoreply:", "Out of Office",
    "Abwesend", "Réponse automatique", "Automatická odpoveď" (Slovak) or "Automatická odpověď"
    (Czech), on a message that answers another one.

  `X-Auto-Response-Suppress` is not a signal: it asks others not to answer automatically. A person
  writing a subject like "Out of office plans" in a new email, without automatic headers, is not an
  auto-reply.
- An auto-reply keeps its place in its thread and shows a small **Auto-reply** label. It never raises
  a notification. `mux` never answers any email automatically.
- **Out of office:** an auto-reply is an out-of-office reply when its subject or opening text says
  so ("out of office", "out of the office", "OOO", "on vacation", "on holiday", "on leave", "away
  from the office, desk or email", "Abwesenheit", "absent", "mimo kancelárie", "dovolenk…") or
  its subject starts with "Automatic reply:", "Out of Office", "Abwesend", "Réponse automatique", "Automatická odpoveď" or
  "Automatická odpověď". The sender's email identity on that account then gets a status in the
  person's About line (see [core-api.md](core-api.md)):
  - "Out of office until Dec 12" for phrasings such as "until December 12", "through 12/12" or "till
    Dec 12th"; "Out of office, back Dec 15" for "back on 12/15/2026", "returning Monday, Jan 5" or
    "return on 15 December". The year is shown only when it differs from the email's year.
  - The status expires at the end of the parsed day in the email's own time zone. A date without a
    year is its next occurrence on or after the email's date. Numeric dates are read month first
    (US style) unless the first number is greater than 12; ISO dates (2026-12-15) also count. A
    weekday alone ("back Monday") is its next occurrence after the email's day ("until Friday"
    includes the email's own day). The reply's own text is read before its subject, without its
    quoted history.
  - With no date found, the status reads "Out of office" and expires 7 days after the email's date.
  - A reply that names a year-dated day before the email's date, or more than a year after it, sets
    no status: it is a stale or implausible notice. A status already expired when the email is
    stored is not recorded.
  - A later out-of-office reply from the same sender replaces it. A later normal email from the
    sender does not clear it, because people still send mail while away: it lapses at its expiry.
  - The user's own out-of-office replies never set a status.
  - Dates are read only from English phrasings, with English month and weekday names. Other
    languages still mark the auto-reply and set the 7-day "Out of office" status.

## Generic IMAP and POP3

Mux archives carry account descriptors without mail passwords or OAuth tokens. Use the
ordinary account sign-in flow on the other device.

- In **Accounts → IMAP** or **Accounts → POP3**, add the email address, incoming server host,
  password or app password, and an optional username if it differs from the email address.
  The port can be changed and defaults to 993 for IMAP or 995 for POP3. Sign-in verifies the
  server and its TLS certificate before saving the credential in the encrypted store.
- Outgoing mail is optional. During setup or in the individual account’s **Outgoing mail**
  settings, enter the SMTP hostname, port, TLS mode (implicit TLS or STARTTLS), username,
  and password or app password supplied by the provider. Setup verifies the SMTP certificate
  and authenticates without sending mail. SMTP credentials are stored encrypted and the app
  never falls back to incoming credentials or a different security mode.
- With SMTP configured, the account is available in Compose within its profile and can reply
  to email. The recipient address can come from any source. Without SMTP, the account receives
  mail only. Removing outgoing settings leaves incoming sync active. These accounts never delete mail on
  the server, and only an IMAP account moves it, from Report (see
  [Report an email](#report-an-email)). They are excluded from broadcasts. Removing the account removes
  its local copy and both sign-ins.
- IMAP follows Inbox by UID and UIDVALIDITY and reads the discovered Sent mailbox, if present.
  It uses IDLE where available and reconnects when needed. A server without IDLE is checked every
  minute while the app is open, the screen is on, or the wake policy keeps 60 s (Instant,
  charging); otherwise at the wake policy's connection interval, or every 5 minutes when no chat
  connection needs a check, and never less often than every 5 minutes, so new mail is at most
  5 minutes late. A device wake checks it at once. Marking read or starred
  synchronizes those IMAP flags where the mailbox permits. A message already kept locally
  stays available when it disappears from Inbox. A message that cannot be stored is retried or
  quarantined as described in [Messages that fail to store](#messages-that-fail-to-store), so
  it never blocks the Inbox.
- POP3 polls every five minutes and on wake. It requires UIDL to distinguish messages across
  sessions, keeps read and star state on this device, and leaves every message on the server.
  An initial sync brings in the newest 200 Inbox messages without arrival notifications.
- Both share the local email timeline, search, authentication metadata, attachment protection,
  one-time code detection and on-device signature reading. Threads prefer References and
  In-Reply-To and can fall back to the normalized subject and participants. IMAP can fetch
  a deferred attachment on demand from its saved mailbox. POP3 opens attachments from its locally
  retained original. POP3 TOP returns only the headers and a body prefix, so it cannot enumerate
  MIME attachments. mux keeps the existing POP3 retrieval and partial-preview limits.
