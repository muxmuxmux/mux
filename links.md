# Links

Links arrive in chat messages, email bodies, link preview cards, GitHub threads, tracking cards and
Graph pointers. `mux` opens them quickly, shows where they really go, and warns before opening one
that looks like a trick. The checks run on the device and use no network. An optional reputation check
against Google Safe Browsing is off by default.

## Tap and long-press

- **Tapping a web link opens a new tab in Mux Browser by default.** Choose **Default browser** in
  [Settings → Privacy & security → Links](#settings) to open web links there instead. Mux uses the
  default browser when its own Browser cannot open the address, including on platforms without
  isolated Browser support. Dedicated sign-in, import and app-open actions keep their own route.
  `mailto:`, `tel:`, `sms:`, `geo:` and other non-web links still go to their normal handlers.
- **Exceptions:**
  - A link that looks suspicious (see [Suspicious links](#suspicious-links)) shows the
    [warning sheet](#warning-sheet) first, while **Warn about suspicious links** is on.
  - A blocked link (`javascript:`, `data:`, `file:` and the like) never opens. Tapping it shows the
    warning sheet without **Open anyway**.
- **Long-pressing a link** opens the **link sheet**:
  - **The full real address**, wrapped over as many lines as it needs and selectable, with the
    registrable domain in bold. An address with international letters shows both its readable and its
    raw (`xn--`) form.
  - **Behind a redirect**, when the address is a known redirect wrapper with the target inside it and
    **Unwrap tracking redirects** is on: "Goes to" with the target's full address, and "through" with
    the wrapper's domain.
  - **Open**, **Copy link** and **Share**. Copy puts the full address on the clipboard; Share opens
    Android's share sheet with the address as text.
  - **Open in default browser** or **Open in Mux Browser**, plus **Open in an app** when the URL
    has a dedicated app handler. Browser’s toolbar can open the current page in the default browser
    with one action. The explicit actions do not change the default.
  - **Open the target directly**, when a redirect was unwrapped, opens the target without the
    wrapper.
  - The link's warnings, when it has any, above the buttons, in the warning sheet's words.
- Long-pressing outside a link keeps the bubble's own menu. Chat bubbles do not otherwise select text.
- Links behave this way in chat bubbles and their captions, plain-text and HTML email bodies (inline
  and full screen), link preview cards, GitHub threads and Graph's moment lines. The buttons that
  open a link (a tracking card's links, GitHub's Open in browser, a profile's Open in app) take the
  tap path only: they have no long-press.
- In an HTML email the page reports the link under the finger. In the inline view, which takes no
  touches itself, a long-press is handed to the page for a moment to ask; if the page has not
  reported a link by then, nothing opens.

## Browser workspace

**Browser** in the left sidebar opens a web workspace inside Mux. Its toolbar stays in place
while a page loads or redirects. It has an address field, Back, Forward, Reload, and tab pills
with a close button inside each pill. **Open in browser** opens the current page in the system
browser. Opening an ordinary link in Mux Browser adds a tab without sharing it with Mux AI.
The workspace accepts HTTPS
web addresses and stays separate from provider sign-in, import, and email viewers. Mux keeps the
tabs within the app session and closes them on a profile switch. Each tab starts with its own
isolated browser storage. A native host that cannot isolate
browser data leaves the workspace unavailable on that device.

The workspace offers a per-tab **Share with Mux AI** control and a visible **Stop sharing** action.
It shows when sharing is ready and opens the existing floating chat over Browser. A pending or ended
share cannot silently become a general chat response to a Browser command. Mux AI can also open
Browser from its normal chat. A direct request from the active Browser chat, such as “What’s on this
page?” or “Tap Details,” authorizes only that turn’s requested actions on the shared tab. It can
identify that tab, return to it, close it if asked, navigate to the exact HTTPS address the user
supplied, and go back, forward, reload, scroll, or read. A direct click request can follow a
visible HTTPS link or activate a native disclosure or popover control. Opening a new tab creates
an isolated tab and leaves it unshared. A new origin needs its own share action before Mux AI can
read it. Switching profile, entering Incognito, leaving Mux in the background, closing the shared
tab, or pressing Stop sharing ends access. Browser sign-in, form submission, provider exports and
downloads stay outside the assistant browser tools.

A browser read returns a limited snapshot of text and accessible link names visible in the main
document, with references for visible controls. Mux treats that content as untrusted data and keeps browser storage, form values and
frame contents out of the snapshot. Element references are tied to the shared tab, its current
document, authenticated turn and latest snapshot. Mux checks the link or control again before
activating it. A shared tab is marked in Browser. While Mux is foregrounded, changing screens or
selecting a different tab keeps the shared document in the same live tab. A Browser bar on other
screens returns to the shared tab or ends sharing. The shared tab stays interactive when reopened,
and changing its document invalidates older references. The floating panel keeps the running chat
available.

Ask Mux AI to search the public web or read a public HTTPS address from the main chat,
floating chat or a Matter's chat. Try “Search for local train schedules online.”
This starts a turn that can only browse the public web, using the search terms or
address you typed. Mux sends those exact search terms to DuckDuckGo when you ask for
a search. It follows only links from the public results it has read.
It fetches bounded page text without a signed-in browser session and checks the network
address on every connection, including redirects. The Browser tab shows the source URL
and a selectable text snapshot alongside the search, open and follow activity as the
assistant browses. It does not load scripts, forms, or remote page assets. The turn can
continue on other Mux screens while the app is foregrounded. Stop in Browser or the chat
to cancel. Closing the assistant's tab stops the turn and discards the tab. Choose
**Take over** in the assistant's tab to end the turn and use the same tab as a regular
interactive Browser tab. The live page stays private until you share it yourself.

## Suspicious links

Every link is checked on the device when it is tapped or long-pressed. The checks are modelled on
Thunderbird's scam detection, which warns when a link's visible text is an address on a different
site from the one the link opens ([Thunderbird's scam detection][tb-kb], [phishingDetector.js][tb-src]),
and on the link warnings of Gmail and Outlook (see [Research](#research)).

The **registrable domain** of a host is its domain by the Public Suffix List (`mail.bank.example` →
`bank.example`, `shop.example.co.uk` → `example.co.uk`), the same one [sender
logos](sender-logos.md) use. Hosts on the same registrable domain count as the same site.

- **Text and address differ.** The link's visible text is itself an address or a domain (with or
  without `https://`, `www.`, angle brackets or quotes around it, or a path after it), and its
  registrable domain differs from the domain the link opens. This is the main case: an email whose
  text says `https://bank.example` while the link goes to `https://bank-login.example`.
  - Text that is not an address ("Click here", "Pay now") claims nothing and is never compared.
  - Text that names a domain only counts when its last label is a real top-level domain, so
    `file.txt` or `v2.1` claims nothing.
  - Subdomains of the same site are fine: text `example.com` with a link to `www.example.com` or
    `mail.example.com/path` is not flagged.
  - When the link is a redirect wrapper whose target is on the text's site (an Outlook Safe Link that
    the text shows as `example.com`), the target counts and the link is not flagged.
- **International letters and lookalikes.** A host written in punycode (`xn--`) or with non-ASCII
  letters is shown in both forms and is a warning ("The address uses international letters: shown
  as münchen.example, written xn--mnchen-3ya.example."). It is dangerous when one label mixes
  scripts (Latin with Cyrillic or Greek, say), or when its Unicode confusable skeleton
  ([UTS #39][uts39]) is a plain-ASCII domain it is not: `аpple.example` with a Cyrillic "а" looks like `apple.example`. When the text claims a
  domain and the link's domain has the same skeleton without being the same, the warning says the
  link only looks like the text's site. The skeleton uses the common Cyrillic, Greek, Armenian and
  fullwidth lookalikes of Latin letters and digits from Unicode's confusables data, and the
  ASCII pairs `rn`/`m`, `vv`/`w`, `0`/`o` and `1`/`l`.
- **A number instead of a name.** The host is an IP address (`http://192.0.2.7/login`), in any form
  a browser accepts (dotted, a single decimal or hex number, IPv6).
- **A name before an `@`.** The address carries a user name before its host:
  `https://bank.example@evil.example/` opens `evil.example`.
- **An unusual port.** A web address names a port other than 80 or 443.
- **Schemes.** `http` and `https` are web links. `mailto:`, `tel:`, `sms:`, `smsto:` and `geo:` are
  safe and open their app. `javascript:`, `vbscript:`, `data:`, `file:`, `content:`, `blob:`,
  `intent:`, `about:`, `chrome:`, `view-source:` and `jar:` are **blocked**. Any other scheme (an
  app's own, like `market:` or `tg:`) is flagged: "This link opens another app (market:), not a
  website."
- **Redirect wrappers.** These are unwrapped on the device, with no request, up to five layers deep:
  Google (`google.<tld>/url?q=` or `url=`), Outlook Safe Links (`*.safelinks.protection.outlook.com/?url=`),
  Proofpoint URL Defense (v2 `u=` and v3 `__…__`), Facebook, Messenger and Instagram
  (`l.facebook.com/l.php?u=`, `lm.facebook.com`, `l.messenger.com`, `l.instagram.com/?u=`), YouTube
  (`youtube.com/redirect?q=`), LinkedIn (`linkedin.com/redir/redirect?url=`), Slack
  (`slack-redir.net/link?url=`), Steam (`steamcommunity.com/linkfilter/?url=`), and any address whose
  path says it redirects (`redirect`, `redir`, `click`, `track`, `out`, `away`, `goto`) and has a
  `url`, `u`, `q`, `target`, `dest`, `destination`, `redirect`, `link`, `goto` or `to` parameter
  holding a full web address. Click trackers whose target is not in the address (most newsletter
  tools) cannot be unwrapped. The target is checked like the link itself.
- **Emails that failed the sender check.** A link in an email whose topmost `Authentication-Results`
  header, written by the account's own mail server, says `dmarc=fail` for the `From` domain (the same
  reading as [sender logos](sender-logos.md#authenticated-senders), from `sources/gmail/authresults.go`)
  always shows the warning sheet, with "This email failed the check that it really comes from
  <domain>. It may be fake." Every other reason in such an email is marked dangerous.

Each reason is said in plain words. A reason is a **warning** (unusual, may be fine: a bare IP
address, an unusual port, international letters, another app's scheme) or **dangerous** (a known
trick: text and address differ, a lookalike domain, mixed scripts, a name before an `@`, a blocked
scheme, a failed sender check, a Safe Browsing match).

[tb-kb]: https://support.mozilla.org/kb/thunderbirds-scam-detection
[tb-src]: https://searchfox.org/comm-central/search?q=phishingDetector
[uts39]: https://www.unicode.org/reports/tr39/#Confusable_Detection

## Warning sheet

The warning sheet opens instead of the link when it has any reason, or when it is blocked:

- A title: "This link may not be safe" ("This link is blocked" for a blocked one).
- **The text says**: the domain the link's text claims, when it claims one.
- **It goes to**: the full address with its registrable domain highlighted, and its decoded and raw
  forms for international letters; for a redirect, the target's address with "through <wrapper>".
- **Why**: each reason in one plain sentence, dangerous ones first, such as "The link text says
  bank.example, but the link opens bank-login.example."
- **Go back**, the prominent default button, closes the sheet; **Open anyway**, a plain text button,
  opens the link as a tap would. A blocked link has **Copy link** in its place.

## Safe Browsing

**Check links with Google Safe Browsing** is off by default. When it is on and the user has added an
API key, a tap or long-press also checks the link (and its unwrapped target) with the Safe Browsing
v5 `hashes.search` method:

- The core computes the address's host-suffix and path-prefix expressions as the protocol defines
  them (at most 30), hashes each with SHA-256 and sends only the first 4 bytes of each hash. Google
  answers with every full hash of a listed site that starts with one of those prefixes; the core
  compares them on the device. The address itself never leaves the phone.
- Answers are cached on the device for the duration Google gives, so a repeated tap asks nothing.
- The check waits at most 2 seconds. A timeout or an error opens the link as usual, without a
  warning, and the link sheet says "Safe Browsing could not be reached".
- A match is a dangerous reason, worded by its threat type: "Google Safe Browsing lists this site as
  dangerous: it tricks people into giving away passwords or money (phishing).", or harmful software,
  unwanted software or harmful apps.
- The key is kept in the core's secret store, never logged, and sent only to
  `safebrowsing.googleapis.com`. The request also shows Google the phone's IP address.

The Safe Browsing API is for non-commercial use, which a personal app is; commercial use needs
Google's Web Risk API instead ([Safe Browsing overview][sb-overview]).

### Getting a key

`mux` never creates the key. The user does, once:

1. In the Google Cloud console, create or pick a project.
2. Enable the **Safe Browsing API** for it (APIs & Services → Library → "Safe Browsing API").
3. Create an **API key** (APIs & Services → Credentials → Create credentials → API key), restrict it to
   the Safe Browsing API, and, optionally, to the Android app.
4. Paste it into Settings → Privacy & security → Links → **Safe Browsing key**.

[sb-overview]: https://developers.google.com/safe-browsing/reference

## Settings

Settings → Privacy & security has a **Links** section:

- **Warn about suspicious links:** on by default. Off, a tap opens every link that is not blocked
  without the warning sheet; the long-press sheet still lists the reasons.
- **Open links in:** **Mux Browser** is the default. Choose **Default browser** to use the browser
  set by the operating system. Existing explicit default-browser preferences remain selected.
- **Check links with Google Safe Browsing:** off by default, with **Safe Browsing key** under it
  and the note "Only a short piece of a scrambled fingerprint of each link is sent to Google, never
  the link. Google still sees your IP address. Needs your own API key."
- **Unwrap tracking redirects when showing the link:** on by default. Off, the sheets show the
  wrapper's address only; the check still unwraps redirects to compare the text with the real target.

The settings are kept with the core's other settings on each device.

## Research

What each platform offers, as of November 2026:

| Option | What it does | Key | What leaves the phone | Verdict |
|---|---|---|---|---|
| Thunderbird scam detection | Flags a link whose text is an address on another base domain (by the Mozilla eTLD service), and IP-address hosts; warns on click ([support article][tb-kb], [source][tb-src]) | none | nothing | The model for the on-device checks |
| Gmail | Shows "Be careful with this message" banners for failed authentication and known phishing, and a click-time warning for suspicious links ([Gmail help][gmail-help]) **[unverified]** for the exact triggers | n/a | n/a | Its server-side banners are not available to `mux`; the DMARC reason reuses Gmail's own verdict |
| Outlook Safe Links | Rewrites links to `safelinks.protection.outlook.com` and checks them when clicked ([Microsoft docs][safelinks]) | n/a | the clicked link, to Microsoft | `mux` unwraps them to show the target, and opens the wrapper so Microsoft's check still runs |
| Chrome Custom Tabs | Opens the page in the user's browser, with Chrome's Safe Browsing protecting it ([Custom Tabs overview][cct]) | none | what Chrome's Safe Browsing sends | Prior Android link viewer |
| WebView Safe Browsing (`WebView.startSafeBrowsing`, on by default since WebView 66) | Protects pages loaded inside a WebView ([Chromium blog][wv-sb]) | none | hash prefixes | Does not apply: email WebViews never navigate, and there is no lookup call for an arbitrary address |
| SafetyNet Safe Browsing API (`SafetyNet.getClient().lookupUri`) | Google Play services client for the v4 local list, with a v5 `SafeBrowsingClient` described as a draft ([Android docs][safetynet-sb]) | own API key | hash prefixes after a local match | Not used: needs Play services' proprietary SafetyNet library and still the user's key; the v5 client's availability is **[unverified]** |
| Safe Browsing v5 `hashes.search` | Real-time lookup by 4-byte SHA-256 prefixes ([reference][sb-hashes], [hashing][sb-hashing]) | own API key | 4-byte hash prefixes, the IP address | **Used**, behind the off-by-default setting |
| Safe Browsing v5 local lists (`hashList.get`) | The client keeps Google's hash-prefix lists and only asks on a local match | own API key | hash prefixes only on a local match | A later step: it needs the Rice-coded list updates kept in sync |
| Web Risk API | The commercial counterpart | own key, billed | like Safe Browsing | Not needed for a personal app |
| Android 15+ | No keyless, system-wide URL reputation API for apps was found **[unverified]** | – | – | – |

[gmail-help]: https://support.google.com/mail/answer/8253
[safelinks]: https://learn.microsoft.com/defender-office-365/safe-links-about
[cct]: https://developer.chrome.com/docs/android/custom-tabs
[wv-sb]: https://blog.chromium.org/2018/04/protecting-webview-with-safe-browsing.html
[safetynet-sb]: https://developer.android.com/privacy-and-security/safetynet/safebrowsing
[sb-hashes]: https://developers.google.com/safe-browsing/reference/rest/v5/hashes/search
[sb-hashing]: https://developers.google.com/safe-browsing/reference/URLs.and.Hashing

## Core API

- `link.check` with `url`, the link's `text` and, for an email, its `item_id`: the verdict
  (`scheme`, `kind`, `host`, `display_host`, `domain`, `text_domain`, `final` with its host and
  domain, `blocked`, `reasons` with `code`, `text` and `danger`) and the link settings. With
  `reputation: true` and Safe Browsing on, it also runs the Safe Browsing check. For an email whose
  link text is not given, the core finds the link's text in the email's own HTML.
- `settings.set_links` with any of `warn`, `open_in` (`mux_browser` or `browser`; `custom_tab` is accepted for earlier clients), `unwrap`,
  `safe_browsing` and `safe_browsing_key`; `settings.get` returns them under `links`.
