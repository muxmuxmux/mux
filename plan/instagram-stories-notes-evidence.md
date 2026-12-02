# Instagram Stories and Notes evidence

Based on signed mux main `31bd71b41b35a432e40b61f7ee9bd86085e161fa` and
mautrix-meta v0.2611.0 at `16f0987cee69791c0da6ccb4387b34a1a954a540`.

| Feature | Status | Evidence and remaining gate |
| --- | --- | --- |
| Personal Stories feed | Blocked | The pinned Instagram client can fetch media for known reel IDs. A browser-extension implementation calls the web reels tray, but the current tray contract and compatibility with the already-linked mux login remain unverified. |
| Notes feed | Blocked | Meta documents Notes in the inbox and their 24-hour lifetime. The pinned connector exposes no Notes collection, and the current Instagram web request and response have not been established. |
| Story seen | Blocked | Published browser instrumentation identifies the story seen operation. Its current request, acknowledgement, and account-specific applicability remain unverified. |

[Pinned instameow FetchReel](https://github.com/mautrix/meta/blob/16f0987cee69791c0da6ccb4387b34a1a954a540/pkg/instameow/misc.go)
uses its existing authenticated web transport and posts reel IDs to
`/api/v1/feed/reels_media/`. [Pinned response models](https://github.com/mautrix/meta/blob/16f0987cee69791c0da6ccb4387b34a1a954a540/pkg/messagix/responses/reel.go)
include reel-level seen and expiry, per-item expiry, and media models. This
proves a targeted retrieval seam at source level. Existing DM story handling
stays in its conversation.

[Browser instrumentation source](https://github.com/Chocapikk/instagram-story-research/blob/master/extension/background.js)
observes the web gallery query and names `PolarisStoriesV3SeenMutation`. Its
own GET to `/api/v1/feed/reels_tray/` is a discovery candidate. This source
does not establish that the current web client itself uses that GET or that
the current linked bridge session can use it. [Meta's Notes announcement](https://about.fb.com/news/2022/12/sharing-features-on-instagram-Notes-group-profiles-and-more/)
describes provider-selected audiences and expiry, without a request contract.

When a sanitized current web capture establishes the contract, use the exact
linked Instagram client and the existing story viewer. Start with bounded
user-initiated tray refresh and fetch known reel media on demand. Keep
provider item IDs, item expiry, and seen state scoped to that login. Stop on
authentication failures, challenges or rate limits. Gate any provider receipt
through the Core receipt policy, including global and story Incognito, and
require acknowledgement before showing it as sent. Notes should preserve the
inbox audience selected by Instagram and the provider expiry. Keep posting
and the Instagram posts feed outside this integration.

No clone of the shared muxmuxmux/meta fork was available through GitHub when
checked. Coordinate fork ownership and a common pin before implementing.
Evidence is source-only. No account traffic, device work, or schema changes
were needed for this checkpoint.

## Connector implementation checkpoint

The coordinator accepted maintained client source for the request contract.
[Instaloader at 1edcfb49](https://github.com/instaloader/instaloader/blob/1edcfb49130506d222d53ea283ae94334f99252c/instaloader/instaloader.py#L806)
discovers followee IDs through GraphQL in this revision.
The browser instrumentation above supplies the web REST tray contract.
[Instagrapi at bef710f3](https://github.com/subzeroid/instagrapi/blob/bef710f30c23812c964c0f6786660881f00670b7/instagrapi/mixins/note.py#L117)
uses a private GraphQL inbox tray query for Notes. This revision provides no
evidence that the Notes request accepts the bridge's web cookies.
Its [seen implementation](https://github.com/subzeroid/instagrapi/blob/bef710f30c23812c964c0f6786660881f00670b7/instagrapi/mixins/media.py#L1522)
uses a mobile request profile. Keep provider receipts disabled until the web
request can be verified.


## Integrated reader

The request contracts come from maintained open-source clients and have yet to
be verified live with the linked mux login. The tray uses the web REST read
described above. [Instagrapi's pinned tray implementation](https://github.com/subzeroid/instagrapi/blob/bef710f30c23812c964c0f6786660881f00670b7/instagrapi/mixins/auth.py#L393)
also documents the same route with a mobile profile.
[Instaloader's pinned story structures](https://github.com/instaloader/instaloader/blob/1edcfb49130506d222d53ea283ae94334f99252c/instaloader/structures.py#L1988)
document the single reel GET and its response map. Mux uses its existing web
cookies with the same Instagram host family and makes one bounded request.
The [pinned Notes transport](https://github.com/subzeroid/instagrapi/blob/bef710f30c23812c964c0f6786660881f00670b7/instagrapi/mixins/graphql.py#L440)
documents the inbox tray query. Mux accepts only a successful Notes payload
from its existing session.

The Graph source defaults to on and exposes a manual refresh when enabled.
Periodic reads obey the poll policy and use a schedule persisted in the Graph
database. Lazy photo and video loading downloads one bounded object to the
local blob store without sending credentials to the media host. A 429
defers all Instagram story reads for at least a day and honors a longer
Retry-After. Challenge and checkpoint responses stop reads for that login.
Provider seen writes are disabled. Preserve the provider's Story seen
watermark and use local view markers for playback. No dependency or schema
change is needed.


A retained handset outcome reported a 2xx tray response that failed decoding.
The log does not establish the response shape. The tray reader projects only
the fields it needs, tolerates string and numeric representations, and keeps
valid siblings when an entry is malformed. An unknown envelope leaves the
existing snapshot intact. [Pinned browser tray reader](https://github.com/Chocapikk/instagram-story-research/blob/ed065698a8f285f63f793d78e589ecd4df563f9d/extension/background.js#L454)
supports tray payloads with optional status and alternate user and seen fields.


A later handset attempt reported `parse/error/2xx/invalid_json`. The
retained log does not distinguish HTML from an anti-XSSI prefix. The reader
accepts the exact prefix used by the pinned Meta web connector and emits a
fixed reason for an empty, HTML, compressed or otherwise invalid response.
It never logs response bytes and does not retry or follow redirects.


The tray and seen requests use the linked browser header profile. Tray
diagnostics record only allowlisted header names and a response content-type
class. The seen request uses the same Story Incognito gate as the viewer,
with one attempt per displayed item. Live receipt acknowledgement remains
to be verified.
