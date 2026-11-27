# GitHub

GitHub is a native source, not a bridge (P1, at the user's request). Its notifications inbox
becomes hub threads: each issue, pull request or discussion with activity is one conversation, and
its comments and reviews are that conversation's items. A repository is a channel of its own, so a
profile can claim it, or its whole organization, ahead of another profile that holds the whole
account (see [views.md](views.md#which-profile-a-conversation-is-in)).

## Why a native source

No maintained bridgev2 GitHub connector exists. matrix-hookshot, the only Matrix GitHub bridge, is
TypeScript and receives webhooks, which need a public server. `mux` has no server, so the
`sources/github` package polls GitHub's REST API from the device, as Gmail syncs over IMAP. It is
never converted into Matrix events.

## Accounts and login

`mux` supports several GitHub accounts at once (personal and work), each its own account
`github:<login>` of kind `code`. The account's own login is the user's identity, so it belongs to the
self person.

GitHub's notifications API accepts only a **classic personal access token** or an OAuth App's token.
Fine-grained personal access tokens are refused by every notifications endpoint, so `mux` does not
offer them. Two sign-in methods, both through the generic login UI (see
[login-and-health.md](login-and-health.md)):

- **Personal access token** (recommended): one user input step. Its instructions:
  1. On GitHub, open Settings → Developer settings → Personal access tokens → **Tokens (classic)**,
     or go to `github.com/settings/tokens/new`.
  2. Name it "mux", choose an expiration, and tick the scopes **notifications**, **repo** (or
     only **public_repo** if `mux` should see public repositories only), **read:org** and
     **read:user**. `repo` covers reading and commenting on issues, pull requests and discussions,
     and reacting; `read:org` lets `mux` read the user's organizations, their members and teams;
     `read:user` adds the user's private contributions (see [People from GitHub](#people-from-github)).
     All four are read-only except `repo`'s commenting, which `mux` uses only on the user's tap.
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
  - **missing scopes:** which of `notifications`, `repo`, `read:org` and `read:user` are missing
    (from `X-OAuth-Scopes`), what the token has, and how to add them without making a new token. A
    broader scope counts for the narrower one: `admin:org` or `write:org` for `read:org`, `user`
    for `read:user`, `repo` for `public_repo`;
  - **fine-grained token** (`github_pat_`) that the inbox refuses: why, and how to make a classic one;
  - **single sign-on:** a 403 with `X-GitHub-SSO`: authorise the token for the organisation, with
    GitHub's authorisation link;
  - **rate limited:** until when;
  - **network:** `api.github.com` could not be reached.

  Each check is logged at INFO with the token's kind and length, the HTTP status, the scopes header
  and the outcome, never the token itself.
- **Sign in with GitHub (device flow)**, offered only after the user has created an OAuth App of
  their own. `mux` never creates one. Its first step shows how:
  1. Open `github.com/settings/developers` → **OAuth Apps** → **New OAuth App**.
  2. Any name ("mux"), homepage `https://github.com`, callback URL `https://github.com` (unused).
  3. After **Register application**, tick **Enable Device Flow** and save.
  4. Copy the **Client ID** into the field. No client secret is needed.

  The core then asks GitHub for a device code with the scopes `notifications repo read:org
  read:user`, and the next
  step shows the user code with **Open github.com/login/device**. The user enters the code there and
  approves; the core polls at GitHub's interval (slowing down when told to) until the token arrives,
  the code expires or the user declines. The client ID is kept for later sign-ins.

Either way the token goes to the secret store under `github/<login>/token` (see
[data-model.md](data-model.md#secrets)), never the database, the settings file or the log. Signing in
to the same login again replaces its token. Removing the account deletes the token on the device; it
never revokes it on GitHub, which the confirmation says.

A token GitHub rejects (401) marks the account `BAD_CREDENTIALS` ("GitHub rejected the token; sign in
again"), and polling stops until the user signs in again. An expired classic token reads the same.

### New permissions

An account signed in before `mux` asked for `read:org` and `read:user` keeps a token without them.
GitHub names a token's scopes in `X-OAuth-Scopes` on every answer, and the account reads it from
each inbox poll:

- While `read:org` or `read:user` is missing (counting the broader scopes above), the account's
  health is red, state `NEEDS_REAUTH`, with "GitHub needs new permissions: Sign in again" (see
  [login-and-health.md](login-and-health.md#account-health)). Nothing else changes: the inbox keeps
  polling, threads keep syncing and notifying, and actions keep working. The
  [people pass](#people-from-github) runs only the steps the token allows: without `read:org` no
  organization, member or team is read, and without `read:user` private contributions are missing.
- Signing in again (either method) replaces the token. Adding the scopes to the same classic token
  on GitHub (Edit → tick → Update token) also works: the next poll sees them and the account turns
  green.
- A classic personal access token is accepted whenever it has the four scopes; it never has to be
  replaced by a device-flow sign-in.
- The change is logged at INFO once each way, with the missing scope names, never the token.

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
- **Inbox sync settings:** Accounts sets a default for GitHub notification polling. Each GitHub
  account can inherit it or choose **Provider default**, **Weekly**, **On demand**, or **Off**.
  Provider default keeps the opening and wake behavior above. Weekly waits at least seven days
  between automatic polls and uses the ordinary wake policy. On demand runs only on **Sync now**.
  Off prevents new inbox polls. A pass already running can finish. Scheduled polls and Sync now
  share one worker and honor GitHub's poll interval and rate-limit backoff. Sync now is available
  in every mode except Off. A request waiting in this process can be made again after restart.
  These settings leave stored threads, thread Refresh, and the separate people pass available.
- **Across restarts:** the time of the last poll and `X-Poll-Interval` are kept with the inbox
  cursor, so the cadence continues from the last poll. A start polls at once only when a poll came
  due while `mux` was off; otherwise it waits as above.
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
  into one person. Profiles (with the public email) are read once per login per week at most, and
  only for authors of threads the user takes part in and the people the
  [people pass](#people-from-github) finds.
- **Apps are not authors.** A comment by a bot or app (a login ending in `[bot]`, or GitHub's
  `type: "Bot"`) keeps its author's login in the item and shows it, but creates no identity: a bot
  is never a person (see [GitHub addresses are not people](#github-addresses-are-not-people)).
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
  unread count at the next poll, and opening a thread in `mux` marks its notification read on
  GitHub (`PATCH /notifications/threads/{id}`). A thread's unread count is 1 while its notification
  is unread.
- **Done** syncs both ways: **Done** in `mux` marks the notification done on GitHub
  (`DELETE /notifications/threads/{id}`) and archives the conversation like a Gmail thread out of
  the Inbox (the network's archive flag, see [data-model.md](data-model.md#conversation)). A thread
  marked done elsewhere disappears from GitHub's inbox; at each full reconciliation (every 15
  minutes) a known thread updated within the first sync window that GitHub no longer lists is
  archived the same way. New activity brings the notification back, which unarchives the thread.
- **Notifications** on the phone follow the usual rules (see
  [chat-networks.md](chat-networks.md#notifications)): a new item from someone else in an unread
  thread notifies, titled with the thread's title and the reason label. A team-only mention the
  user ignores for its organisation never notifies (see [Team activity](#team-activity)).

## Team activity

Turn on **Mute team-only activity** for an organisation or selected team. A verified team-only
thread stays in the Inbox with its unread state and GitHub reason. It appears muted and its new
items arrive silently.

- GitHub reports **Mention** for a direct @-mention or a team @-mention. Its review request reason
  can also apply to either the user or a team. A team review request qualifies only when the
  synced pull request lists a requested team the user belongs to and the individual reviewer list
  confirms the user was not requested. Missing reviewer or membership evidence leaves alerts on.
- A direct @-mention, the user's own assignment or review request, authorship, or participation
  keeps the thread's alerts active under this rule. Later team activity does not undo a verified
  direct involvement. The user's explicit chat, account and profile mutes still apply.
- With an organisation-wide rule, all of its teams are selected. With a per-team rule, at least
  one identified team must be selected and none of the user's other identified teams may be
  unmuted. A team mention with no identifiable team qualifies for the organisation-wide rule.
  A setting change updates the Inbox without reconnecting.

- **Listing the teams.** The user's teams come from `GET /user/teams` (up to 5 pages of 100), read
  when the account's settings open and at most once an hour, and kept on the device. A classic token
  needs the `user`, `repo` or `read:org` scope for it; `mux` already asks for `repo`, so no new
  scope or sign-in is needed. Teams of an organisation that uses SAML single sign-on are listed only
  once the token is authorised for it **[unverified]**. When GitHub refuses the list (for example a
  token with only `public_repo`), the settings say so and offer the per-organisation switch alone,
  for every organisation whose repositories have appeared, never the user's own login.
- Each change of a rule, and a team list GitHub refuses, is logged at INFO with the organisation and
  team or the HTTP status, never message text.

## Actions

Each action runs only on the user's tap. `mux` never comments, reacts, closes, merges, approves or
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
- Incoming posts and reviews use the standard sender avatar and name next to the bubble. A
  linked sender opens their contact profile. The thread header opens a contributor list sourced
  from visible posts and submitted reviews on that thread. A manual thread refresh also checks
  stored contributors for missing public profiles, starting with the opening author. This uses
  the same capped lookup and weekly cooldown as sync, including the local author picture.
- A review shows its decision as a chip ("Approved", "Changes requested", "Commented"); a review
  comment shows its file path and line above the body.
- The thread's header shows the thread's state chip (Open, Draft, Merged, Closed) and, for an open
  pull request, a CI chip (Checks passing, Checks failing, Checks running), plus the reason label.
- The bubble shows each comment's reaction counts as small chips, with the user's own reactions
  highlighted.

## Rate limits

GitHub allows 5,000 REST requests an hour per user, a GraphQL point budget, and secondary limits on
bursts and content creation. `mux` stays far below them:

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
- The [people pass](#people-from-github) has its own pacing, at most a tenth of GitHub's limits,
  and never delays the inbox (see [Pacing](#pacing)). GitHub has no live people search (see
  [directory.md](directory.md#rate-limits)).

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

## GitHub addresses are not people

A repository, an organization or an app is never a person or an identity. GitHub's notification
email comes from `notifications@github.com` (named after whoever acted), is addressed to the
repository (`api@noreply.github.com`, named "example-org/api") with reason addresses such as
`mention@noreply.github.com` or `author@noreply.github.com` in Cc, and replies go to
`reply+…@reply.github.com`. These addresses stand for the repository or the thread, so:

- **GitHub system addresses** are every address on `noreply.github.com` (the repository and reason
  forms), on `reply.github.com`, and `notifications@github.com` and `noreply@github.com`, matched
  case-insensitively. A user's commit address on `users.noreply.github.com` is not one of them: it
  belongs to a person, but is never used as a key (see [Matching](#matching)).
- No source makes an identity of a system address: an email's sender, recipients and Cc keep it in
  the message's headers and show it there, but it gets no identity, no `email` key, no person and no
  Graph node. An email thread whose only other participants are system addresses is a standalone
  thread (see [views.md](views.md#threads)), titled by its subject.
- A contact card never gets a system address as a key.
- The GitHub source's bots and apps are the same (see [Sync](#sync), "Apps are not authors").
- **Upgrade.** Once, at the first start of this version, `mux` removes what earlier versions stored:
  every identity whose address is a system address, on any email network, and every `github`
  identity of a bot. Their items stay with their text and headers and lose only the link to the
  identity (sender and participant rows); a contact card's system-address key is removed; merge
  ops that name them are kept and match nothing. Persons left with no identity disappear, and their
  threads are classified again. The log records how many identities were removed, never the
  addresses.
- A repository appears instead where it means something: as the thread's repository (see
  [Repositories](#repositories)), and as the shared context of two people on their profiles and
  links (see [People from GitHub](#people-from-github)).

## People from GitHub

GitHub knows who the user works with: the people who commit, open pull requests and review in the
same repositories, and the members and teams of the user's organizations. A **people pass** per
GitHub account reads that, adds those people as identities and links them to each other in
[Graph](graph.md#connections). It is a Graph source, **GitHub people** (`github.people`), on by
default with Graph, with the hosts `api.github.com` and `avatars.githubusercontent.com`. While
Graph is off or paused, or the source is off, the pass does not run; the inbox and the profile
lookup of thread authors are not affected. It only reads: nothing is posted, starred, followed or
watched.

### What it reads

1. **The user's repositories.** GraphQL `viewer.contributionsCollection` for every year in
   `contributionYears` (all years): the repositories with the user's commits, pull requests and
   reviews, with counts and `isFork`; and `GET /user/repos?affiliation=owner`, the user's own. Past
   years are read on the first pass and again every 30 days, the current year on every pass.
   Without `read:user` the private ones are missing.
2. **Forks are dropped entirely.** A repository with `fork: true` (`isFork`) is ignored completely:
   its contributors, commits, pull requests and reviews never count, whoever made them, and it never
   appears anywhere. Only non-fork repositories count. (GitHub itself never counts commits in a fork
   as contributions.)
3. **Per repository** (non-fork, owned by the user or by an organization that is on, see
   [People settings](#people-settings)):
   - **contributors**, `GET /repos/{o}/{r}/contributors` (100 per page, at most 2 pages), with the
     commit count per login. Bots (`[bot]`, `type: "Bot"`) and anonymous contributors are skipped
     before counting. A repository with more than **100** contributors is **big**. GitHub answers
     `202 Accepted` while it is still computing a repository's contributors: that answer is neither
     an error nor "no contributors"; whatever was stored stands, and the repository is asked again
     at the end of the pass, at least a minute later. If it is still computing then, a short pass
     is due 15 minutes later. A `204 No Content` is an empty repository, with no contributors;
   - **pull requests** through GraphQL, newest-updated first, stopping at the newest one the last
     pass saw: author, creation time, and the authors of its reviews (approved, changes requested
     or commented). A small repository reads all of them; a big one only those involving the user
     (`search`, `repo:<o>/<r> is:pr involves:<login>`).
4. **Organizations** (needs `read:org`): `GET /user/orgs`; for each organization that is on, its
   members, `GET /orgs/{org}/members` (100 per page, at most 10 pages: an organization of more than
   1,000 members is not listed, and gives only repository and team links); the user's teams
   (`GET /user/teams`, as for [team activity](#team-activity)) and each team's members
   (`GET /orgs/{org}/teams/{slug}/members`, one page: a team of more than 100 is not read).
5. **Profiles** of every login found, 50 per GraphQL query (`user(login:)` aliases), at most once
   a week each: name, public email, avatar URL, company, location, website, bio, Twitter username,
   social accounts and when the account was created.
6. **Commit emails** (see [Matching](#matching)): for each co-contributor in a small repository,
   one page of `GET /repos/{o}/{r}/commits?author=<login>&per_page=100`, once per login and
   repository.

### Who becomes an identity

Every login found is an identity on the `github` network, keyed by the lowercased login, with
`directory` provenance on the GitHub account (see [directory.md](directory.md#provenance)) and one
relation, the strongest that applies:

| Relation | Who | Shown as |
|---|---|---|
| `collaborator` | A **co-contributor**: someone with at least one commit or pull request in a non-fork repository of at most 100 contributors where the user has one too; or someone who reviewed the user's pull request, or whose pull request the user reviewed, in any non-fork repository | "Co-contributor on GitHub" |
| `team` | In one of the user's teams | "In your team on GitHub" |
| `org_member` | A member of an organization that is on, who is neither of the above; only while **Include org members who never contributed with you** is on | "Member of an organization on GitHub" |

- A member of an organization who co-contributed, shares a team or reviewed is always added, with
  that relation, whatever the include setting.
- Bots and apps are never identities.
- `collaborator` and `team` make a person someone the user knows (see
  [people.md](people.md#suggestions)); `org_member` does not, like a Slack workspace member.
- A pass that finishes removes the account's GitHub directory rows it did not see, and identities
  left with nothing are deleted, as for every directory.

### Profiles and pictures

- The profile's name fills the identity's name when GitHub has one; otherwise the login is the name.
- The company, location, website, bio, Twitter username and social accounts are kept on the
  identity and shown in the profile's GitHub section (see [graph.md](graph.md#github)).
- **The avatar** is downloaded from `avatars.githubusercontent.com` at 2× the profile picture size
  (the `s=` parameter) into the blob store, once per avatar URL (GitHub changes its `v=` when the
  user uploads a new picture), and becomes the identity's picture.
- **Default identicons are skipped.** A user who never uploaded a picture has a generated identicon,
  worse than initials. An avatar that decodes to a light background plus a single other colour in a
  left-right symmetric 5 × 5 block pattern is treated as no picture.
- A GitHub avatar ranks after the Messenger and Google Messages pictures in the person's picture
  order (see [people.md](people.md#person-name-and-picture)).

### Matching

- **Strong, linking automatically** (an `email` key on the GitHub identity, so people.md's rule 1
  merges it with every identity and card that has that email: Gmail senders, contacts, address
  books):
  - the **public profile email**;
  - a **commit email GitHub linked to the login**: in the commits list, a commit whose top-level
    `author.login` is that login and whose `commit.author.email` is the email. GitHub links a
    commit only to the account the email is verified on. An email that appears only in the Git
    author text, with no linked login, is never used.
- **Never used**: any `noreply` address (`*@users.noreply.github.com` in both forms and the
  [system addresses](#github-addresses-are-not-people)), addresses on `localhost`, `.local` or other
  non-routable hosts, and any email that GitHub linked to two different logins (a shared address):
  it is a key of neither. Emails are never logged.
- **Suggestions only**, never linking automatically (see [people.md](people.md#suggestions)):
  similar names, as for every identity the user knows; and "Same X account on GitHub" (or
  LinkedIn, Instagram, Reddit) when the profile's Twitter username or a social account equals
  another identity's handle on that network. The company is shown on the profile but does not
  match anyone: contact cards' companies live only in Graph, which people grouping never reads.
- People.md's rule 3 (a unique full name equal to a contact card's links automatically) does not
  apply to identities the people pass imported: GitHub names are free text, and big organizations
  have namesakes.
- Merges follow people.md as ever: a split the user made is never re-merged, and manual merges win.

### Links between people

Repositories, teams and organizations link the people who share them, never the user, who is the
centre (see [graph.md](graph.md#edge-kinds) for the weights): `gh_review`, `gh_repo` (only in
repositories of at most 100 contributors), `gh_team`, `gh_org` and `gh_thread`. A repository or an
organization is never a node: Graph's nodes are only people. The user's own tie to a person is the
**Together** summary on their profile: "example-org/api · you 12 commits, Alice 34 · 2022–2025".

### People settings

GitHub accounts have a **People from GitHub** block in their account settings (see
[login-and-health.md](login-and-health.md#account-settings)):

- **Status**: the last finished pass, or the running step with its progress ("reviews 12 of 36"),
  the people found, and the requests used this hour out of the pass's allowance; "Waiting for
  Graph" while Graph or the source is off. A pass that waits says so, never looking idle: "Waiting
  for GitHub rate budget · next step in 7m", or "Waiting: the inbox's GitHub budget is low".
- **Details**, folded: the running pass's step summaries so far, what it waits for, and the last
  pass's summary and steps, in the words of the [pass log](#pass-log).
- **Sync people**: **Daily**, **Weekly** (default), **Monthly** or **Manual**, and **Sync now**,
  which starts a pass at once (still paced).
- **Include org members who never contributed with you**, off by default.
- **Organizations**, one switch per organization `GET /user/orgs` lists, **on by default**, with
  its member count when known, and "Needs read:org" or "Authorise single sign-on" (a 403 with
  `X-GitHub-SSO`) where that blocks it. **Forget** next to an organization turns it off and
  deletes what was learned from it at once: its repositories, members and teams, and the GitHub
  provenance they gave (identities with nothing else are deleted). Turning one off without Forget
  stops reading it, and the next finished pass drops it the same way.
- The Graph source's own **Forget what was learned from GitHub people** (Settings → Graph) deletes
  the pass's state and the provenance of every account, and starts again from nothing at the next
  pass.

### Schedule

- A full pass is due one interval after the last finished one (Daily, Weekly or Monthly), and runs
  whenever the account is connected, Graph and the source are on, and the [pacer](#pacing) has
  budget. **Manual** runs only on **Sync now**. A new account, or the source turned on, starts a
  pass at once, and so does a token that just gained `read:org` and `read:user`. After the core
  starts, the runner first waits 90 seconds, so a resumed or due pass never joins the startup
  burst of the bridges' database writes.
- **Sync now** while a pass is running asks for nothing more: the running pass serves it, and the
  log says so. A settings change never cancels a running pass; it continues with the new settings.
- The pass is incremental and resumable: every REST read is conditional (ETags; a `304` costs
  nothing), pull request lists stop at the last pass's cursor, profiles and commit emails are not
  read again within their interval, and the pass's progress is saved after every step in the
  account's source state, so a pass that pauses for budget or a restart continues where it stopped.

### Pass log

The pass logs at INFO what it does, in counts and endpoint kinds only: never a login, name, email,
repository or organization. Where entries must be correlated, a stable hashed ID stands in for the
name (the first 8 hex digits of a SHA-256).

- **Per pass:** its start with the trigger (`manual`, `scheduled`, `first_time`, `scope_change` or
  `retry`), the planned steps, and the budget available for REST and GraphQL (per hour, in the
  bucket, left in the window); its end with totals: requests, `304`s, people, new and updated
  people, links (pairs of people the state links, before Graph keeps its nodes), errors, the
  repositories still to retry, and the duration.
- **Per step** (repos, contributors, reviews, orgs, identities, profiles, matching, retry; orgs
  covers teams and members, profiles covers avatars, matching is the commit emails): its start and
  its end with items in and out, requests and `304`s, waits, counts by kind (contributors, pull
  requests, reviews, teams, members, avatars, emails, new, updated, removed), errors, and skips by
  reason: fork, organization off, too many contributors, bot, anonymous, 202 pending, 204 empty,
  404, 403, needs read:org, single sign-on, identicon, noreply email, unlinked email, shared email.
  A long step also logs its progress every 10 items or every minute.
- **Waits:** every pacing wait of 10 seconds or more, with the resource, the reason (the hourly
  tenth, or the window's tenth) and how much of it is used; shorter waits are summed in the step.
  A rate limit below a fifth of its hourly limit is logged once per window.
- **Errors:** every failed request with its HTTP status, its endpoint kind (`repo.contributors`,
  `org.members`, `graphql`) and the retry plan; a failed step or pass with its error class
  (`db_locked`, `ctx_canceled`, `http`, `network`, `decode` or `other`) and a short message that
  names no one ("status 502", "bad JSON repo.commits", "database is locked").
- **A busy database** (another writer, such as a bridge at startup, holding `most.db` past the busy
  timeout) is local and passing: each write of the pass is retried a few times within about 10
  seconds, a step that still fails continues from its saved place after 2 s, 5 s, 15 s, 30 s, 1 and
  2 minutes, and only then does the pass stop, to be tried again 2 minutes later rather than in an
  hour. The matching step saves its progress every 20 commit-email reads, in short transactions.
- **State changes:** a pass queued, already running, paused (with why) and continued, resumed after
  a restart, and settings changed during a running pass.
- The pass keeps the same summaries with its state, for the settings' **Details**.

### Pacing

The people pass uses at most a tenth of what GitHub allows, and never competes with the inbox:

- **Token buckets.** One for REST requests and one for GraphQL points, each refilled at 10% of the
  hourly limit GitHub reports in `X-RateLimit-Limit` for that resource: about 500 REST requests and
  500 GraphQL points an hour at GitHub's usual 5,000. Each holds at most 10 minutes' refill and
  starts with a quarter of that. A REST request takes one token, a GraphQL query one point per
  query (GitHub's cost for the pass's queries, which ask for at most 100 nodes per connection);
  a `304` gives its token back, since GitHub does not count it.
- **A tenth of what is left.** Within one rate-limit window (until `X-RateLimit-Reset`), the pass
  never uses more than 10% of the `X-RateLimit-Remaining` GitHub reported when the pass first saw
  that window, so other clients of the same account are never squeezed either.
- **The inbox first.** The notification poll is never paced and never waits for the pass beyond the
  one request in flight (requests of an account run one at a time). The pass pauses whenever the
  inbox's own rule stops thread fetches (fewer than 100 requests left) or the account is rate
  limited, and continues after the reset.
