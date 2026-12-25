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

Mux archives carry GitHub account descriptors without tokens or OAuth client credentials.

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
  conversation of kind `thread`. A conversation's native ID is
  `github:<login>/<owner>/<repo>/<issue|pull|discussion>/<number>`, lowercased, so the same issue
  seen from two accounts is two conversations, one per account. Check suites, security alerts and
  releases go to the repository's own conversation (see [Repository events](#repository-events)).
  Other subjects (commits, and repository invitations, which the invitations pass covers) are
  skipped.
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

## Repository events

Notifications about a repository rather than one issue, pull request or discussion arrive in the
same inbox poll. Each repository has one conversation per account for them, of kind `thread` and
classified as a standalone thread like the others. Its native ID is
`github:<login>/<owner>/<repo>/repo`, lowercased, and its title is "owner/repo". It is created only
when its first item arrives, and it counts as that repository's conversation for
[Repositories](#repositories), profile members and the hub's repository filter.

- **Items.** Each notification becomes one item of kind `github`, with no author and a link to
  GitHub. A notification GitHub updates later (a check suite that fails again) adds a new item for
  the new `updated_at`; an unchanged one adds nothing. The app shows each as a card with a **CI
  failed**, **Security alert** or **Release** chip, the body, and **Open on GitHub**. The item's
  type and body:

  | Subject | Item type | Body | Link |
  |---|---|---|---|
  | `CheckSuite` that failed | `ci_failed` | "CI failed: " + the notification's title, with the branch when known | the repository's Actions page |
  | `RepositoryVulnerabilityAlert`, `RepositoryDependabotAlertsThread`, `RepositoryAdvisory` | `security_alert` | "Security alert: " + the title | the repository's security page |
  | `Release` | `release` | "Released " + the release name, else its tag, else the title | the release's page |

- **Detail reads.** A check suite and a release each take one conditional read (ETag) of the
  notification's subject URL, once per new `updated_at`: the check suite for its conclusion and
  branch, the release for its name, tag and page. When the read fails or the subject has no URL,
  the item still shows from the notification's title. Security alerts take no extra read.
- **Which check suites count.** A check suite is a failure when its conclusion is `failure`,
  `timed_out`, `startup_failure` or `action_required`. Without a conclusion, a title saying the run
  failed or timed out counts. A successful, cancelled, skipped or neutral check suite adds no item
  and makes no conversation.
- **Notifications.** Only a new check suite failure from an unread notification notifies, under
  the usual rules and only once the account's first sync is done. Security alerts and releases
  arrive silently.
- **Read and done.** The conversation's unread count is the number of its notifications with an
  item that are unread on GitHub. Opening it marks each of them read on GitHub
  (`PATCH /notifications/threads/{id}`). **Done** marks each of them done
  (`DELETE /notifications/threads/{id}`) and archives the conversation, which comes back with the
  next new item. A notification marked done elsewhere is treated as done at the next full
  reconciliation, and the conversation is archived once all of its notifications are done.
  Notifications older than the first sync window that are read or done are forgotten.
- **Actions.** **Done** and **Open in browser** work as above. **Unsubscribe**, **Refresh**,
  **Reply** and **React** are not available in a repository conversation; `mux` writes nothing
  else to GitHub for it.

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
  for every organisation whose repositories have appeared, never the user's own login. When GitHub
  cannot be reached, is limiting requests or answers `5xx`, the settings show the teams read last
  and the rules stay as they are; the list is read again the next time it is wanted.
- Each change of a rule, and a team list GitHub refuses, is logged at INFO with the organisation and
  team or the HTTP status, never message text.

## Actions

Each action runs only on the user's tap. `mux` never comments, reacts, closes, merges, approves or
marks anything on its own.

| Action | Where | On GitHub |
|---|---|---|
| **Reply** | the composer | posts an issue comment (`POST /repos/{o}/{r}/issues/{n}/comments`), or a discussion comment through GraphQL. Replying to one item quotes its first lines as a markdown quote (`> @author wrote:`) above the text |
| **React** | an item's long-press menu | adds one of GitHub's eight reactions (+1, −1, laugh, confused, heart, hooray, rocket, eyes) to that comment, review comment or opening post. Tapping the user's own reaction again removes it, also when it was already removed on GitHub |
| **Mark read** | opening the thread | marks the notification read |
| **Done** | the thread's menu | marks the notification done and archives the thread |
| **Unsubscribe** | the thread's menu | ignores the thread (`PUT /notifications/threads/{id}/subscription` with `ignored: true`) and marks it done; a later mention subscribes the user again, as on GitHub |
| **Open in browser** | the thread's menu and each item's menu | opens the thread's or item's `html_url` in the system browser |
| **Refresh** | the thread's menu | fetches the thread now |

- Writes are spaced at least one second apart per account, as GitHub asks of content-creating
  requests.
- Sending in an existing, resolved thread saves the final comment text, including its markdown
  quote, in that thread before attempting the post. If the thread or reply target cannot be
  resolved, or the comment cannot be saved, the composer retains the text.
- A saved comment shows **Failed** when the account cannot submit it or GitHub definitively rejects
  it. It shows **Unconfirmed** when the request may have posted but there is no confirmed comment
  ID, including when mux restarts during the attempt. Mux does not schedule or automatically
  replay these comments.
- A definite failure offers **Retry** from the original profile and GitHub account. The original
  owner, repository, thread type, number, discussion node ID and rendered Markdown are saved
  before posting. Retry uses that saved submission and updates the same comment item.
- When GitHub supplies the exact comment ID, mux updates the saved item in place. Sync uses that
  ID to update the same item. An identical author, text or timestamp does not identify a comment.

### Follow

A person's profile offers **Follow** for their GitHub login (see
[people.md](people.md#connect-and-add)) only on a signed-in account whose token GitHub lists with
`user` or `user:follow` in `X-OAuth-Scopes`; `mux` never asks for that scope itself, so on other
accounts the profile offers **Open on GitHub**. Follow is one `PUT /user/following/{login}` on the
user's confirmed tap, paced like the other writes and logged in the person's history. **Following**
shows mux's own last confirmed follow. Opening the contact profile can refresh public fields for the
exact login when the connected account participated in a shared discussion in the active profile.
This uses that account's existing lookup budget and cooldown.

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

  **Reactions** shows those counts and your own recorded reactions. The synchronized GitHub
  data supplies totals for the other reactions.
- Every read is conditional: `If-Modified-Since` for the inbox and `If-None-Match` (ETag) for
  threads, so unchanged answers are `304` and free.
- Requests of one account run one at a time, never in parallel.
- Each response's `X-RateLimit-Remaining` and `X-RateLimit-Reset` are kept. Below 100 remaining, only
  the inbox is polled and thread fetches wait for the reset.
- A `403` or `429` that is a rate limit stops the account's requests until the stated time:
  `Retry-After` when present, else `X-RateLimit-Reset` when `X-RateLimit-Remaining` is 0, else one
  minute, doubling on each repeat up to one hour. The account shows "Rate limited until 14:05" in
  amber and recovers by itself.
- When the inbox request itself gets a `5xx` answer or a network error, the next automatic poll waits
  at least one minute, doubling on each repeat up to one hour, until the inbox answers. The app
  coming on screen, the device waking and **Sync now** still poll at once, within `X-Poll-Interval`.
  A single thread that fails is read again at the next poll and holds nothing else back.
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

Mux finds shared GitHub participants in issue and pull request history synced for each account. A
thread qualifies when the account's authenticated user authored its opening, posted a comment, or
submitted a review. Other human authors and published reviewers in that same thread qualify as
contacts. Author, review and comment evidence comes from the saved provider item and its exact
account. Repository activity, team membership, review requests, notification reasons, mentions,
watching and reactions alone do not establish participation. GitHub Discussions remain Inbox
threads and are outside this contact rule.

### What it reads

- The people pass uses existing Inbox issue and pull request history, including archived threads.
  It also considers new activity as the Inbox saves it. A source covers the history the account
  has actually synced. The pass does no repository, member, contributor or commit enumeration.
- Existing profile and avatar reads are limited to verified participants, paced independently of
  Inbox notifications. Omitted or unavailable history supplies no new participation proof.

### Who becomes an identity

Mux retains the identities of historical thread authors so the Inbox can display them. People who
share an issue or pull request with the account's authenticated user have `directory` provenance
with the `discussion` relation for that account. Bots and apps are outside this rule. Older
repository, team and member observations remain available as search and source evidence. Graph and
Map admit verified participants and contacts known through an independent source. Historical
messages, explicit saved contacts, identity decisions and other accounts' evidence are preserved.

### Profiles and pictures

- The profile's name fills the identity's name when GitHub has one; otherwise the login is the name.
- The company, location, website, bio, Twitter username and social accounts are kept on the
  identity and shown in the profile's GitHub section (see [graph.md](graph.md#github)).
- **Pronouns** from the people pass's profile read become a `profile.pronouns` fact for that
  account and show as the contact's Pronouns detail. An empty answer clears it.
- **User status.** The people pass's profile read also asks for the user's status: emoji, message,
  limited availability and expiry. It becomes the person's GitHub status for that account: the
  emoji and message, such as "🌴 On vacation", followed by " · Busy" when the user marked limited
  availability (just "Busy" with no message). The emoji is shown as the character GitHub renders,
  or as its `:shortcode:` for a custom emoji. The status keeps GitHub's update time and expires at
  GitHub's `expiresAt`, never when there is none. A profile read with no status clears it. It
  shows as the contact's Status detail while unexpired and in the statuses strip (see
  [graph.md](graph.md#stories-and-statuses)). Because the profile is read at the people pass's
  refresh interval, a status cleared on GitHub without an expiry stays until the next read of that
  profile. Nothing is sent back and nobody is told it was seen.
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
  - the **public profile email**, when an existing scoped profile lookup supplies it. Existing
    observed commit email evidence stays attached to its source.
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

An issue or pull request that the user took part in links its authors and reviewers (`gh_thread`).
A repository is context for the link and never a person node. The profile's **Together** list
summarizes the shared items by repository.

### People settings

**People from GitHub** shows the schedule, recent pass status and **Sync now**. A pass reconciles
saved thread participation and refreshes eligible profile fields inside the existing rate budget.
**Daily**, **Weekly** (default), **Monthly** and **Manual** control profile refresh. Graph and its
GitHub people source must be on for the pass to run. GitHub team notification preferences apply to
the Inbox independently.

### Schedule

The first pass starts after the existing startup delay. Later passes run at the chosen interval or
when requested. **Sync now** during a running pass lets that pass finish. Membership is derived from
saved thread activity and stays available through pauses. Profile refresh resumes at its saved
progress on local failures or exhausted provider budget.

### Pass log

The pass logs the trigger, local reconciliation and profile refresh progress, and counts of
requests, waits and error classes. It keeps those summaries for the account's Details panel.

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
