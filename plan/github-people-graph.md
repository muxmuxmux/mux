# GitHub as a people-graph source (plan, 2026-11-25)

**Status (2026-11-25): decided and moved into the docs.** Matus decided the open questions, and the
decided design is now intended behavior in [github.md](../github.md#people-from-github) ("GitHub
addresses are not people", "New permissions", "People from GitHub"), [graph.md](../graph.md)
(source, edge kinds, nodes, the profile's GitHub block), [people.md](../people.md),
[login-and-health.md](../login-and-health.md), [directory.md](../directory.md),
[safety.md](../safety.md) and [networks.md](../networks.md). Where the decisions differ from this
plan, the docs win: repositories, organizations and apps are never identities (GitHub system email
addresses included, with a migration); forks are dropped entirely, with no fork-point compare;
organizations are on by default; same-organization links are medium strength (`gh_org`, 1 up to 8
members, damped by size, for organizations up to 1,000 members); `read:org` and `read:user` are
required, and an older token shows as needing new permissions while its inbox keeps working; commit
emails linked by GitHub auto-link; the pass is paced at a tenth of GitHub's limits with a
configurable schedule (weekly by default). This file stays as the research record.

Research and design in `plan/`, not the contract. Nothing here is intended behavior until it moves
into the root docs ([github.md](../github.md), [graph.md](../graph.md), [people.md](../people.md),
[directory.md](../directory.md), [safety.md](../safety.md), [views.md](../views.md),
[data-model.md](../data-model.md)). The [open questions](#14-open-questions) need Matus's decision
before any doc changes.

**What Matus asked for.** Get more from GitHub for the people graph. An organization has members,
and each repository has members and contributors. When the user and someone else contribute to the
same repository, that is a link. Find the other people in the user's organizations and match them to
identities that can merge. Watch the fork trap: a repository forked from elsewhere into one of the
user's organizations must not make every upstream contributor look like a colleague. Explore what
GitHub gives (people, profiles, pictures) and come back with a plan.

**How this was checked.** The root docs above, `deliverable/core/sources/github` on `main`
(`device.go`, `verify.go`, `teams.go`, `sync.go`, `types.go`), `deliverable/core/graph` (edges), and
GitHub's official REST and GraphQL documentation (links in [Sources](#sources)). The user's token
was not used and no GitHub API was called. Facts the docs do not state are marked **[unverified]**
and must be checked against a fake or a throwaway token before code depends on them. All examples
are fictional (`example-org`, `alice`, `bob`).

---

## 1. What exists today

- **Scopes.** Both sign-in methods ask for **`notifications` and `repo`** (`device.go`:
  `Scopes = "notifications repo"`; the token check in `verify.go` requires `notifications` and
  `repo` or `public_repo`). So Matus's belief is right: the token has `repo`, and not `read:org`,
  `read:user` or `user`.
- **People from GitHub** are only the authors of notification threads. Each is an identity
  `github/<login>` with a `github` key; `lookupEmails` reads `GET /users/{login}` at most weekly per
  login and adds the profile name and the **public** email as an `email` key, which already
  auto-merges with any contact or correspondent that has that address (people.md rule 1).
- **Not kept:** the avatar (`ghUser` has no `avatar_url`), company, location, bio, blog and social
  accounts. GitHub identities therefore always show initials.
- **Teams:** `GET /user/teams` (works with `repo`) lists the user's teams for the team-mention
  setting.
- **Directory:** none. directory.md says "GitHub logins are found only through threads".
- **Graph:** no GitHub edges. Edges are only between other people, never with the user (graph.md
  "Edge kinds"), and only for persons in the `engaged` or `card` tier (or with a Google Photos
  name).

That last point shapes the design: "the user and Alice both contributed to example-org/api" is not an
edge in the current model (the user is the centre, not a node). It becomes **evidence of a
relationship** (Alice's profile section, her eligibility for Graph and suggestions), and edges come
from **two other people** sharing a repository, team or review with each other.

## 2. What GitHub offers

### 2.1 Organizations

| What | Endpoint | Scope (classic token) | Notes |
|---|---|---|---|
| The user's orgs | `GET /user/orgs` | **`user` or `read:org`**; a token with only `repo` gets 403 | Lists only orgs "your authorization allows you to operate on" |
| The user's memberships | `GET /user/memberships/orgs?state=active` | not stated in the docs **[unverified]**, probably `read:org` | Includes the user's role (admin, member) and pending invites |
| Someone's public orgs | `GET /users/{u}/orgs` | none | "only lists public memberships, regardless of authentication" |
| Org members | `GET /orgs/{org}/members` (100 per page) | not stated **[unverified]**; concealed members need the caller to be a member, and likely `read:org` | "If the authenticated user is also a member of this organization then both concealed and public members will be returned"; `role=admin\|member` |
| Public members | `GET /orgs/{org}/public_members` | none | Members who chose to publicise membership |
| Teams in an org | `GET /orgs/{org}/teams` | `read:org` **[unverified]** | Only teams visible to the user; secret teams are visible only to owners and their members |
| The user's teams | `GET /user/teams` | `user`, `repo` or `read:org` | Already used |
| Team members | `GET /orgs/{org}/teams/{slug}/members` | `read:org` ("OAuth access tokens require the read:org scope") | Includes child teams' members (with an `inherited` flag); the team must be visible to the user |
| Outside collaborators | `GET /orgs/{org}/outside_collaborators` | not stated; probably org owners only **[unverified]** | Low value, see below |

Without `read:org`, `most` can still find the user's orgs indirectly: owners of the user's
repositories (`GET /user/repos?affiliation=organization_member`), the orgs of `GET /user/teams`, and
repository owners seen in notification threads; and it can read each org's **public** members.

### 2.2 Repositories

- **The user's repositories:** `GET /user/repos` with `affiliation=owner,collaborator,organization_member`
  (the default). Each repository carries `fork`, and `GET /repos/{o}/{r}` adds `parent` (the repo it
  was forked from) and `source` (the root of the fork network).
- **Repositories the user contributed to:** GraphQL `viewer.repositoriesContributedTo`
  ("repositories that the user recently contributed to"; filters `contributionTypes`,
  `includeUserRepositories`, `privacy`). "Recently" is not defined **[unverified]**, so it is a
  starting list only.
- **The full history:** GraphQL `viewer.contributionsCollection(from, to)` per year of
  `contributionYears`, with `commitContributionsByRepository(maxRepositories: 100)`,
  `pullRequestContributionsByRepository` and `pullRequestReviewContributionsByRepository`. Private
  and internal repositories are included "only with the optional read:user scope". GitHub's
  contribution rules apply: commits count only on the default branch, with an email linked to the
  account, and **"Commits made in a fork will not count toward your contributions"**. So this list
  never includes forks by construction, which is useful for the fork rule.

### 2.3 People in a repository

| Signal | How | Strength | Notes |
|---|---|---|---|
| **Contributors** | `GET /repos/{o}/{r}/contributors` (`anon=1` adds anonymous ones) | strong in small repos | Sorted by commit count; "may return information that is a few hours old"; "only the first 500 author email addresses in the repository link to GitHub users" (the rest appear only as anonymous). Counts are all-time, no dates. **On a fork it counts the shared history, so upstream authors appear** **[unverified]**, but it follows from forks sharing Git data with their network |
| **Commit authors with emails** | `GET /repos/{o}/{r}/commits?author=&since=` | strong for matching | `commit.author` is the Git name/email/date written in the commit (any text); the top-level `author` is the GitHub user GitHub linked by that email, or empty |
| **PR authors, reviewers, commenters** | GraphQL `repository.pullRequests(orderBy: UPDATED_AT)` with `author`, `reviews { author }`, `comments { author }` | strongest: real interaction | PRs, reviews and comments belong to the repo they were opened in; **they are never copied to forks** |
| **Collaborators** | `GET /repos/{o}/{r}/collaborators` | medium | Needs write, maintain or admin on the repo and `read:org` + `repo` scopes. Includes org owners and everyone with access through teams, so it is noisy in big orgs |
| **Stargazers, watchers** | `/stargazers`, `/subscribers` | too weak | Strangers who clicked a star. **Not used** |
| **Issue authors and commenters** | the notification threads `most` already stores | medium | Free: no new requests |

### 2.4 User profiles

`GET /users/{u}` returns `name`, `company`, `blog`, `location`, `email`, `hireable`, `bio`,
`twitter_username`, `avatar_url`, `created_at` and `updated_at`. The `email` is "the publicly visible
email address from your GitHub profile page", `null` when none is set, and seen only when
authenticated. `GET /users/{u}/social_accounts` returns `{provider, url}` pairs and "is accessible by
anyone". GraphQL `User` has the same fields (`email`, `avatarUrl(size)`, `company`, `location`,
`socialAccounts`), which lets one query fetch 50 to 100 profiles at once by aliasing `user(login:)`.
Private emails are never available and `most` never tries to find them.

### 2.5 Rate limits

- REST: 5,000 requests an hour per user. **A `304` to a conditional request (`If-None-Match` /
  `If-Modified-Since`) does not count**, when sent with the `Authorization` header.
- GraphQL: 5,000 points an hour per user. A query costs the number of connection requests it needs
  divided by 100, rounded, minimum 1; at most 500,000 nodes; `first`/`last` 1 to 100. GraphQL is a
  POST and has **no conditional requests**, so incremental sync uses `since` cursors instead.
- Secondary limits: at most 100 concurrent requests (REST and GraphQL together), 900 points a minute
  for REST and 2,000 for GraphQL, 90 s of CPU per 60 s. GitHub advises serial requests. `most`
  already makes one request at a time per account.

## 3. The fork rule

**The trap.** A fork shares the Git history of its network, so `/contributors` and the commit list
of `example-org/tool` (forked from `upstream-org/tool`) include every upstream author. Reading them
would make hundreds of strangers look like the user's colleagues in example-org. That is what Matus
saw.

**The rule.**

1. **A repository counts only through activity in it.** People are tied to the user through a
   repository only by commits, pull requests and reviews **in that repository**, never by being in
   the same organization as a fork.
2. **A non-fork repository** (`fork: false`, no `mirror_url`) counts with its full history.
3. **A fork** (`fork: true`) counts only when the user has activity in it **after the fork point**:
   at least one commit authored by the user's login there, or a pull request opened in the fork. And
   only that post-fork activity counts:
   - **The fork point** is the merge base of the fork's default branch and its parent's:
     `GET /repos/{fork}/compare/{parentOwner}:{parentBranch}...{forkOwner}:{forkBranch}` returns
     `merge_base_commit` and, in `commits` (chronological, 250 without paging, pages of 100 with
     `per_page`), the commits the fork has that the parent does not. Only their authors count. The
     cross-repository `basehead` form is documented as `USERNAME:BASE...USERNAME:HEAD`, and the doc
     contradicts itself on whether SHAs are accepted **[unverified]**; this must be tested.
   - **Pull requests and reviews in a fork** always count: they are never copied from upstream.
   - **`/contributors` is never read for a fork.**
   - **When the compare fails** (parent deleted or private, a 404, a history that diverged by
     thousands of commits), only the fork's own pull requests and reviews count.
4. **A fork with no activity by the user after the fork point is ignored entirely**, even when it
   lives in the user's org. A fork only others committed to (a colleague's experiment in the org) is
   ignored too; its people still come in through the org's non-fork repositories if they work there.
5. **The parent counts on its own merits.** When the user's fork led to merged pull requests
   upstream, the parent appears in `contributionsCollection` (pull request contributions) and is
   handled by rules 2 and 6 like any repository.
6. **Big repositories give no co-contributor links.** In a repository with more than **100**
   qualifying contributors (kubernetes, a big monorepo), being a contributor says nothing about
   knowing each other. Only direct interaction counts there: a review of each other's pull request,
   or writing in the same pull request. This also guards against histories imported without the fork
   flag (a mirror pushed by hand, a "detached" fork), which `most` cannot detect.
7. **Bots never count**: logins ending in `[bot]`, `type: "Bot"`, and anonymous contributors
   (`anon=1` entries without a login). They are skipped before counting `n`.

**A co-contributor** of the user is someone with at least one qualifying commit or pull request in a
repository where the user also has one, under rules 2 to 6. Two other people are co-contributors of
each other under the same rules, in the repositories `most` reads.

## 4. What `most` reads, and how

One **GitHub people pass** per GitHub account, in the GitHub source (`sources/github`), weekly.

1. **Repositories:** `contributionsCollection` per contribution year (1 GraphQL point each, plus
   `repositoriesContributedTo`), then `GET /repos/{o}/{r}` for each repository found and for the
   user's own repositories (`GET /user/repos`), to learn `fork`, `parent` and size. Repositories in an
   org the user turned off are dropped here (see [Settings](#10-settings)).
2. **Per repository** that passes the fork rule:
   - non-fork: `/contributors` (100 per page, at most 2 pages; more than 100 means "big", rule 6);
   - fork: the compare described in rule 3;
   - pull requests through GraphQL, newest-updated first, stopping at the last pass's cursor: author,
     state, merged time, reviews (author, state), and comment authors. A small repository (≤ 100
     contributors) reads all its pull requests from the last 3 years; a big one only those involving
     the user (`involves:@me`, GraphQL `search`).
3. **Orgs** the user turned on (needs `read:org`, see [Scopes](#8-scopes)): members, the user's teams
   and their members.
4. **Profiles** of every login found, batched through GraphQL (`user(login:)` aliases, 50 per query):
   name, public email, avatar URL, company, location, blog, bio, Twitter username, social accounts,
   created at. At most once a week per login; the existing `lookupEmails` becomes this batch.
5. **Commit emails** (phase 4 only): for co-contributors in small repositories,
   `GET /repos/{o}/{r}/commits?author=<login>&per_page=100` (one page), keeping only emails whose
   commit GitHub linked to that login (top-level `author.login` equal to it), see
   [Matching](#6-identity-matching-and-merge-suggestions).

Where it is stored:

- **Identities** go to the main store as today (`github/<login>`, keys `github` and `email`), with
  new `directory` provenance on the GitHub account and a relation: `collaborator` (co-contributor or
  reviewer), `team` (same team), `org_member` (same org only). directory.md gets a GitHub row. Avatar
  URLs are kept on the identity, so pictures work with Graph off.
- **Evidence** (per repository: the user's and the person's commit and pull request counts, the
  first and last dates when known, reviews in each direction, team memberships, org memberships) is
  handed to Graph as observations in `graph.db`, the way contact sources hand Graph their extra card
  fields. With Graph off or paused the core discards it, and no evidence-only request is made (steps
  2 and 3 are skipped; step 1 runs only for identities, step 4 for profiles).
- **Profile fields** become Graph claims, all `observed`, trusted below phone cards and the user's
  own word: `works_at` from `company` (an `@example-org` company that is an org login becomes that
  org's entity), `lives_in` from `location` matched to the gazetteer (unmatched text is kept for
  display only), `website` from `blog`, `social_account` from social accounts, and `on_github_since`
  from `created_at`.

## 5. Links and weights

New edge kinds in graph.md's table, alongside `group` (1 for a group of 3, falling as
2 ÷ log₂ n), `thread` (0.5 per email, at most 3) and `org` (1.5):

| Kind | From | Weight |
|---|---|---|
| `gh_review` | One reviewed the other's pull request (an approve, request changes or comment review), in either direction | 0.5 per pull request, at most 3 |
| `gh_repo` | Both are co-contributors (section 3) in the same repository, with n qualifying contributors (n ≤ 100) | 2 ÷ log₂(n + 1) per repository, at most 1.5 each (n = 3 gives 1, n = 15 gives 0.5, n = 100 gives 0.3), at most 3 summed |
| `gh_team` | Both are in the same team of n members (2 ≤ n ≤ 50), direct or inherited | 2 ÷ log₂(max(n, 4)) (1 up to 4 people, 0.5 at 16, 0.35 at 50), at most 1.5 summed |
| `gh_thread` | Both wrote in the same issue or pull request thread that `most` already holds (at most 10 writers) | 0.25 per thread, at most 1.5 |
| `gh_org` | Both are members of the same org of at most 300 members, **and only while "Include org members who never co-contributed" is on** | 0.2, once per org |

- A `gh_repo` link whose two people's known activity in the repository is more than 3 years apart
  counts half (only where dates are known: pull requests, compare commits, commit lists; not plain
  `/contributors` counts).
- Evidence per edge, for "How they're connected": "Both contributed to example-org/api", "Bob
  reviewed 4 of Alice's pull requests", "Both in @example-org/platform", "Both wrote in
  example-org/api#212", "Both in example-org".
- **The user's own tie** to a person is not an edge. It is a per-person **collaboration** summary on
  their profile (section 9), a relation that makes them a known person (section 6), and it ranks them
  among the user's GitHub people. Its strength uses the same weights as above, as if the user were a
  node.

**Who becomes a node.** Today only `engaged` and `card` persons (and named Google Photos faces) are
Graph nodes. GitHub people the user never messaged are `directory` tier. Proposed: a person with a
`collaborator` or `team` relation (from a small repository, a review either way, or a team of at most
50) also counts, as Google Photos names do. People known only as `org_member` never become nodes on
their own; they only add `gh_org` weight between people who already are. (Open question 3.)

## 6. Identity matching and merge suggestions

**Strong, auto-link** (an `email` key on the GitHub identity, so the existing people.md rule 1
merges it with any identity or card that has that email):

- **The public profile email**, as today.
- **A commit email that GitHub linked to that login**, from the commits list: the top-level
  `author.login` equals the login and `commit.author.email` is the email. GitHub links a commit only
  to an account that has the email "connected" to it, so it is the account's own address. An email
  that is only in `commit.author` with no linked login is never used: anyone can write any email in a
  commit.
- **Excluded always:** `*@users.noreply.github.com` (both `ID+login@` and the older `login@` forms),
  `noreply@github.com`, addresses on `localhost` or `.local` domains and similar non-routable hosts,
  and any email seen linked to two different logins (a shared or reused address).
- Merges follow people.md as ever: a split the user made is never re-merged; manual merges win.

**Weak, suggestions only** (never an auto-merge; shown on the suggestion card with the reason in
words, and only between people the user knows, people.md "Only people the user knows"):

- **Name with context:** the GitHub profile name matches another identity's name by the existing
  word rule **and** the company or location agrees with that person's card (company equal after
  dropping a leading `@` and legal suffixes; location matched to the same gazetteer city). Reason:
  "Similar names, both at Example Inc" or "Similar names, both in Lisbon".
- **Social accounts:** a social account URL or `twitter_username` that equals another identity's
  handle on that network (an X identity `x:alice_example`, a LinkedIn identity whose profile URL is
  `linkedin.com/in/alice-example`). Reason: "Same X account on GitHub". Proposed as a suggestion,
  not an auto-link, because the URL is self-reported text.
- **Name alone** against a contact card stays a plain suggestion ("Similar names"). people.md rule 3
  (a unique full name equal to a card links automatically) would apply to GitHub identities as "chat
  identities"; for directory GitHub identities it should not, since GitHub names are free text and
  colleagues in big orgs share names (open question 4).

**Relation for suggestions.** `collaborator` and `team` are added to people.md's list of
relationships that make a person known; `org_member` is not, like Slack workspace members.

## 7. Avatars as pictures

- `avatar_url` (`https://avatars.githubusercontent.com/u/<id>?v=4`) is stored on the identity and
  fetched only when the identity is first shown, as directory avatars are, at about 2× the display
  size with the `s=` size parameter **[unverified for this host; `avatarUrl(size:)` is documented in
  GraphQL]**, into the blob store, and re-fetched only when the URL's `v=` changes.
- **Default identicons are skipped.** A user with no uploaded picture gets a generated identicon,
  which is worse than initials. GitHub documents no flag for it **[unverified]**; the core recognises
  one after download (a symmetric 5×5 grid of one colour on a light background) and treats the
  identity as having no picture.
- **Priority** in people.md's list: after Messenger and Google Messages, before email sender logos.
  A card photo or a chat network's picture always wins; a GitHub avatar is often a logo or cartoon.
- Host contacted: `avatars.githubusercontent.com`, listed in the source registry.

## 8. Scopes

| Feature | Needs | With today's `notifications repo` |
|---|---|---|
| Repos, contributors, commits, pull requests, reviews (public and private) | `repo` (or `public_repo` for public only) | yes |
| Private contributions in `contributionsCollection` | `read:user` | no: private repositories are missing from the contribution list, but `/user/repos` still lists the user's own and collaborator ones |
| The user's orgs (`/user/orgs`) | `user` or `read:org` | no (403); orgs are found indirectly (section 2.1) |
| Concealed org members, team members, org teams | `read:org` **[unverified for members]** | public members only; the user's own teams via `/user/teams` |
| Repository collaborators | `repo` + `read:org`, and write access | no |
| Profiles, social accounts | none | yes |

Proposal: ask for **`read:org`** and **`read:user`** in addition, both read-only. A classic token's
scopes can be edited on GitHub without a new token, which github.md's login step already explains;
the device flow's `Scopes` becomes `notifications repo read:org read:user` and needs one new sign-in.
Without them the pass degrades as in the table and the settings say what is missing. Orgs with SAML
single sign-on answer 403 with `X-GitHub-SSO` until the token is authorised for them; the org's row
in settings shows that, with GitHub's link.

## 9. In the app

**Graph page and profile Connections:** GitHub links are ordinary edges, coloured by circle like the
rest; an org or team often becomes a circle, named after it ("example-org" or "@example-org/platform")
when it links most of the circle's members (graph.md's circle naming gains this rule after group
chats).

**A GitHub section on the contact profile** (with Graph on, for any person with a GitHub identity):

- **alice** · Alice Example, linking to her profile in the browser after confirming, as links do.
- **Together:** one row per shared repository, most activity first, at most 5 with **See all**:
  "example-org/api · you 12 commits, Alice 34 · 2022–2025", "example-org/web · 3 pull requests each".
- **Reviews:** "Reviewed 5 of your pull requests · you reviewed 3 of hers".
- **Teams and orgs:** "Both in @example-org/platform", "Member of example-org".
- **Profile:** bio, company, location, blog and social accounts, each sourced "GitHub profile" with
  Why do I see this?. Company and location also feed About's work and city rows (below cards and
  stated facts).
- With Graph off, the identity row on the profile still shows the login, avatar and provenance
  ("Co-contributor on GitHub").

**How they're connected** (between two people) gets the edge evidence of section 5.

## 10. Settings

Settings → Graph → **GitHub people** (one block per GitHub account; a source in the registry, hosts
`api.github.com` and `avatars.githubusercontent.com`):

- **Main switch**, on by default with Graph (the pass reads only what the token already sees).
- **Organizations**, one switch per org found, plus **Your own repositories**. Each new org is
  **off until the user turns it on** (opt-in per org, as Matus asked); the list shows its member count
  when known, and "Needs read:org" or "Authorise single sign-on" where that blocks it. Turning an org
  off forgets what was learned from it: its evidence, and the `directory` provenance it gave
  (identities with no other provenance, conversation or item are removed, per directory.md).
- **Include org members who never contributed with you**, off by default: adds `gh_org` links and
  `org_member` identities for every member of the orgs that are on.
- **Use commit emails to match people**, on by default (phase 4).
- **Forget what was learned from GitHub people**, as every source has.

## 11. Sync schedule and cost

**Weekly** per account, spread over the week (the first pass an hour after the setting is turned on),
serial, with a one second pause between requests, and only while the account is healthy. It never
competes with the inbox: it stops at 1,000 remaining REST requests or GraphQL points (the inbox
already stops thread fetches at 100), and on any rate-limit answer it stops until GitHub's stated
time, as the inbox does. An org just turned on gets a pass for that org at once.

**Estimate**, a typical user: 30 repositories with activity, 5 orgs on, 20 teams, 500 people found.

| Step | First pass | Weekly after |
|---|---|---|
| Contribution years (10) + contributed repos | ~12 GraphQL points | ~2 (current year only) |
| `/user/repos`, `/repos/{o}/{r}` × 30 | ~32 REST | mostly 304 (free) |
| Contributors × ~25 non-forks (1–2 pages) | ~40 REST | mostly 304 |
| Compare × ~5 forks (1–3 pages) | ~10 REST | mostly 304 |
| Pull requests with reviews and comment authors (≈ 1 point per 100 PRs; a few hundred PRs per repo over 3 years) | ~100 GraphQL points | ~10 (since the cursor) |
| Org members (5 orgs, up to 500 members) | ~10 REST | mostly 304 |
| Teams and team members (20) | ~22 REST | mostly 304 |
| Profiles, 500 logins, 50 per query | ~10–20 GraphQL points | ~2 (new and week-old logins only) |
| Commit emails (phase 4), ~200 co-contributors | ~200 REST | new co-contributors only |
| Avatars | 0 API (separate host, fetched when shown) | 0 |
| **Total** | **~320 REST, ~140 GraphQL points** | **a few dozen** |

That is under 10% of one hour's budget for the first pass and well under 1% weekly. Big-repo searches
(`involves:@me`) add about one point each. The pass's counts are logged per step (requests, 304s,
people), never logins or names.

## 12. Privacy

- Only what the user's token can already see: the user's own repositories, repositories they
  contributed to, and orgs they belong to and turned on. Never stargazers, followers of strangers, or
  repositories the user has no tie to.
- No private email is ever looked for. Emails come from the public profile or commits GitHub linked
  to the login; noreply addresses are dropped. Emails are used to match, and shown only in the
  profile's identity row, never in logs.
- Everything is on the device: identities in `most.db`, evidence and claims in `graph.db`. Nothing is
  posted, starred, followed or watched; the pass only reads. Forgetting a source or an org deletes
  what it gave; Hide from Graph covers a person.
- Work accounts: a work GitHub account's orgs show only in that account's block, and each is opt-in,
  so colleagues are never added without a tap.

## 13. Phased steps

1. **Richer profiles for people already known** (no new scope, nearly no new requests): store
   `avatar_url`, company, location, blog, bio, Twitter and social accounts in the existing weekly
   profile lookup (batched through GraphQL); GitHub avatars as pictures with identicon skipping;
   `gh_thread` edges from threads already stored; the profile's GitHub section with profile rows.
2. **Repositories and co-contributors** (`repo` only): contribution years, the fork rule with the
   compare, contributors and pull request reviews, `collaborator` directory identities, `gh_repo` and
   `gh_review` edges, the "Together" and "Reviews" rows, the settings block with **Your own
   repositories** and per-org switches for orgs found indirectly.
3. **Orgs and teams** (`read:org`, `read:user`): the scope upgrade in the login step and settings,
   org members and teams, `gh_team` and optional `gh_org` edges, private contributions.
4. **Matching**: commit emails as keys, name-with-context and social-account suggestions, the
   `collaborator`/`team` relations in the suggestion rules.

Each phase first updates the root docs (github.md, graph.md, people.md, directory.md, safety.md,
views.md, data-model.md, and networks.md's audit: GitHub's Directory column becomes Y), then the code,
with a fake GitHub server in `githubtest` covering: a fork in an org with 300 upstream authors and one
post-fork commit by the user (only that commit's authors count), a fork with no user activity
(ignored), a big repository (reviews only), noreply and shared commit emails (not keys), a 403 without
`read:org`, and a pass that answers 304 everywhere (no new requests counted).

Before phase 2: verify the **[unverified]** items against a fake built from GitHub's documented
responses and one manual check by Matus with his own token if he wants (cross-repo compare form,
`/contributors` on a fork, scopes for `/user/memberships/orgs` and `/orgs/{org}/members`).

## 14. Open questions

1. **Scopes.** Add `read:org` and `read:user` to the token (an edit on GitHub, or one new device-flow
   sign-in)? Without them, orgs come only from indirect signals and public members, and private
   contributions are missing.
2. **Org default.** Every org off until turned on (proposed), or on by default for orgs of at most,
   say, 50 members?
3. **Nodes.** Should GitHub co-contributors and teammates the user never messaged become Graph nodes
   (proposed, like named Google Photos faces), or should only people already `engaged` or `card`
   get GitHub links?
4. **Matching strength.** Commit emails linked by GitHub as auto-merge keys (proposed), or
   suggestions only? And should people.md rule 3 (unique full name equals a card) apply to GitHub
   directory identities (proposed: no)?
5. **Time.** Count all years, or only the last N (say 5)? Is halving links between people active
   more than 3 years apart right?
6. **Thresholds.** 100 contributors for "big", 50 for teams, 300 for orgs with the member setting.
7. **Picture priority.** GitHub avatars after Messenger and Google Messages, before sender logos?
8. **Forks.** Is "only after the fork point, and only if the user is active there" the rule Matus
   wants, including ignoring a fork only colleagues committed to?

## Sources

- Orgs: <https://docs.github.com/en/rest/orgs/orgs?apiVersion=2022-11-28#list-organizations-for-the-authenticated-user>
- Org members and memberships: <https://docs.github.com/en/rest/orgs/members?apiVersion=2022-11-28>
- Outside collaborators: <https://docs.github.com/en/rest/orgs/outside-collaborators?apiVersion=2022-11-28>
- Teams: <https://docs.github.com/en/rest/teams/teams?apiVersion=2022-11-28>, team members:
  <https://docs.github.com/en/rest/teams/members?apiVersion=2022-11-28>
- Repositories, contributors, forks (`parent`, `source`):
  <https://docs.github.com/en/rest/repos/repos?apiVersion=2022-11-28>
- Collaborators: <https://docs.github.com/en/rest/collaborators/collaborators?apiVersion=2022-11-28>
- Commits and compare: <https://docs.github.com/en/rest/commits/commits?apiVersion=2022-11-28>
- Pull request reviews: <https://docs.github.com/en/rest/pulls/reviews?apiVersion=2022-11-28>
- Users: <https://docs.github.com/en/rest/users/users?apiVersion=2022-11-28>, social accounts:
  <https://docs.github.com/en/rest/users/social-accounts?apiVersion=2022-11-28>
- GraphQL `User` and `ContributionsCollection`: <https://docs.github.com/en/graphql/reference/users>
- GraphQL limits: <https://docs.github.com/en/graphql/overview/rate-limits-and-query-limits-for-the-graphql-api>
- REST limits: <https://docs.github.com/en/rest/using-the-rest-api/rate-limits-for-the-rest-api?apiVersion=2022-11-28>,
  conditional requests: <https://docs.github.com/en/rest/using-the-rest-api/best-practices-for-using-the-rest-api?apiVersion=2022-11-28>
- Scopes: <https://docs.github.com/en/apps/oauth-apps/building-oauth-apps/scopes-for-oauth-apps>
- Forks share a network: <https://docs.github.com/en/pull-requests/collaborating-with-pull-requests/working-with-forks/about-forks>
- What counts as a contribution (forks excluded):
  <https://docs.github.com/en/account-and-profile/reference/why-are-my-contributions-not-showing-up-on-my-profile>
- Noreply addresses: <https://docs.github.com/en/account-and-profile/reference/email-addresses-reference>
- Commit email attribution:
  <https://docs.github.com/en/account-and-profile/how-tos/email-preferences/setting-your-commit-email-address>
