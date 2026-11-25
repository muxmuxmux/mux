# GitHub

GitHub is a native source, not a bridge (P1, at the user's request). Its notifications inbox
becomes hub threads: each issue, pull request or discussion with activity is one conversation, and
its comments and reviews are that conversation's items. A repository is a channel of its own, so a
profile can claim it, or its whole organization, ahead of another profile that holds the whole
account (see [views.md](views.md#which-profile-a-conversation-is-in)).

## Why a native source

No maintained bridgev2 GitHub connector exists. matrix-hookshot, the only Matrix GitHub bridge, is
TypeScript and receives webhooks, which need a public server. `most` has no server, so the
`sources/github` package polls GitHub's REST API from the device, as Gmail syncs over IMAP. It is
never converted into Matrix events.

## Accounts and login

`most` supports several GitHub accounts at once (personal and work), each its own account
`github:<login>` of kind `code`. The account's own login is the user's identity, so it belongs to the
self person.

GitHub's notifications API accepts only a **classic personal access token** or an OAuth App's token.
Fine-grained personal access tokens are refused by every notifications endpoint, so `most` does not
offer them. Two sign-in methods, both through the generic login UI (see
[login-and-health.md](login-and-health.md)):

- **Personal access token** (recommended): one user input step. Its instructions:
  1. On GitHub, open Settings → Developer settings → Personal access tokens → **Tokens (classic)**,
     or go to `github.com/settings/tokens/new`.
  2. Name it "most", choose an expiration, and tick the scopes **notifications** and **repo** (or
     only **public_repo** if `most` should see public repositories only). `repo` covers reading and
     commenting on issues, pull requests and discussions, and reacting.
  3. Choose **Generate token**, copy the token (it starts with `ghp_`) and paste it into the field.
  4. For an organisation that uses SAML single sign-on, choose **Configure SSO** next to the token
     and authorise it for that organisation.

  The pasted text is cleaned first: spaces, line breaks and quotes anywhere, and a leading
  `Bearer ` or `token `, are dropped. Tokens starting `ghp_`, `gho_` and `github_pat_` are all
  checked. The check runs before the account is saved: `GET /user`, then one page of the inbox
  (`GET /notifications?per_page=1`), the call the source depends on. When it fails, the token step
  is shown again with the reason at the top of its instructions and as the note under the field,
  next to Continue:
  - **401:** GitHub rejected the token; copy it again, or it expired or was revoked;
  - **missing scopes:** which of `notifications` and `repo` are missing (from `X-OAuth-Scopes`),
    what the token has, and how to add them without making a new token;
  - **fine-grained token** (`github_pat_`) that the inbox refuses: why, and how to make a classic one;
  - **single sign-on:** a 403 with `X-GitHub-SSO`: authorise the token for the organisation, with
    GitHub's authorisation link;
  - **rate limited:** until when;
  - **network:** `api.github.com` could not be reached.

  Each check is logged at INFO with the token's kind and length, the HTTP status, the scopes header
  and the outcome, never the token itself.
- **Sign in with GitHub (device flow)**, offered only after the user has created an OAuth App of
  their own. `most` never creates one. Its first step shows how:
  1. Open `github.com/settings/developers` → **OAuth Apps** → **New OAuth App**.
  2. Any name ("most"), homepage `https://github.com`, callback URL `https://github.com` (unused).
  3. After **Register application**, tick **Enable Device Flow** and save.
  4. Copy the **Client ID** into the field. No client secret is needed.

  The core then asks GitHub for a device code with the scopes `notifications repo`, and the next
  step shows the user code with **Open github.com/login/device**. The user enters the code there and
  approves; the core polls at GitHub's interval (slowing down when told to) until the token arrives,
  the code expires or the user declines. The client ID is kept for later sign-ins.

Either way the token goes to the secret store under `github/<login>/token` (see
[data-model.md](data-model.md#secrets)), never the database, the settings file or the log. Signing in
to the same login again replaces its token. Removing the account deletes the token on the device; it
never revokes it on GitHub, which the confirmation says.

A token GitHub rejects (401) marks the account `BAD_CREDENTIALS` ("GitHub rejected the token; sign in
again"), and polling stops until the user signs in again. An expired classic token reads the same.

## Sync

- **Polling the inbox:** `GET /notifications?all=true` with `If-Modified-Since` set to the last
  `Last-Modified`. An unchanged inbox answers `304 Not Modified`, which costs no rate limit. The
  first sync reads up to 5 pages of 50 (the newest 250 threads, at most 30 days old).
- **Cadence:** every 60 seconds while the app is on screen, every 15 minutes otherwise, and never
  faster than GitHub's `X-Poll-Interval`. Polls run on the core's timer loop but never set the exact
  wake-up alarm (see [architecture.md](architecture.md#timers-and-wake-ups)): with the screen off, a
  due poll runs at the next moment the core is awake anyway, such as a connection keepalive. The
  device waking from Doze, and the app coming on screen, poll once at once, still within
  `X-Poll-Interval`; a keepalive pass does not. **Refresh** in a thread's menu
  fetches that thread at once.
- **Across restarts:** the time of the last poll and `X-Poll-Interval` are kept with the inbox
  cursor, so the cadence continues from the last poll. A start polls at once only when a poll came
  due while `most` was off; otherwise it waits as above.
- **App on screen:** the Android app tells the core when its activity resumes and pauses; until it
  says so, the core assumes the background cadence.
- **Threads:** every notification whose subject is an Issue, PullRequest or Discussion is one
  conversation of kind `thread`. Other subjects (releases, commits, check suites, security alerts)
  are skipped. A conversation's native ID is
  `github:<login>/<owner>/<repo>/<issue|pull|discussion>/<number>`, lowercased, so the same issue
  seen from two accounts is two conversations, one per account.
- **Title:** "owner/repo#123 Title", updated when the title changes.
- **Items:** when a notification is new or its `updated_at` moved, its thread is fetched with
  conditional requests (ETags):
  - the issue or pull request itself, whose body is the thread's first item (`opening`);
  - issue comments (`comment`), only those newer than the last one stored (`since`);
  - for pull requests, reviews with a body or a decision (`review`: approved, changes requested,
    commented) and review comments (`review_comment`, with the file path and line);
  - for discussions, the discussion body and its comments and replies through GraphQL.
  Each is an item of kind `github` keyed `github:<login>/<owner>/<repo>/<type>/<id>`, with its
  markdown body, author, URL, reactions and, for review comments, path, line and diff hunk. Its
  summary is the body's first line as plain text.
- **Authors** are identities on the `github` network keyed by the lowercased login, named by the
  login (or the profile name when GitHub returns one). Each yields a `github:<login>` key and, when
  the user's public profile shows an email, an `email` key, so a colleague's GitHub and email merge
  into one person. Public emails are read once per login per week at most, and only for authors of
  threads the user takes part in.
- **Thread classification:** GitHub threads are **standalone threads** (see
  [views.md](views.md#threads)): one hub row each, never merged into a person or group thread.
- **State:** the pull request's or issue's state (open, closed, merged, draft) and, for an open pull
  request, its CI state from the head commit's check runs (success, failure, pending) are kept with
  the thread. Check runs are read only while the pull request is open, once per new head commit and
  at most every 5 minutes; a token without access to checks skips CI.
- **Reason:** GitHub's `reason` becomes a small label on the thread: `review_requested` → "Review",
  `mention` and `team_mention` → "Mention", `assign` → "Assigned", `author` → "Author", `comment` →
  "Commented", `state_change` → "State", `ci_activity` → "CI", `subscribed` and `manual` → "Watching",
  `security_alert` → "Security", `invitation` → "Invite", anything else → "Activity". The label
  shows as a small chip on the thread's hub row (see [views.md](views.md#hub-list)) and in its
  header.
- **Read state** syncs both ways: a notification GitHub reports read clears the conversation's
  unread count at the next poll, and opening a thread in `most` marks its notification read on
  GitHub (`PATCH /notifications/threads/{id}`). A thread's unread count is 1 while its notification
  is unread.
- **Done** syncs both ways: **Done** in `most` marks the notification done on GitHub
  (`DELETE /notifications/threads/{id}`) and archives the conversation like a Gmail thread out of
  the Inbox (the network's archive flag, see [data-model.md](data-model.md#conversation)). A thread
  marked done elsewhere disappears from GitHub's inbox; at each full reconciliation (every 15
  minutes) a known thread updated within the first sync window that GitHub no longer lists is
  archived the same way. New activity brings the notification back, which unarchives the thread.
- **Notifications** on the phone follow the usual rules (see
  [chat-networks.md](chat-networks.md#notifications)): a new item from someone else in an unread
  thread notifies, titled with the thread's title and the reason label. A team-only mention the
  user ignores for its organisation never notifies (see [Team mentions](#team-mentions)).

## Team mentions

In an organisation with a busy team, being in that team means a notification each time someone
@-mentions it. Per organisation, the user can ignore notifications whose only reason is a team
mention, and keep those that are about them.

- **What GitHub reports.** Each notification has one `reason`, which follows the thread's latest
  notification and changes when a later one has a different reason: `mention` when the user was
  @-mentioned by name, `team_mention` when a team the user is in was. A thread where the user was
  mentioned by name stays `mention` however often its teams are mentioned later. Which reason
  GitHub reports when one comment mentions both the user and one of their teams is
  **[unverified]**; GitHub's documentation does not say. A team asked to review a pull request is
  `review_requested`, not a team mention, so it is never ignored here.
- **The setting**, per GitHub account and organisation: **Ignore team-only mentions**, off by
  default, ignores team mentions of every team the user is in there. When GitHub lists the user's
  teams, each team also has its own checkbox, **Ignore @org/team**, for ignoring only some teams;
  while the organisation's switch is on, every box is ticked and greyed out. A change takes effect
  with the next item, without reconnecting.
- **What is ignored.** A new item notifies as usual unless all of these hold: the thread's reason
  is `team_mention`; the repository's owner has a rule; the user wrote nothing in the thread and is
  not @-mentioned by login in any of its items (the opening post, comments and reviews); and, for a
  per-team rule, the thread @-mentions at least one ignored team (`@org/team`) and none of the
  user's teams that are not ignored. A per-team rule with no team mention found in the thread
  notifies, since `most` cannot tell which team it was. So a direct mention in the same thread, the
  user's own thread, a review request, an assignment and every other reason still notify, and other
  organisations are not affected.
- **An ignored item arrives silently**, as a muted account's messages do (see
  [login-and-health.md](login-and-health.md#account-settings)): the thread is in the hub with the new
  item, its unread state follows GitHub as always and its label still reads "Mention", but nothing
  alerts, now or later. It is not hidden, so the thread is there if the user looks.
- **Listing the teams.** The user's teams come from `GET /user/teams` (up to 5 pages of 100), read
  when the account's settings open and at most once an hour, and kept on the device. A classic token
  needs the `user`, `repo` or `read:org` scope for it; `most` already asks for `repo`, so no new
  scope or sign-in is needed. Teams of an organisation that uses SAML single sign-on are listed only
  once the token is authorised for it **[unverified]**. When GitHub refuses the list (for example a
  token with only `public_repo`), the settings say so and offer the per-organisation switch alone,
  for every organisation whose repositories have appeared, never the user's own login.
- Each change of a rule, and a team list GitHub refuses, is logged at INFO with the organisation and
  team or the HTTP status, never message text.

## Actions

Each action runs only on the user's tap. `most` never comments, reacts, closes, merges, approves or
marks anything on its own.

| Action | Where | On GitHub |
|---|---|---|
| **Reply** | the composer | posts an issue comment (`POST /repos/{o}/{r}/issues/{n}/comments`), or a discussion comment through GraphQL. Replying to one item quotes its first lines as a markdown quote (`> @author wrote:`) above the text |
| **React** | an item's long-press menu | adds one of GitHub's eight reactions (+1, −1, laugh, confused, heart, hooray, rocket, eyes) to that comment, review comment or opening post. Tapping the user's own reaction again removes it |
| **Mark read** | opening the thread | marks the notification read |
| **Done** | the thread's menu | marks the notification done and archives the thread |
| **Unsubscribe** | the thread's menu | ignores the thread (`PUT /notifications/threads/{id}/subscription` with `ignored: true`) and marks it done; a later mention subscribes the user again, as on GitHub |
| **Open in browser** | the thread's menu and each item's menu | opens the thread's or item's `html_url` in the system browser |
| **Refresh** | the thread's menu | fetches the thread now |

- Writes are spaced at least one second apart per account, as GitHub asks of content-creating
  requests.
- A comment typed while the account is offline or rate limited is not queued: the send fails with
  GitHub's error and the text stays in the composer.
- A reply is stored at once as the user's own item and replaced by GitHub's copy when the response
  arrives.

## Rendering

- An item's body is GitHub-flavoured markdown, rendered natively by the app: paragraphs, headings,
  bold, italic, strikethrough, inline code, fenced code blocks (monospace, horizontally scrollable,
  never highlighted), block quotes, bullet and numbered lists, task list boxes (read-only), links
  and `@mentions`. Raw HTML in the markdown is not interpreted: tags are dropped, their text kept.
  Images are shown as their alt text with a link, never loaded.
- Nothing runs: there is no web view, so the body cannot run scripts or load anything remotely.
- Links never open by themselves: tapping one shows the real URL and opens it in the system browser
  after the user confirms, as in emails. An `@mention` links to the user's GitHub profile, and
  `#123` to the issue in the same repository.
- A review shows its decision as a chip ("Approved", "Changes requested", "Commented"); a review
  comment shows its file path and line above the body.
- The thread's header shows the thread's state chip (Open, Draft, Merged, Closed) and, for an open
  pull request, a CI chip (Checks passing, Checks failing, Checks running), plus the reason label.
- The bubble shows each comment's reaction counts as small chips, with the user's own reactions
  highlighted.

## Rate limits

GitHub allows 5,000 REST requests an hour per user, a GraphQL point budget, and secondary limits on
bursts and content creation. `most` stays far below them:

- Every read is conditional: `If-Modified-Since` for the inbox and `If-None-Match` (ETag) for
  threads, so unchanged answers are `304` and free.
- Requests of one account run one at a time, never in parallel.
- Each response's `X-RateLimit-Remaining` and `X-RateLimit-Reset` are kept. Below 100 remaining, only
  the inbox is polled and thread fetches wait for the reset.
- A `403` or `429` that is a rate limit stops the account's requests until the stated time:
  `Retry-After` when present, else `X-RateLimit-Reset` when `X-RateLimit-Remaining` is 0, else one
  minute, doubling on each repeat up to one hour. The account shows "Rate limited until 14:05" in
  amber and recovers by itself.
- `5xx` answers and network errors retry at the next poll with the same doubling backoff.
- The GitHub row of the per-network policy table (see [directory.md](directory.md#rate-limits)) has
  no directory sync and no live people search: GitHub logins are found only through threads.

## Repositories

- A conversation's repository is `owner/name` from its native ID. The API returns it as
  `github_repo` on GitHub conversations and as `github_repos` on hub threads.
- The **organization** (the repository owner) is the primary unit for grouping: the channel rail
  lists a GitHub account's organizations, and the profile editor offers "All of <owner>" first,
  with single repositories as a collapsed second level (see [views.md](views.md#channel-rail) and
  [views.md](views.md#profile-editor)). Hub rows stay one per thread.
- The repositories seen so far are listed per account, newest activity first, with their owners,
  for the profile editor and the channel rail.
- The hub can be filtered to one organization (`repo:<account id>/<owner>/*`) or one repository
  (`repo:<account id>/<owner>/<name>`).
