# Email

Email is a native source, not a bridge. It keeps email shapes in the store and is never converted
into Matrix events.

## Gmail (P1)

`most` supports several Gmail accounts at once, each its own account.

- **Protocol:** IMAP and SMTP with XOAUTH2, using Gmail's IMAP extensions: `X-GM-THRID` (thread id),
  `X-GM-MSGID` (stable message id) and `X-GM-LABELS` (labels). These fields need raw fetch items.
- **Libraries:** `emersion/go-imap` v2, `go-message` and `go-sasl`.
- **Push:** IMAP IDLE, one connection per account, on INBOX or on All Mail to see everything. On
  Android, IDLE runs in the same foreground service as the bridges.
- **Threads:** each `X-GM-THRID` is one conversation.
- **Sending:** SMTP, with the threading headers (`In-Reply-To`, `References`) that keep a reply in
  its thread.
- **Archive** removes the Inbox label.
- **Read state** syncs through IMAP `\Seen`.
- **Calendar invites:** `text/calendar` parts are indexed as activity keys (see
  [dedup.md](dedup.md)). Once the matching event exists, the invitation email is hidden from the hub.

### OAuth

- One Google Cloud project with an OAuth client covers Gmail (a restricted scope), Contacts and
  Calendar (sensitive scopes). There are separate OAuth clients for desktop and Android.
- The app's publishing status is "In production" and unverified, for under 100 users: users see a
  one-time warning screen, and refresh tokens do not expire after 7 days as they would in Testing
  mode.
- Scopes are added incrementally, per feature.
- For a Google Workspace domain the user administers, the admin marks the OAuth client as
  **Trusted** (Admin console → Security → API controls → App access control), which removes the
  unverified-app block for that domain.
- App passwords are the fallback when OAuth login breaks.
- The user creates the GCP project and the OAuth clients under their own Google account, following
  step-by-step instructions that ship with `most`.

## Rendering

- Email bodies show with quoted text and signatures stripped, using Gmail's `div.gmail_quote`
  heuristic plus an email_reply_parser port (`Teamwork/mailstrip`).
- The full HTML opens in a sandboxed WebView or WKWebView with JavaScript off.
- Remote images are blocked by default.

## Generic IMAP and POP3 (P2)

- Generic IMAP and POP3 reuse the same email code as Gmail.
- Threads come from `References` and `In-Reply-To`, falling back to the normalized subject plus the
  participants.
- POP3 polls, and keeps read state locally.
