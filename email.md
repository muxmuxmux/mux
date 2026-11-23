# Email

Email is a native source, not a bridge. It keeps email shapes in the store and is never converted
into Matrix events.

## Gmail (P1)

`most` supports several Gmail accounts at once, each its own account.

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
  back through IMAP is the same item.
- **Participants:** every address in `From`, `To` and `Cc` is a `gmail` identity whose native ID is
  the lowercased address and whose `email` key is that address. The account's own address is the
  account's login, so it belongs to the self person.
- **Sending:** a message typed in an email thread is a reply-all over SMTP, with the threading
  headers (`In-Reply-To`, `References`) that keep it in its thread and a `Re:` subject. It is sent
  only when the user taps Send.
- **Replying to one message:** an email's **Reply** and **Reply all** answer that message, not the
  thread's latest: Reply goes to its `Reply-To` or sender, Reply all also to everyone else on it
  except the user. The reply carries that message's `In-Reply-To` and `References` and is sent from
  the account that received it.
- **New email:** a new message with recipients, a subject and a body starts a new thread. It is
  stored at once in a new `email_thread` conversation of the sending account. When Gmail files the
  sent message in All Mail, the item moves by `Message-ID` into the conversation of its Gmail thread
  and the provisional conversation is removed.
- **Sending account:** for a new email to a contact, the default account is the Gmail account the
  user last sent to that address from; otherwise the primary account, the Gmail account added
  first. The user can pick another.
- **Drafts** sync with Gmail's Drafts mailbox (the `\Drafts` special-use mailbox), text only:
  - **Kinds:** a draft that replies in a Gmail thread is that thread's composer draft in `most` (the
    channel view's draft of the email thread). A draft of a new email is a standalone draft with its
    account, To, Cc, Subject and body, which the Drafts view lists.
  - **Export:** a draft typed in `most` is saved to Gmail 10 seconds after typing stops, never on
    every keystroke: the new version is appended to Drafts with `\Draft`, and the previous version
    moves to Trash. A reply draft carries the thread's `In-Reply-To` and `References` and goes to
    the reply-all recipients. Clearing the draft in `most` deletes it in Gmail; sending removes it.
  - **Import:** Gmail's drafts are read on connect and every 5 minutes, on a connection of their own.
    A draft deleted in Gmail is deleted in `most` unless it was edited there since.
  - **Identity:** each saved draft is remembered by its Gmail UID and its `Message-ID`. When Gmail
    does not show a just-saved draft at once, the `Message-ID` still finds it: the next import learns
    its UID, and a draft deleted in Gmail before its UID was known is still recognised as deleted,
    so no draft is left orphaned or saved twice.
  - **Conflicts:** the newest edit wins. When both sides changed since the last sync, the Gmail
    version is kept and the `most` version is saved as a separate standalone draft, so no text is
    lost.
  - **Scope:** drafts carry text only; attachments of Gmail drafts are not imported and `most`
    does not attach files to drafts. Draft messages in All Mail are never shown as emails. Only email
    drafts sync; chat drafts stay on the device.
  - The person view's composer, while it targets **Email · <address>**, keeps the new email as a
    standalone draft (recipient, subject and text, saved shortly after typing pauses). Returning to
    the address continues that draft; sending removes it, and clearing the text and subject deletes
    it.
  - A **Reply** or **Reply all** started from an email bubble in the person view writes into that
    email thread's draft, the same draft as the thread's channel view, so it syncs like any reply
    draft. Closing the reply bar keeps that draft; sending removes it.
- **Archive** removes the Inbox label. A thread is archived in `most` when none of its messages
  carries the Inbox label and at least one of them is from someone else; a thread of only the user's
  own messages stays visible.
- **Read state** syncs through IMAP `\Seen` both ways: opening a thread sets `\Seen` on its unseen
  messages, and a message read elsewhere stops counting as unread at the next sync.
- **Unread count:** as in Gmail's Inbox, only Inbox threads count as unread. A thread's unread count is
  the number of its unseen messages while it is in the Inbox, and 0 once it is archived: mail that
  filters skip the Inbox with, or that was archived unread, stays unseen in Gmail but is not unread
  in `most`. Its messages keep their real `\Seen` state, so moving the thread back to the Inbox
  counts them again.

