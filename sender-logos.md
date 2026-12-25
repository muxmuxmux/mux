# Sender logos

An email sender that really is a company can show the company's logo as its picture, instead of
initials. `mux` requires Gmail authentication for From addresses. It can show the domain's
published, certified brand logo (BIMI) or the domain's website icon, which is on by default for
authenticated mail and can be turned off. An email recipient can use the website icon of an
authenticated domain based on its visible address in saved mail. The result depends on the saved
mail, the domain and the user's own people. A contact without a photo or eligible logo keeps its
initials.

## Authenticated senders

A sender is **authenticated** when its latest message passed DMARC with alignment for its `From`
domain, as judged by Gmail.

- `mux` reads only the **topmost** `Authentication-Results` header of a message, the one Gmail's
  receiving server adds (authserv-id `mx.google.com`). Headers further down were added before the
  message reached Gmail, possibly by the sender, and are ignored. A message whose topmost header is
  not Gmail's has no result.
- The message counts as a pass only when that header says `dmarc=pass` and its `header.from` is the
  domain of the message's `From` address, or a parent of it that is still a registrable domain:
  Gmail names the organisational domain for mail from a subdomain (`From: news@mail.bank.example`
  gives `header.from=bank.example`). Any other DMARC result (`fail`, `none`, `temperror`, …), or a
  `header.from` that is another domain, a subdomain of the `From` domain or a public suffix, is not a
  pass.
- `mux` keeps the **latest result per sender address and per domain**, by the message's date. A
  sender address is authenticated while its latest result is a pass.
- A domain whose latest result is a DMARC **fail**, or that had a DMARC fail in the last 30 days,
  never gets a logo, for any of its senders.
- **Aligned DKIM, for website icons only.** When that header has no DMARC result or `dmarc=none`
  (the domain publishes no DMARC policy) but a `dkim=pass` whose signing domain (`header.d`, or the
  domain of `header.i`) has the same organisational domain as the `From` address, the message's
  result is kept as `dkim_pass`. It authenticates the sender for a website icon, never for a BIMI
  logo, Tracking or link warnings, which keep requiring a DMARC pass. A DKIM signature by another
  domain (a mailing service) does not align.
- Only Gmail accounts give results; Outlook mail carries no Gmail header, so it does not authenticate
  a sender (it does not count against one either).