- **Deletions:** a message expunged from All Mail on the server (deleted, moved to Trash or Spam
  elsewhere) is removed from `most` at the next check: on an expunge reported during IDLE and at
  every full refresh. A thread left without messages is removed too.
- **Waking:** when the device reports a network change, the screen turning on or the end of Doze,
  each Gmail connection is checked: IDLE is ended, and a connection that does not answer within
  10 seconds is closed and reconnected at once. An account waiting to reconnect retries right away,
  unless its login was rejected.

### Actions

Email threads and single messages offer these actions. Each runs only on the user's tap, takes
effect in `most` at once and is applied to Gmail over IMAP, queued until the connection is up:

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
- Marking a thread unread returns to the previous screen, so opening the thread does not mark it read
  again.

### Login

An account logs in through the generic login UI (see [login-and-health.md](login-and-health.md))
with one of two methods. Either way the credential goes to the secret store (see
[data-model.md](data-model.md#secrets)), never the database, the settings file or the log.

- **App password:** the user enters the Gmail address and a 16-character app password. IMAP logs in
  with `LOGIN` and SMTP with `AUTH PLAIN`. The login is verified against IMAP before the account is
  saved; a rejected password asks again. The step shows how to create an app password: turn on
  2-Step Verification, then create one at `myaccount.google.com/apppasswords`.
- **Google sign-in (OAuth):** IMAP and SMTP authenticate with XOAUTH2.
- **Calendar invites:** `text/calendar` parts are indexed as activity keys (see
  [dedup.md](dedup.md)). Once the matching event exists, the invitation email is hidden from the hub.

### OAuth

- One Google Cloud project with an OAuth client covers Gmail (a restricted scope), Contacts and
  Calendar (sensitive scopes).
- The client is of type **Desktop app**, and the same client serves the Mac and the phone. Sign-in
  uses the authorization-code flow with PKCE (S256) and a loopback redirect
  (`http://127.0.0.1:<port>/`) that the core listens on for the one sign-in. Google's Android client
  type would need the app's signing-key fingerprint and no longer takes custom-scheme redirects, while
  the loopback redirect of a Desktop client works on both platforms.
- The user pastes the client ID and client secret into the sign-in step. They are kept in the secret
  store and offered again for every later Google sign-in. A Desktop client's secret is not
  confidential; Google still requires it at the token endpoint.
- Sign-in opens Google's consent page in the system browser, never in an embedded webview, which
  Google blocks. The page then redirects to the loopback address, and the core exchanges the code
  for tokens and reads the account's address from the ID token.
- The refresh token is stored per Google account in the secret store and shared by that account's
  Gmail and Contacts. Access tokens are refreshed shortly before they expire; a refresh Google
  rejects (`invalid_grant`) marks the accounts using it `BAD_CREDENTIALS`.
- Gmail asks for `https://mail.google.com/` with `openid` and `email`, and IMAP and SMTP log in with
  XOAUTH2. An account that already logged in with an app password switches to OAuth.
- The app's publishing status is "In production" and unverified, for under 100 users: users see a
  one-time warning screen, and refresh tokens do not expire after 7 days as they would in Testing
  mode.
- Scopes are added incrementally, per feature: each sign-in asks only for its feature's scopes and
  sets `include_granted_scopes`, so the newest refresh token covers everything granted so far.
- For a Google Workspace domain the user administers, the admin marks the OAuth client as
  **Trusted** (Admin console → Security → API controls → App access control), which removes the
  unverified-app block for that domain.
- App passwords are the fallback when OAuth login breaks, and work before the user has created an
  OAuth client.
- The user creates the GCP project and the OAuth clients under their own Google account, following
  step-by-step instructions that ship with `most`.

## Rendering

- **Summary:** every email has a one-line plain-text summary, "Subject — first lines", which
  notifications, hub previews and search use. It comes from the plain-text part, or from the HTML
  when that is all the email has (or when its text part is really HTML): tags, style and script
  blocks, comments, hidden preheader text and zero-width padding are dropped, entities decoded,
  whitespace collapsed, quoted history and signatures removed, and the result truncated. Only real
  HTML tags count as markup: plain text keeps its angle brackets, and `<https://…>` links and
  `<name@host>` addresses lose only their brackets. Stored summaries that still hold markup or
  bracketed links are cleaned once when the core starts.
- **Plain-text emails** show as a text bubble with quoted text and signatures stripped, using an
  email_reply_parser port (`Teamwork/mailstrip`). URLs in the text are links.
- **HTML emails** render inline where they are read, in the thread's bubble, through the platform's
  web engine: an Android WebView per email (on macOS, WKWebView). The view is as tall as its
  content, never scrolls inside, and is created only when the bubble comes on screen. Views are
  reused as the list scrolls, so a long thread scrolls smoothly.
- **Stable heights:** a bubble takes its final height before its web view has measured, so the
  thread does not jump while emails load:
  - its height is the one measured the last time it was shown at about the same width, which the
    app reports to the core and the core keeps in the email item; otherwise a 180 dp placeholder;
  - the page's measurements are coalesced: the bubble changes size once, animated, after the page
    and its images have settled (about a second), and afterwards it only grows;
  - an email whose remembered height still fits does not change size at all, so a reopened thread
    lays out exactly, including where it opens at "New messages".
- **Quoted history** stays collapsed behind "Show quoted text". The core splits the HTML at the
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
- **Sandbox:** the web view has JavaScript, file access, content access and storage off. The page
  carries the core's Content-Security-Policy, which forbids scripts, frames and forms and, unless
  remote images were allowed, every remote load; the web view also blocks network loads until then.
- **Remote images** are blocked by default. One prompt covers the whole view, never one per email:
  when any email in a thread or a person view has blocked remote images, a small banner at the top
  of the timeline offers:
  - **Load once:** remote images load in every email of this thread or view, including emails that
    render later while scrolling, until the app restarts;
  - **Always for this contact:** the core remembers the approval for the person behind each sender
    of the blocked emails, so every email from that person, in every thread and on every account,
    loads its images from then on. It is stored against the sender's identity and applies to every
    identity of the person holding it, so it survives merges and follows a split identity. A sender
    who belongs to no person is approved as that sender alone.
  - Tracking pixels stay removed either way.
- A person approved for remote images shows "Remote images: always load" with **Revoke** in their
  contact profile.
- **Links** never open inside the web view. Tapping one shows the real URL, and opens it in the
  system browser after the user confirms.
- **Width:** an HTML email's bubble uses the full width of the timeline, not the narrower width of
  text bubbles, and the email fills the bubble edge to edge.
- **Fit to width:** an inline email never scrolls sideways. It lays out at the bubble's width, with
  images limited to that width and long words and URLs wrapping. When its content is still wider (a
  fixed 600 px newsletter table), the core of the page is scaled down with CSS `zoom` so it fits
  exactly; the measured height is that of the scaled page, and the scale is remembered with the
  height so the email opens at once at its fitted size next time.
- **Gestures:** the inline web view takes no gestures of its own, so one-finger drags always scroll
  the timeline. A tap reaches the email (links, see below). A two-finger pinch opens the full-screen
  viewer, which zooms and pans natively with sharp text; "Full screen" opens it too. Zooming in place
  inside the timeline was rejected: a zoomed web view has to own drags to pan, which takes scrolling
  away from the list, and scaling its picture blurs the text.
- **Attachments** show under the email's body, one card each: a file-type icon, the file name and
  its size. Images shown inside the HTML through `cid:` are not listed, unless the email also marks
  them as attachments.
  - **Previews:** an image attachment shows a thumbnail and a PDF its first page, but only when the
    email's raw MIME is already cached on the device; otherwise the card shows the icon. Nothing is
    downloaded for a preview.
  - **Tap** opens the attachment in the system viewer. The core takes it from the cached raw MIME,
    or else fetches just that MIME part over IMAP (`BODY.PEEK[<part>]`) on a separate connection,
    streaming it to a file in the app's storage, up to 50 MB. The card shows the download's
    progress and any error.
  - **Long-press or "⋯"** offers Save to Downloads, Share and Open with.
  - Saved attachment files are a cache, removed with the app's other caches.
- **Dark mode:** HTML emails render on a light card in both themes. Inverting colours breaks many
  designed emails and their images, so `most` does not transform them.

## Generic IMAP and POP3 (P2)

- Generic IMAP and POP3 reuse the same email code as Gmail.
- Threads come from `References` and `In-Reply-To`, falling back to the normalized subject plus the
  participants.
- POP3 polls, and keeps read state locally.