- With each verdict `mux` also keeps whether that message was **bulk mail**, for the latest
  message per sender address (see [Automated senders](#automated-senders)).
- Messages already on the device are read once for their results and bulk markers from the cached
  raw MIME, so existing senders count without waiting for new mail. They are read again once after
  an update that adds a kind of result, such as aligned DKIM.
- The parsing is one small helper in the email source (`sources/gmail/authresults.go`), shared with
  Tracking and every other feature that needs the authentication verdict.

The **organisational domain** of an address is its registrable domain by the Public Suffix List
(`mail.bank.example` → `bank.example`, `shop.example.co.uk` → `example.co.uk`). Lookups and the
domain heuristic use it.

## BIMI

BIMI (Brand Indicators for Message Identification) lets a domain publish its logo with a
certificate from a Mark Verifying Authority that checked the brand. It is **on by default**, with a
global off switch (see [Settings](#settings)).

For each authenticated sender's organisational domain:

1. **Record.** `mux` looks up the TXT record `default._bimi.<domain>`. Exactly one record starting
   `v=BIMI1` must exist; its `l=` (the SVG logo) and `a=` (the evidence, a mark certificate) must
   both be `https` URLs. A record without `a=` shows no logo, since nothing vouches for it.
2. **DMARC policy.** The domain's `_dmarc.<domain>` TXT record must be at enforcement:
   `p=quarantine` or `p=reject`, with `pct` absent or `100`.
3. **Fetch.** The SVG (at most 32 KB) and the PEM certificate chain (at most 64 KB) are fetched over
   HTTPS with a 10 second timeout, following at most three redirects, each to `https`. Like the
   website lookup, each request goes only to a public host on the standard HTTPS port: a record
   that names this device or an address on the local network is never fetched.
4. **Certificate.** The chain in the PEM must validate:
   - it chains to a recognised mark-certificate root. `mux` bundles the roots the Mark Verifying
     Authorities publish (DigiCert, Entrust, GlobalSign and SSL.com), as collected by the MVARCS
     store; they are pinned in `out/deps.lock` and attributed in `out/NOTICE`;
   - the leaf carries the BIMI extended key usage (`1.3.6.1.5.5.7.3.31`);
   - it has not expired and is already valid;
   - its subject alternative names include the domain itself (an exact DNS name, or the
     `default._bimi.<domain>` selector form);
   - its logotype extension (RFC 3709) records a hash of the logo that matches the fetched SVG:
     either the hash of the SVG itself, or the hash of the certificate's embedded copy, which must
     then be byte for byte the fetched SVG.
5. **Kind.** A certificate whose subject mark type is `Registered Mark` or `Government Mark` is a
   **Verified Mark Certificate** (VMC): the logo is shown with a small "verified" tick on the
   contact profile and in the photo picker. Any other mark certificate is a **Common Mark
   Certificate** (CMC): the logo is shown, without the tick.

The logo is shown only when every step passes.

### Rendering the SVG

BIMI logos are SVG Tiny Portable/Secure (SVG Tiny PS): no scripts, no external references, no
animation. The core checks and rasterises them itself, so the app only ever sees a PNG:

- An SVG declared `ISO-8859-1` (Latin-1) or `windows-1252` is transcoded to UTF-8 first; UTF-8 and
  ASCII are read as they are, and any other declared encoding is refused. The certificate's hash
  is still checked against the bytes as fetched.
- The SVG is parsed as XML first and rejected if it has a DOCTYPE or entity declarations, a
  `script`, `foreignObject`, `image`, animation or interactive element, an event attribute
  (`on…`), or any reference (`href`, `xlink:href`, `url(…)`) that does not point inside the document
  (`#id`).
- It is also rejected when its `use` references loop, or when drawing it would take far more work
  than a logo needs (repeated references, near-endless dashes or coordinates).
- An accepted SVG is rasterised to a 256 × 256 PNG in Go with `github.com/srwiley/oksvg` and
  `github.com/srwiley/rasterx` (BSD-3-Clause), pure Go libraries that never load anything from
  outside the document. Rendering respects the view box origin, keeps transparent artwork
  inside the round avatar, and reads compact SVG elliptical-arc flags as separate tokens.
  Certificate verification uses the original SVG bytes. Elements the libraries do not support
  are skipped.
- The app has no SVG renderer on Android, and rendering in Go keeps the check and the drawing in one
  place, testable on the host.

## Website icons

A domain's website icon (its favicon) is much weaker evidence than BIMI: **any website can use
another company's logo as its icon, and a lookalike domain could show a familiar logo.** Website
icons are **on by default** because they make an organisation's mail recognisable at a glance, and
three rules keep the risk down. The user can turn them off (see [Settings](#settings)).

1. **Authenticated mail only.** A sender shows a website icon only when its own latest verdict on
   the domain is a DMARC pass or aligned DKIM (see [Authenticated senders](#authenticated-senders)).
   A sender whose mail is unauthenticated or misaligned keeps its BIMI logo, if any, then initials,
   never a website icon. A domain blocked by a DMARC fail shows none.
2. **No lookalikes.** A domain that imitates one the user already corresponds with never shows a
   website icon (see [Lookalike domains](#lookalike-domains)).
3. **The domain heuristic.** The icon applies only to a person for whom the domain is a candidate.

- For a sender, the organisational domain comes from the authenticated From address. A recipient
  can also use a website icon. The exact address must appear in To or Cc on a saved message, or in
  Bcc retained on the user's own sent copy. The receiving account must have access to that message.
  The recipient's domain must itself be authenticated: its latest verdict is a DMARC pass or aligned
  DKIM, from any sender on the domain, and it is not blocked. A recipient whose own mail on the
  domain was unauthenticated shows no website icon. Reply-To, other technical fields, and body text
  supply no recipient evidence.
- The website lookup starts at the eligible organisational domain and uses only public HTTPS hosts.
  `mux` reads the
  home page `https://<domain>/`, or `https://www.<domain>/` when the first gives no icon links,
  and collects from its head:
  - `<link rel="apple-touch-icon">`, `<link rel="icon">` (and `shortcut icon`) and
    `<link rel="mask-icon">`;
  - `<meta property="og:image">` and `<meta itemprop="image">`, used only when the image turns out
    to be square.

  Links may point to any `https` host, since sites often serve icons from their own CDN: the
  domain's own home page chose them, so they carry the same trust as an icon on the domain. A link
  whose declared `sizes` are all non-square is dropped. `https://<domain>/apple-touch-icon.png` and `https://<domain>/favicon.ico`
  are added as candidates too. The standard icon paths on the site reached after a redirect
  remain eligible even if that site's home page cannot be read.
- Within the six-icon limit, the app reserves room for the reached site's standard icon paths.
  It fetches the selected candidates largest declared size first (an SVG, `sizes="any"` or an
  apple-touch-icon without `sizes` counts as large). Of the icons that
  decode, `mux` keeps the **largest square icon of at least 96 px**; at equal size an
  apple-touch-icon comes first, then an SVG or PNG, then other formats. With no such icon it keeps
  the largest icon it could decode, so a site with only a small `favicon.ico` still gets it.
- Every request has the same privacy rules: a neutral `User-Agent` (`most-logos/1`), no cookies
  (none are kept or sent), `https` only, tracking query parameters (`utm_…`, `fbclid`, `gclid` and
  the like) and fragments removed from icon URLs. Only the first 256 KB of the home page are read
  (its head comes first), an icon up to 512 KB, each request with a 5 second timeout and at most
  three redirects, each staying on `https`. A redirect may go to another host, since the domain's own server chose it: a home page
  that moved to the brand's main domain (a mail domain redirecting to the company's site), or
  `/favicon.ico` redirecting to the site's CDN. Icons are then read from the page the redirects
  ended on.
- PNG, JPEG, GIF and ICO icons (PNG entries, and bitmap entries of 1, 4 or 8 bits per pixel with a
  palette or of 24 or 32 bits, with their transparency mask) are decoded and re-encoded as a
  square PNG of at most 256 px. Non-square images and transparent artwork that would touch the
  circular clip are fitted to keep their visible shapes. A fully opaque square fills the circle.
  An SVG icon is used only when it passes the same safety
  check as a BIMI logo (see [Rendering the SVG](#rendering-the-svg)) and is rasterised the same
  way, at 256 px; any other SVG is skipped. A mask icon is drawn in the SVG's own colours. Anything
  else is ignored.
- No third-party favicon service is ever used: those would learn every sender domain.

### Lookalike domains

A **known** domain is an organisational domain where a personal person (see
[the domain heuristic](#the-domain-heuristic)) has an address: someone with a contact card, a chat
or an email the user sent. No brand list is shipped. A domain that is not known is a **lookalike**
of a known one, and never shows a website icon, when either holds:

- **Same skeleton.** Both reduce to the same characters once Unicode labels (`xn--…`) are decoded,
  homoglyphs from Cyrillic, Greek and other scripts are mapped to the Latin letters they resemble,
  accents are dropped, look-alike digits are read as letters (`0` as `o`, `1` as `l`, `3` as `e`,
  `5` as `s`) and `rn`, `vv` and `cl` are read as `m`, `w` and `d`. `exаmple.com` with a Cyrillic
  `а`, `examp1e.com` and `exarnple.com` are all lookalikes of `example.com`.
- **A small edit.** The skeletons of the whole domains differ by one insertion, deletion,
  substitution or swap of adjacent characters when the shorter label (the part before the public
  suffix) has 4 to 11 characters, or by two when it has 12 or more. `exmaple.com` and `example.co`
  are lookalikes of `example.com`. Labels shorter than 4 characters are never compared, since short
  names differ by one letter all the time.

The check applies to senders, recipients, thread collages and the photo picker alike. A known
domain is never a lookalike, even when it resembles another known domain.

### The domain heuristic

The heuristic applies to BIMI logos and website icons alike, whether website icons are on or off. It
keeps a company's logo off a **person** who emails from the company's domain (a colleague at
`example.com`), while the company's own automated mail (`noreply@example.com`) gets it.

Per organisational domain, `mux` counts how many distinct **people** have an email address on it:
any email of any of their identities, contact cards included. Several addresses on one person count
once, so `notifications@bank.example` and `alerts@bank.example` merged into one "Bank" person count
as one.

- A domain used by more than one person is a **shared mail domain**: a free mail provider, a
  company with many employees, a university. Free mail providers are recognised this way, from the
  user's own data; no list is shipped.
- A person is **personal** when the user has a relationship with them beyond receiving their mail:
  a contact card, a chat on any network, or an email the user sent them (To or Cc).
- A domain is a **candidate** for a person when any of these holds:
  - the person is the only one with an address on it;
  - the person is a **brand sender** on it: every one of the person's addresses on that domain is
    [automated](#automated-senders). `noreply@brand.example` is a brand sender on `brand.example`
    however many other people (`alice@brand.example`, `bob@brand.example`) use it;
  - the person is not personal, and no personal person has an address on the domain: every sender
    there is a stranger who only sends mail (`ana@shop.example`, `sam@shop.example`), the shape
    of a company's own mail. Once the user has a contact, a chat or a sent email with
    someone at the domain, its non-automated strangers no longer count as the brand.

  Alice and Bob, when the user knows them, are not candidates on a shared domain and get no logo;
  neither does a stranger writing from a domain where the user knows someone (a colleague's
  co-worker, a friend's free mail provider).
- Only a candidate domain gives a person a BIMI logo or a website icon automatically. A shared
  domain that is not a candidate for the person never does.
- A person with email addresses on more than one organisational domain never gets a website icon,
  automatically or in the picker: the domains conflict.

### Automated senders

A sender address is **automated** when either holds:

- **No-reply style local part.** The part before `@`, lowercased with `.`, `-`, `_` and `+` removed,
  contains `noreply` or `donotreply` (`noreply`, `no-reply`, `do_not_reply`, `payments-noreply`,
  `noreply-accounts`); or, split at `.`, `-`, `_` and `+`, one of its pieces is `notification`,
  `notifications`, `notify`, `alert`, `alerts`, `mailer-daemon` (the pieces `mailer` then `daemon`)
  or `postmaster` (`calendar-notification`, `security-alerts`).
- **Role mailbox.** Split the same way, one of the pieces names a role rather than a person:
  `support`, `help`, `hello`, `info`, `contact`, `team`, `events`, `news`, `newsletter(s)`,
  `marketing`, `billing`, `bill(s)`, `ebill`, `invoice(s)`, `invoicing`, `receipt(s)`, `order(s)`,
  `service(s)`, `customerservice`, `customercare`, `care`, `sales`, `account(s)`, `updates`,
  `security`, `admin`, `ops`, `feedback`, `community`, `communications`, `notice(s)`,
  `statement(s)`, `payment(s)`, `rewards`, `offers`, `promo`, `promotions`, `deals`, `shop`,
  `store`, `digest`, `welcome`, `careers`, `jobs`, `press`, `members`, `membership`, `enquiries`,
  `inquiries`, `reservations`, `booking(s)` (`support@`, `account-updates@`, `utility.e-bill@`,
  `support+managers@`). Only whole pieces count: `serviceman@` is not a role.
- **Bulk mail.** The address's latest message with a Gmail verdict carried `List-Unsubscribe` and no
  `List-Post`, or `Precedence: bulk` or `Precedence: junk`. A post to a discussion list, which a
  person writes, carries `List-Post` and does not count; neither does `Precedence: list`.

Nothing else makes a sender automated: there is no list of brands or no-reply addresses. A person
who writes from an automated-looking address on a free mail provider (`bob.noreply@mail.example`)
would show the provider's logo, and so would strangers on a provider where the user knows nobody;
such cases are rare, and the user can pin initials on the person.

## Picture priority

An email bubble uses the sender's locally cached person or identity picture when one is available.
Rendering the bubble only reads stored pictures. The existing authentication, logo settings and
picture choice govern the logos that become sender pictures.
A scoped profile can also show the selected cached logo in the email From row and its thread
collage when the exact sender is authenticated for that logo's domain. The same profile checks
continue to govern contact and identity pictures.

A person's picture is the first of:

1. the **pinned choice** on the contact profile (see [views.md](views.md#choose-photo)): an
   identity's picture, the user's own photo, the BIMI logo, the website icon, or initials;
2. a **contact or network photo** (the Automatic choice of [people.md](people.md#person-name-and-picture));
3. the **BIMI logo**, while BIMI is on: of the person's authenticated sender domains that are
   candidates for the person (used by this person only, or the person is a brand sender on it, see
   [the domain heuristic](#the-domain-heuristic)) and have a valid logo, the one with the most
   recent authenticated mail;
4. the **website icon**, while website icons are on, the person's only domain is a candidate for the
   person, the person's mail on it is authenticated (DMARC or aligned DKIM) or the person is a
   recipient on an authenticated domain, and it is no lookalike;
5. **initials**.

A pinned BIMI logo or website icon that is no longer available (the certificate expired, the domain
failed DMARC, the domain became shared) falls back to the order above, from step 2. A pinned website
icon is shown even while the global switch is off: the user chose it for this person.

A shared domain's BIMI logo is never shown automatically on a person who is not a brand sender on
it: a friend on a free mail provider, or one of several people at a company, must not get the
provider's or the company's logo. The picker still offers the **Brand logo** of any person whose
authenticated domain has a valid BIMI logo, shared or not, so the user can pin it by hand.

## Lookups and caching

- Automatic lookups run in the background for eligible senders and recipients. Opening a message
  loads the existing cache.
- Each domain is looked up **at most once a day**: a BIMI result and a website icon result are each
  cached for 24 hours per domain, failures and "no logo" included. A domain is looked up again only
  after that, and only while it still has eligible sender or recipient evidence.
- A blocked or temporarily unavailable website lookup preserves an existing readable website icon
  and records the attempt against the same daily limit. A successful lookup can replace it, and a
  finished lookup that finds no usable icon clears it. Settings and sender authentication still
  determine when the cached picture can appear. A person without one keeps the normal initials.
- Website icons are fetched in the background only while the global switch is on, and only for
  domains that are a candidate for some person; the picker fetches one on demand for the person it
  is open for (see [views.md](views.md#choose-photo)), within the same daily cache.
- A newly stored message queues due website icons for its eligible participants within seconds
  while the device is awake and polls are allowed. The app batches domains, checks the current
  sender or recipient eligibility, and gives that work priority over the hourly logo poll. The
  usual daily cache and website icon switch still apply. The first eligible lookup pass also
  checks a bounded batch of recent saved messages for existing recipient addresses.
- After a sender logo rendering update, existing BIMI and website icon lookups become due once.
  The usual authentication and settings still govern which logos are fetched. The prior cached
  picture stays available until the lookup completes.
- A frame-only correction uses the cached PNG when available and preserves its lookup timestamp
  and verification status.
- Turning BIMI or website icons on starts a lookup pass within seconds, not at the next hourly
  poll; if a pass is running at that moment, another follows right after it.
- Turning BIMI off stops every BIMI lookup and hides every BIMI logo, pinned ones included: a person
  whose pinned choice is the BIMI logo shows the next picture in the order above.
- DNS lookups go through the **system resolver**: on Android the platform's DNS resolver for the
  default network (`android_res_nquery`, which follows the phone's Private DNS setting), on macOS the
  system's configured DNS servers. The resolver therefore sees every looked-up domain, as it sees
  every other connection the phone makes; no other DNS service is used.
- Logos are stored as local images in the blob store, like other pictures, and are never uploaded.

## Settings

Settings → Privacy & security has a **Sender logos** section (see [views.md](views.md#sections)):

- **Brand logos (BIMI)**, on by default. Off stops every BIMI lookup and hides every BIMI logo.
- **Use website icons for email contacts**, on by default, with the note: "Any website can use
  another company's logo as its icon. Website icons are shown only for authenticated mail, and
  never for a domain that imitates one you already write to."
- Turning website icons off is kept as an explicit choice (`0`) and survives later changes of the
  default. Earlier versions stored "off" as no setting at all, the same as never touching the
  switch, so such a database turns website icons on; a database where the user had turned them on
  keeps them on.
- The settings explain that Gmail authentication is required for sender logos, that website icons
  also accept DKIM aligned with the sender's domain, that a recipient shows one only when the
  domain's mail is authenticated, and that domains are checked at most once a day through the
  device's DNS resolver.

## Future work

- **Lookalike warnings.** Lookalike domains already never show a website icon. A visible warning
  on mail from such a domain, and hyphenated imitations such as `example-support.com`, are a
  separate, later step.
- Built-in lists of trusted brands or mail providers are out of scope by design.
