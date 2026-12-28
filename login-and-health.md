# Login and health

## Login flows

Every account logs in through one generic, step-based login UI.

- bridgev2 `LoginProcess` steps (QR code, cookies, user input, webview) map onto generic UI steps
  defined by bridgev2's `login-step.schema.json`.
- OAuth flows (GitHub's device flow, Outlook's sign-in, and Zoom later) map onto the same generic
  steps. There is no Google sign-in; Gmail uses an app password.
- Native sources offer their logins as networks too: Gmail's app-password login is one user input
  step (address and app password) whose instructions explain how to create the app password.
  GitHub's token login is one user input step (the token) whose instructions explain how to create
  a classic token; its device-flow login is a user input step (the client ID of the user's own OAuth
  App), then a code step showing the user code with **Open github.com/login/device** (see
  [github.md](github.md#accounts-and-login)). Outlook's login is a user input step (the address and
  the client ID of the user's own Entra app), then a cookies step on Microsoft's sign-in page whose
  fields, the authorization code and its state or Microsoft's error, are read from the redirect's
  address by the step's script (see
  [email.md](email.md#outlook-p1-at-the-users-request)).
- Steps that collect cookies run in an embedded webview.
- Each device logs in to each account on its own.

The login UI renders every part of a step that `mux`'s connectors use:

- A `select` input field is shown as a picker of its options, for example Messenger's choice of how
  to finish two-factor sign-in. The user picks one before continuing.
- A cookie step's fields are read from every source type the schema defines:
  - cookies, from the cookie domain each field names;
  - local storage keys;
  - request headers and request body fields, from the page's requests whose URL matches the field's
    `request_url_regex`.
  - A `Cookie` request header is read from the webview's cookie store for the latest matching
    request URL, because the webview does not show that header to the app. It is read again until
    the step is submitted, so it holds the cookies set by signing in, such as LinkedIn's `li_at`.
- A network can list which of its connector's login flows `mux` offers and in what order. Flows it
  does not list are hidden, and starting one is refused. LinkedIn offers "Cookies" first, then "Email and
  password (may not work)" (see [chat-networks.md](chat-networks.md#linkedin-p1)). Slack offers "Browser"
  first, then "Email code", and hides its "Slack app" flow (see
  [chat-networks.md](chat-networks.md#slack-p1)). Reddit offers one flow, "Browser", a cookie step on
  Reddit's chat page (see [chat-networks.md](chat-networks.md#reddit-p1)). Matrix offers "Password" first, then
  "Single sign-on", a homeserver step and a cookie step on the server's own sign-in page, each
  followed by an optional recovery key step (see [matrix.md](matrix.md#login)). Its password step
  takes a username, a full Matrix ID, or the email or phone number on the account, signed in on the
  homeserver the step names, and its hint says how to sign in without a remembered username. XMPP offers one flow, "JID
  and password", and Bonjour chat one setup step, a nickname and when it runs (see [xmpp.md](xmpp.md)). Signal offers only its linked-device QR login,
  "Link as a device"; registering `mux` as the primary device is never offered (see
  [chat-networks.md](chat-networks.md#signal-p1)). Discord offers "QR code" first, then "Browser",
  then "Token (advanced)", and hides its email-and-password flow (see
  [chat-networks.md](chat-networks.md#discord-p1)). X offers one flow, "Browser", a cookie step on
  x.com followed by the X Chat passcode, and hides its username-and-password flow (see
  [chat-networks.md](chat-networks.md#x-p1)). Instagram offers one flow, "Browser", a cookie
  step on instagram.com, and hides its two username-and-password flows (see
  [chat-networks.md](chat-networks.md#instagram-p1)). LINE offers "QR code" first, then "Email and
  password", each followed by a PIN typed into the LINE app (see
  [chat-networks.md](chat-networks.md#line-p1)). Google Chat offers "Browser" first, a cookie step on
  `chat.google.com`, then `mux`'s own "Paste from a desktop browser", a masked step that takes a
  request copied from a desktop browser's developer tools, a `Cookie` header or a JSON object of the
  cookies; both carry its account warning (see [chat-networks.md](chat-networks.md#google-chat-p1)).
  A network can also give a flow its own name, such
  as Slack's "Browser" for the connector's "Auth token & cookie".
- A network can add a hint to one of its connector's steps, such as LinkedIn's note on its
  password step that LinkedIn may ask the user to verify it's them, or X's note on its passcode
  step that only a few wrong passcodes are allowed. It can also give its cookie
  steps a user agent when the connector sets none, and choose which of a field's sources a step
  reads, such as Slack's token, read only from local storage for the workspace the page has open.
  It can replace a cookie step's instructions written for a desktop browser's developer tools, and
  give a step with none a `wait_for_url_pattern`, such as X's signed-in pages.
- A password field is masked. Values typed into a login step are passed to the connector and never
  stored or written to the log; the log names only the step and its first field.
- A wait step marked `can_cancel` shows a Back button. Back stops the wait and shows the step the
  connector returns instead, such as LinkedIn's choice of verification method. Going back does not
  end the login.
- A cookie step's `extract_js` runs in every page the webview loads, once the page has a head and a
  body, because scripts are injected before the page exists. The values its promise resolves to fill
  their fields, which is how `special` sources such as a reCAPTCHA or OAuth token are read. If the
  promise rejects, the login shows the error until the next page starts loading.
- When Google refuses to sign in inside the webview ("disallowed_useragent", or its "This browser
  or app may not be secure" page at `/signin/rejected`), the step says so and suggests going back
  and signing in another way, such as with an email address, or for Google Chat, Paste from a
  desktop browser.
- A field read from the `User-Agent` request header gets the user agent the current page was
  loaded with, read when the values are read, because the webview may not show that header to the
  app. It is never taken from a request seen earlier: a step that loads some pages as a desktop site
  would otherwise keep the user agent of its first page, such as a phone sign-in page.
- A network can name the pages of its cookie step that load as a desktop site, with a desktop user
  agent and matching client hints, while every other page keeps the webview's own: Google Chat's
  `chat.google.com`, which shows phones an app download page, while sign-in on
  `accounts.google.com` stays on the phone's user agent. A page offering the network's phone app
  (by its text or its Play Store link) makes the webview load the network's web client as a desktop
  site instead, once; if that still offers the app, the step says so (see
  [chat-networks.md](chat-networks.md#google-chat-p1)).
- A cookie step's `initial_cookies` are set before its URL loads.
- When a cookie step asks for a desktop user agent, the webview also sends desktop client hints
  that match it: not mobile, the user agent's platform, and its Chrome version.
- A QR step whose code is a link the network's app on this same device can open offers a button
  to open it here, below the code: **Open in Telegram on this device** for Telegram's `tg://login`
  link, **Open in Discord on this device** for Discord's `https://discord.com/ra/` link and **Open
  in LINE on this device** for LINE's `https://line.me/` login link.
- The webview ignores links to app schemes such as `intent:`, `linkedin:`, `slack:`, `reddit:`, `discord:`, `twitter:` or `instagram:`, which would otherwise
  replace the sign-in page with an error page.
- **The login browser** takes the whole screen in its own full-screen window over the login
  screen, edge to edge inside the system bars, with Cancel, the page's address and Reload above the
  page and the count of login values and Continue below it. The webview has a fixed full size and
  no scrolling parent, so the page itself scrolls and zooms. It follows the screen when the phone
  rotates and keeps its page and sign-in, because the activity handles rotation itself. The
  keyboard pushes the page up rather than covering the field being typed in. Back goes back a page
  in the webview, and leaves the login only from its first page. Hidden steps, which finish a login
  in the background, keep a 1-pixel webview on the login screen.
- The webview lays pages out with its real height. A webview sized to its content lays pages out
  with a viewport height of 0, so a page sized by `100vh` or `100dvh` shows only its background,
  which is what LinkedIn's sign-in page did.
- The webview never sends the `X-Requested-With` header naming the app.
- Above the webview, a line shows the page's address with a Reload button, so a blank page is not a
  dead end. When the step asks for a desktop user agent, a switch also reloads the sign-in page as
  the phone site, with the webview's own user agent, or back as the desktop site. Switching drops
  the browser headers collected so far.
- A cookie step shows `mux`'s own one-line hint above the webview instead of the connector's
  instructions, which bridges write for pasting cookies by hand. A network's warning is shown there
  too, such as Google Chat's that the session is the whole Google account's.
- **A cookie step never submits by itself.** Once every required field has a value and the page URL
  matches `wait_for_url_pattern`, it stops and asks (see [Confirming the account](#confirming-the-account)).
  Continue, once every required field is present, asks the same way. This holds for every network
  with a cookie step: Messenger, Instagram, LinkedIn, Slack, Reddit, Discord, X, Google Chat,
  Matrix single sign-on, and Outlook's sign-in.
- A step is submitted once at a time. While a submit is in flight, Continue is off and a second
  submit is ignored. A submit that waited while another one finished the login gets that success
  rather than running again, and an attempt that fails after the login moved on or succeeded shows
  no error.
- When a phone site leaves required values missing, a note under the count suggests the desktop
  site.

### Confirming the account

A cookie step ends with a confirmation over the page: "Use this <network> account?", naming the
account the page is signed in to, with **Confirm** and **Cancel**.

- The account is found by the network's probe, a script run in the page, where the network has one
  (Google Chat's reads each signed-in Google account's address from its `chat.google.com/u/N/`
  page). Its result is shown only in this dialog: it is never logged, never sent to the core and
  never stored. A network without a probe, or a probe that finds nothing, says that `mux` couldn't
  tell which account it is and asks the user to check that the page shows the account they mean.
- **Several accounts:** when the probe finds more than one signed-in account, the dialog lists them,
  with the one the page shows preselected, and the user picks one before Confirm. A network whose
  connector can use only one of them says so: Google Chat's connector always talks to the first
  account signed in (`/u/0`), so picking another one makes Confirm sign the login browser out and
  load Google's sign-in for only that account, prefilled with its address. After signing in again it
  is the only account, and so the one the bridge uses. Other networks have no picker: Slack's cookie
  step already reads the token of the workspace the page has open, and Discord, X, Reddit, LinkedIn
  and the Meta networks sign the browser in to one account at a time.
- **Cancel** closes the dialog and keeps the page, so the user can switch accounts on it; the same
  values are not asked about again, and changed ones are. Cancel above the page leaves the login.
- **Confirm** submits the values once. If the network refuses them, the error shows in the login
  browser (see [Login errors](#login-errors)), and Try again or Continue can confirm again.
- A Messenger browser reconnect is bound to the account selected in Accounts. On Android,
  confirmation is available after the official site has reached a signed-in page for the linked
  account. Core checks that the submitted sign-in belongs to that same account before refreshing
  the connector. If the browser is signed in to a different account, choose the linked account on
  the provider site.
- A network can run its step in its own webview profile (Google Chat does), so it starts signed out
  and holds none of the sign-ins of the user's other steps or in-app browsers, and its cookies are
  cleared from that profile when the step closes. Without the webview's profile support, it shares
  the login browser's cookies, and its account switch signs the login browser out of Google.

## Login errors

A login never fails silently. Whatever goes wrong is shown on the login screen, above the step's
fields or web page, in an error block whose text can be selected and copied:

- an error from starting a login, from Continue (`login.submit`), from Back, or from a step that
  waits (QR code, pairing code, emoji, Google's or GitHub's browser step), including one that arrives
  while the step waits;
- a step that comes back after Continue: the core marks the answer `repeated` and puts what the
  network added to the step's text in `error` (for example "That token was refused"). When the
  network added nothing, the block says "That didn't work. The network didn't say why. Check the
  value and try again.";
- a cookie step whose submit fails, and an `extract_js` error inside it. The login browser covers
  the login screen, so a failed submit is shown in the login browser itself, between the address
  line and the page: "<Network> didn't accept this sign-in." followed by what the network said, such
  as Google Chat's diagnosed cause. It stays until the user acts. Under it, **Try again** loads the
  step's page again and asks to confirm once every value is there, and a network with another way
  to sign in offers it as a second button, which leaves this login and starts that one: Google
  Chat's **Paste from desktop** opens "Paste from a desktop browser". The core names that flow in
  the step's response (`fallback`). While the failure is shown, the step does not ask to confirm
  by itself. A failed submit ends the login in the core, so Try
  again, and Continue while the failure is shown, start a new login of the same flow before
  submitting. This holds for every network with a cookie step.
- With a cookie step's submit, the webview sends the names, never the values, of the cookies it
  holds for each of the step's cookie domains and for the page's host, in a field of its own
  (`io.most.cookie_names`). The core logs them with the submit and removes the field before the
  network sees the values, so a failed sign-in shows which cookies were missing or on the wrong
  domain.

The block's **Details** shows the raw text behind the message (the full error or the step's
instructions), **Copy** copies both, and **Settings → Developer → Logs** provides the network filter. A call that takes more than 45 seconds says it is taking longer
than usual.

## Several accounts per network

One network can have several accounts on one device, for example two WhatsApp numbers or two
Telegram accounts.

- Each login is its own bridgev2 user login of the one bridge for that network, and its own
  `most_account` (`<network>:<login id>`). Its conversations, items and health badge belong to it.
- The same chat seen from two accounts (a group both numbers are in) is two conversations, one per
  account, because bridgev2 keys portals by the receiving login. Google Chat's spaces are the
  exception: its connector keys them without a login, so a shared space is one conversation (see
  [chat-networks.md](chat-networks.md#google-chat-p1)). A reply goes out through the
  account the conversation is on. Notifications from a network with several accounts name the
  account, for example "WhatsApp · +421 900 000 000".
- People grouping sees one identity per network user, whichever account saw it, so the same
  contact writing to both accounts is one person with two conversations. Each account's own user is
  the user, like a single account's: both count as self.
- Accounts groups saved accounts by type (see [Accounts page](#accounts-page)). Each
  network's **Add account** opens its sign-in methods. Logging in a different account adds it beside
  the existing ones and never logs them out (see [safety.md](safety.md)). Logging in the same account
  again replaces this device's link to it, which the sheet says. The Meta pacing rule still
  applies: add Meta sessions one at a time, days apart.
- Each account has its own notification channel (named after the network and the account), so two
  WhatsApp numbers can ring differently. A network with one account keeps its single channel.
- Telegram's app keys (`api_id`, `api_hash`) are per device, not per account; every Telegram
  account on the device uses them.
  When adding Telegram for the first time, saving the app keys opens the Phone and QR sign-in
  choices supported on this device. The account appears after sign-in. Saving app keys from an
  existing account's settings returns to those settings.

## Accounts page

The Accounts page (reached from Settings → Accounts, the hub's "…" menu and the channel rail's **+**)
groups saved accounts by type, with expandable sections such as **Chats**, **Email**, **Calendar**
and **Photos**. Only populated sections are shown. Sections start collapsed and show their row
count. A section also indicates if any of its accounts need attention. Within each section,
accounts are sorted by network name and then account name. Disconnected accounts stay in the
section with their status. Each account row opens its settings, where recovery actions are
available. Networks with no saved accounts appear in the add picker. **Global settings** opens the
default chat history and GitHub inbox sync controls.

A verified paired copy of the same provider account appears as a history source below its local
account. The local row opens its settings. Each history source opens that device's saved history
status and Device Sync settings. A history source with a recognized provider and no verified local
match has its own read-only row in that provider's category. **Paired device history** lists
sources with unrecognized providers. A matching name, email address or phone contact alone cannot
combine the rows.
For Google Chat, Instagram and LinkedIn, a uniquely matching imported setup row can also
list that paired history source. The setup row still shows **Needs sign-in** and the source
still opens its read-only history status.
Back or Close from account settings or paired history keeps the expanded sections and returns to
the same Accounts list position. This applies to the standalone page and the Accounts section of
wide Settings.

The expandable **Imports** section holds supported provider imports, earlier standalone file
imports, Google Photos Takeout and **Mux** archive import and export. Each provider import opens
the importer for its owning account and identifies that account when several rows share a
provider. The importer offers guided
browser setup, file selection and recovery. The row displays its current status, such as **Not set
up** or **Watching export folder**. **Settings → Import** also opens initial Takeout setup and Mux
archive restore.

If device setup is unfinished, expand **Finish setting up this device** to see its remaining
steps.

- The floating **Add account** button puts networks with no configured accounts first. Both
  groups are sorted by network name and show their configured account counts. Choosing a network
  opens its existing sign-in or source setup.
  Sources with one account keep their existing setup and restore-access rules. After a supported
  sign-in, the optional import shortcut opens Accounts.
- Tapping an account opens its account settings, including a **Network settings** section for
  settings that apply to all accounts on the network. Google Photos opens its own settings page.
- A supported account has a **Stories** switch in its account settings. It starts off, including
  for existing accounts. The switch affects that account’s Stories, Status and tray Notes. Graph
  and the relevant Graph source must also be on. See [Stories and statuses](graph.md#stories-and-statuses).
- An account that needs attention keeps its existing recovery action. For Google Photos,
  **Sign in again** opens the Takeout browser and a successful sign-in resumes its export.
- Startup errors and failed phone background checks can appear above the list. Diagnostic logs
  are in **Settings → Developer → Logs**, where the network can be selected as a filter.

### Device locator accounts

**Add account** includes Apple Find My. It connects the devices listed for your Apple Account.
**Open Google Find Hub** on the Accounts page opens Google's own account chooser in the system
browser. Select your Google account there to view and manage its devices. The sheet shows known
Google account addresses from the active Mux profile as a reference. This browser action does not
add an account or sync devices in Mux. See [Find devices](find-devices.md).

Previously saved manual devices keep their reported status, optional map point and saved time.
A saved point is a snapshot. The provider page is where you check the device's current location
and status.

On desktop Chrome, **Mux Finder capture** can copy the visible text that you select for one device
from the provider's dashboard. To try the companion from source, open Chrome's Extensions page,
turn on Developer mode and load the `out/app/finder-browser` folder unpacked. While signed in on
the provider page, select one device's name and status, open the extension and review the text
before copying. In Mux, open the corresponding previously saved manual device, choose **Edit**,
and tap **Paste browser capture**. Review the fields before saving. You can also paste a coordinate pair
or a Maps link with explicit coordinates into the map point field. The companion reads the active
selection when you invoke it and uses no background connections. Mux opens the providers only
when you choose to open them.

### Sign-in methods

Adding an account never shows the methods inline. It opens a sheet listing the network's methods with
the recommended one first, marked **Recommended**, with a one-line reason. The recommendation comes
from the core's network list (each flow has `recommended` and `reason`):

| Network | Recommended | Why |
|---|---|---|
| WhatsApp | QR code | Most reliable |
| Telegram | QR code | Most reliable; no code by SMS |
| Messenger | Cookies (sign in on the web) | Least likely to be flagged |
| LinkedIn | Cookies; "Email and password (may not work)" is listed second | Most reliable |
| Slack | Browser | Works with every workspace's sign-in |
| Reddit | Browser | The only method; sign in on Reddit's own page |
| Matrix | Password, with a username, Matrix ID or email; Single sign-on is listed second | Works on most servers; no username needed when the server accepts email |
| Signal | Link as a device (QR code), the only method | Your number stays on your phone |
| Google Messages | Google account, the only method | The only method Google accepts; you confirm with an emoji on your phone |
| Discord | QR code; Browser is listed second and Token (advanced) last | No password typed here; you approve it in the Discord app |
| X | Browser, the only method, then the X Chat passcode | Signs in on x.com itself; nothing to copy |
| LINE | QR code; Email and password is listed second | No password typed here; you approve it in the LINE app |
| Google Chat | Browser; Paste from a desktop browser is listed second | Nothing to copy; you sign in on Google's own page |
| Instagram | Browser (sign in on instagram.com), the only method | Least likely to be flagged; Instagram's own checks run on its page |
| Gmail | App password, the only method | No Google Cloud project needed |
| IRC | Bouncer (soju, ZNC); then Libera.Chat, OFTC and Other server | Keeps history while the phone sleeps |
| Outlook | Sign in with Microsoft, the only method, after the client ID of the user's own app registration ([outlook-setup.md](outlook-setup.md)) | Microsoft no longer accepts app passwords for IMAP |
| XMPP | JID and password, the only method | The only method; your JID and password |
| Bonjour | Set up (a nickname and when it runs), the only method | No account: pick the name people on your Wi-Fi see |
| GitHub | Personal access token; Sign in with GitHub (device flow) is recommended instead once an OAuth App client ID is saved | No GitHub app needed / Fewer steps; your GitHub client is already set up |

The sheet repeats the network's warnings and notes (the Meta pacing rule for WhatsApp, Messenger and
Instagram, the Google Messages
pairing note, Signal's linking steps: Signal → Settings → Linked devices → Link a new device, up to 5
linked devices, Google Chat's warning that the session is the whole Google account's and to use a
secondary account if there is one)
and, when the network already has an account, that logging in the same account again replaces this
device's link to it.

### Network settings

Each account's **Network settings** section contains options shared by that network:

- **Notifications:** a shortcut to the network's Android notification channel.
- Options the core supports for that network. They are kept in `settings.json` and take effect the
  next time `mux` starts:
  - Slack: **Mute channels by default** (on by default; DMs and mentions still notify).
  - LinkedIn: **Conversations to sync**, how many recent conversations a sync fetches.
  - Matrix: **Private read receipts** (off) and **Mute large rooms by default** (on) (see
    [matrix.md](matrix.md#network-settings)).
- Telegram: how the connection is kept alive (see
  [chat-networks.md](chat-networks.md#telegram-keepalive)) and the app keys setup.
- **Background:** any failing [background check](#background-checks-android), inline as on Accounts;
  nothing while every check passes.

### Account settings

Each account has a settings screen with:

- **Label:** a name for the account that replaces the network's account name on Accounts and in
  notifications. Empty restores the network's name.
- **Notifications:** **On** or **Muted** (no notifications from this account; messages still
  arrive), and a shortcut to the account's Android notification channel where it has one.
- **Incoming calls** (accounts on a network that can ring, see the `incoming_calls` capability in
  [networks.md](networks.md#capabilities)): a switch, on by default, that rings full screen when
  someone calls this account (see [chat-networks.md](chat-networks.md#incoming-calls-p1)). It is
  apart from **Notifications**: a muted account's calls still ring while it is on.
- **Contacts sync**:
  - chat accounts: the account's directory sync, Off, On demand or Weekly, with its status, budget
    use and **Remove synced contacts** (see [directory.md](directory.md#sync-modes) and
    [views.md](views.md#contact-settings)). The LinkedIn and Messenger file imports have separate
    entries under **Settings → Import** (see [Data exports](data-exports.md));
  - address-book accounts: Off, On demand or Weekly, once the core offers it; until then the row
    says it syncs automatically.
- **Servers** (Discord accounts only): the account's guilds, by name, each with a switch that
  bridges it (see [chat-networks.md](chat-networks.md#discord-p1)). All are off until the user turns
  one on. A change takes effect when the account next connects; after any change the section offers
  **Reconnect now** once. While the account is not connected the section says so instead of a list.
- **Team activity** (GitHub accounts only): one block per organisation the user is in, with
  **Mute team-only activity** and, when GitHub lists the user's teams, a checkbox per team, plus
  **Refresh teams**. Muted threads stay in the Inbox and arrive silently. A change applies at once.
  [GitHub team activity](github.md#team-activity)
- **People from GitHub** (GitHub accounts only): the people pass's status, **Sync people** (Daily,
  Weekly, Monthly or Manual) with **Sync now**, **Include org members who never contributed with
  you**, and one switch per organization, on by default, each with **Forget** (see
  [github.md](github.md#people-settings)). A change applies at once.
- **Encryption** (Matrix accounts only): the device ID and fingerprint, whether the device is
  verified, the restored key backup, and the recovery key field with **Verify** (see
  [matrix.md](matrix.md#verification-and-key-backup)).
- **Encrypted chat history** (linked Messenger accounts on Android and Mac): **Restore encrypted chat history**, which
  shows whether the account has a Secure Storage PIN backup and the PIN attempts Messenger reports left,
  then a six-digit PIN field with one **Restore** per attempt (see
  [chat-networks.md](chat-networks.md#messenger-encrypted-history)). The dialog warns that Messenger
  limits PIN attempts. With 2 or fewer attempts left, **Restore** stays disabled until the user
  ticks "I understand history may be lost". After enrollment the row shows the restore's progress
  (chats done of total, messages restored, the current status) with **Stop** or **Resume**.
- **Bitchat** (the Bitchat account only): Bitchat's switch, mode, nickname, peers in range and
  **Forget identity** (see [bitchat.md](bitchat.md#what-the-user-sees)).
- **LocalSend** (the LocalSend account only): LocalSend's switch, mode, alias, "Visible to nearby
  devices as <alias>", devices nearby and fingerprint (see
  [localsend.md](localsend.md#what-the-user-sees)).
- **KDE Connect** (the KDE Connect account only): its switch, mode, device name, devices with Pair,
  Accept, Reject, Ping and Unpair, Add by IP address and **Forget identity** (see
  [kdeconnect.md](kdeconnect.md#what-the-user-sees)).
- **Info:** the login ID, the network, when it was added, its state and since when, and its last
  error.
- **Actions**, each something the core can do safely:
  - **Reconnect:** connects the account again with a fresh client, which also catches up on
    chats. A second tap while it runs does nothing more.
  - **Log out:** clears the remaining connector credentials for the selected stopped Instagram
    sign-in on this device after its primary session has ended. The account, its saved chats,
    contacts, and local media stay available. The user confirms the action in account settings.
    Other devices and separately opened browser sessions keep their own sign-ins.
  - **Log in again:** opens the sign-in methods. Signing in to the same account reuses this
    account's chats and data. From a retained Instagram account, use the same Instagram identity.
    On Android, reconnecting Messenger puts the Messenger or Facebook browser method that already
    has the linked account first and marks it **Already signed in**. Open that site and confirm the
    linked account. The browser uses the sign-in already available inside mux. If the site asks for
    a password, account selection or a security check, finish it on that site. Both browser methods
    remain available.
  - **Remove account:** removes the account from this device only. It never logs out or unlinks the
    session on the network (see [safety.md](safety.md)): the network still lists this device (for
    example under WhatsApp's Linked devices) until the user removes it there. The account's
    conversations and messages are deleted from this device. The user confirms twice, and the
    second confirmation says plainly what happens and what does not.

## Account health

- Every account shows a health badge on the Accounts screen.
- A bridge account's badge reflects its bridgev2 `BridgeState`.
- A native source's badge reflects its connection and sync errors.
- The badge is green while connected or syncing, amber while connecting or reconnecting, and red when
  the account is logged out or in error. It names the state in words and says since when it holds.
- A red badge also shows the network's error message, and says when the fix is to log in again.
- A network that failed to start shows the failure on its Accounts card.
- The badge is red exactly while the account [needs attention](#needs-attention), with its reason
  in a few words; a red state the rule does not count (a network installed with no login) is grey.
- A Google Messages account is titled "Google Messages (SMS/RCS)", with "paired via" and the
  Google account as its subtitle, so it does not read as an email account.
- A Slack account is named by its workspace, for example "Slack · Acme", without the user's email
  that the connector adds to the login's name. Each workspace is its own account.
- A Reddit account is named by its username ("Reddit · u/name"). When Reddit no longer accepts the
  stored session cookies, it is red with "log in again" (see
  [chat-networks.md](chat-networks.md#session-renewal-and-health)).
- A Matrix account is named by its Matrix ID ("Matrix · @name:example.org"). When the homeserver
  signs the device out, it is red with "log in again" (see [matrix.md](matrix.md#login)).
- A GitHub account is named by its login ("GitHub · alice"). While rate limited it is amber with
  "Rate limited until <time>"; a rejected or expired token is red with "sign in again" (see
  [github.md](github.md#rate-limits)). A token without the `read:org` or `read:user` scope is red,
  "Needs new permissions", with "GitHub needs new permissions: Sign in again" and **Log in again**
  (state `NEEDS_REAUTH`, see [github.md](github.md#new-permissions)), while its inbox keeps syncing
  and notifying.
- An IRC account is named "<nick> on <network>". While its connection is closed because `mux` is
  not open (see [irc.md](irc.md#battery-and-connection)), it is grey with "Paused while mux is
  closed"; a refused password or certificate is red with "log in again".

## Needs attention

An account **needs attention** when the user has to act for it to work again. The core decides it,
one rule for every screen, and sends it with the account: a reason in a few words and a recovery
action when available. The hub's "…" dot and its **Accounts** count (see
[views.md](views.md#failing-accounts)) and the Accounts page's red rows all show the same accounts.
Open the account to reach the recovery action. While Accounts or an account's settings stay open,
account changes refresh their status from the current Core without navigating away. Subscribe before
reading the initial status, and discard an older read when a newer account change arrives. An event
is a reason to reread Core, not evidence that an account is connected.

- **Logged out by the network**: fix **Log in again**. An account the user deliberately logged out
  of stays listed with **Log in again** and does not add to the attention count.
- **Error**: fix **Reconnect**, where the account can reconnect.
- **Contact sync failed** for Phone Contacts: open the account and tap **Retry sync** to reread
  the phone's address book. A successful sync clears the warning in Accounts and the hub's More menu.
- **Contacts access off**: fix **Use phone contacts**. **Access off** has no button.
- **Not connected for 2 h**: connecting, reconnecting or waiting for the network for more than 30
  minutes, timed from when the core first saw that state since it started; fix **Reconnect**. A
  rate limit is not counted: it ends by itself at the time it names.
- **Google Photos · Sign in to continue the export**: a downloaded part waits for a new sign-in, in
  an export whose links have not expired, and the user did not stop it; fix **Sign in again**,
  which opens the Takeout browser on that export (see
  [google-photos.md](google-photos.md#surviving-a-restart)).

Provider archive sign-in, download, and watched-folder problems appear in **Imports**, on the
owning account's import row and in its import sheet. Import recovery is separate from the chat
account’s connection health and the hub’s failing-account count. A successful folder check
clears the folder warning. An empty folder after a successful check and a confirmed **Waiting
for export** status are normal.

Only an account the user added counts. A network with no account, such as a bridge installed but
never logged in that reports itself not set up, never needs attention. A short reconnect, a green
badge and a grey one (IRC paused) do not either. Each time the set changes, the log lists the
accounts that need attention by account ID, network and reason code.

## Diagnostic log

The core writes one log for itself and every bridge. The app shows it on a **Logs** screen, reached
from **Diagnostics → Logs** in the hub's overflow menu and from **Settings → Developer → Logs**,
where a stuck login or a dropped connection can be diagnosed:

- The log can be filtered to one bridge (WhatsApp, Telegram, Messenger, Google Messages, LinkedIn,
  Slack, Reddit), to the core alone or to the app's own log, and to warnings and errors only.
- A search field keeps only the entries whose message, error or bridge contains the typed text,
  ignoring case.
- Each entry shows its time, level, bridge and message; tapping it shows all its fields.
- A debug switch raises the log detail until the app restarts.
- The visible entries can be copied as text, or shared as a text file: through the system share
  sheet on Android, and saved to Downloads on the Mac. Nothing leaves the device unless the user
  shares it.
- The app's own log is the app process's recent log lines: on Android its own logcat lines, on
  the Mac the app's recent console output kept in memory. Its lines show under **App**.
- On Android, the log also records each change of the phone's state: screen on or off, Doze, power
  saving, charging and the network type.
- Email sync warns about messages it could not store yet, with the account, a count and the error
  class, and about each quarantined unreadable message, with the account, its UID and its size
  (see [email.md](email.md#messages-that-fail-to-store)).
- The log never contains passwords, cookies, tokens or message text.

## Diagnostics

**Diagnostics**, in the hub's overflow menu, is one page with:

- **Performance & battery**, the same page as Settings → Developer → Performance & battery (see
  [diagnostics.md](diagnostics.md#settings--developer--performance--battery));
- **Logs**, the [diagnostic log](#diagnostic-log);
- **Send feedback**, which opens the [feedback sheet](#feedback).

## Feedback

Feedback is a report the user emails to `mux.feedback@smotana.com`. From the feedback sheet the
user sends it from their own email app. From the mux assistant it is sent through the user's own
email account only after the user approves its card (see
[From the mux assistant](#from-the-mux-assistant)). mux never sends a report on its own.

- **Opening it:** on Android, shaking the phone opens the feedback sheet from any screen. It
  also opens from **Diagnostics → Send feedback**. On the Mac it opens from **Help → Send
  Feedback…** in the menu bar and from Diagnostics.
- **Shake:** a deliberate back-and-forth shake: within about a second, at least three changes of
  direction along one axis, each a firm jolt (about 2.5 g of the phone's own movement, gravity left
  out). A single bump, a tap, a phone slid across or picked up from a table, and walking with the
  phone in a pocket do not count, and neither does movement while the phone stays lying flat.
  **Settings → Developer → Shake sensitivity** sets how firm and how many: **Low** (four changes
  of direction, about 3.2 g), **Normal** (the default: three, about 2.5 g) and **High** (two, about
  1.8 g). mux listens for a shake only while its own
  screen is in front and the phone's screen is on and unlocked: never in the background, never
  while the screen is off or the lock screen shows, and never from the background service, so the
  sheet never opens over the lock screen or later on its own. Shaking also does nothing while the
  keyboard is open, while a video plays, while the feedback sheet is already open, or within a
  few seconds of the last shake. **Settings → Developer → Shake to send feedback**, on by default, turns
  it off.
- **The sheet** has a text box for what happened, and these choices:
  - **Screenshot**, the screen as it was just before the sheet opened, on by default when one
    was taken. A shake on Android takes it. Opening the sheet from a menu takes none.
  - **Recent logs**: the newest core, bridge and app log lines. On by default.
  - **Diagnostics snapshot**: the core's diagnostics snapshot (see
    [diagnostics.md](diagnostics.md)), when available. On by default.
  - **App version**: version name, build number, the platform build ID when available, and the git commit.
    Always included.
  - **Device and OS**: maker, model and OS version. On by default.
  - **Network and account health**: for each network, the number of accounts and how many need
    attention, with their reason codes. It holds no account IDs, names or addresses. On by
    default.
  - **Include phone numbers, emails and message text**: off by default. While it is off, the
    report masks phone numbers, email addresses, names and account, chat and contact
    identifiers, and drops message text fields from logs.
- **Preview** lists every file the report will hold, with its size, and shows each file's exact
  text as it will be attached, after redaction.
- **Send** builds one ZIP and opens the system email composer, addressed to
  `mux.feedback@smotana.com` with the subject "mux feedback" and the ZIP attached. On Android
  this is the share-to-email handoff. On the Mac the helper opens the system's email sharing
  service with the ZIP attached. If no composer is available, the ZIP is saved and its location
  is shown so the user can attach it themselves.
- **Redaction:** passwords, tokens, cookies, session keys, API keys, authorization headers and
  similar secrets are always masked in every attached text file, whatever the toggle.

### From the mux assistant

The user can ask the mux assistant to send feedback, for example "send feedback that search is
slow" or "report a bug: the inbox froze". The assistant uses `mux.send_feedback` (see
[mux-ai.md](mux-ai.md#tools-and-approvals)), which only the mux assistant has: MCP clients and
background turns never see it.

- **Same report:** Core builds the same redacted report as the sheet, with the same choices and
  defaults: recent logs, the diagnostics snapshot, device and OS, and network and account health
  are on, and personal data is off. The app version is always included. The report holds
  `report.txt` (the user's text, the version and what is included), `app.json`, and, when chosen,
  `device.json`, `health.json`, `diagnostics.json` and `logs/core.log`. Core has no app log and no
  screenshot, so `report.txt` says the app log is not included and the screenshot is listed as
  unavailable. Device and OS hold what Core knows: the OS and architecture, and the power and
  network state the app last reported.
- **From the user's own account:** the report goes from one of the user's email accounts that can
  send in the current profile, chosen by the user. If the user has not named one, or names one
  that cannot send, nothing is sent and the assistant lists the accounts that can send so the user
  picks one.
- **Delivery:** the files are zipped under a `mux-feedback/` folder and attached to an email to
  `mux.feedback@smotana.com` with the subject "mux feedback" unless the user gave another. It
  goes through the normal email send path and outbox, like any email the user sends.
- **Approvals:** reports follow **Send messages and replies**. With Allow the assistant can send
  a masked report when asked. To include personal data, set the group to Ask and review the
  report. The card names the recipient, from account, the user's text, included parts, log line
  count and time span, and attachment size. The report sent is exactly the one the card describes.
- **Request:** the assistant selects this tool for the user's request to file a report. The
  authenticated turn's grants, approval policy, and exact report and from-account checks apply.
- **Outcome:** the assistant reports what happened: sent or queued, with the message ID (queued is
  not delivered), declined, or not approved.

## Background checks (Android)

The Android app checks the battery and background settings the core needs to stay connected. There is
no separate screen for them: a check that fails shows inline, as a warning row at the top of Accounts
(and in each network's settings) with a button to the setting that fixes it. A check that passes
shows nothing.

On Samsung One UI it checks:

- Battery for `mux` is set to **Unrestricted**: battery optimization is off and background activity
  is not restricted.
- `mux` is in **Never sleeping apps** (Battery → Background usage limits).
- "Put unused apps to sleep" is off, or `mux` is exempt.
- "Remove permissions if app is unused" is off.

On every Android device, Samsung included, it also checks:

- Notifications are allowed, so messages can alert.
- Data Saver does not restrict `mux`'s background data.
- Full-screen notifications are allowed, so an incoming call can show over the lock screen
  (Android 14 and later).

On other devices the battery check is named after Android's own setting (battery optimization off,
background activity allowed), and the two One UI sleeping-app checks are left out.

Each failing check shows a button that opens the setting that fixes it. When the exact
settings page cannot be opened on this device, the button opens the closest page that can, such as
the app's battery or info page.

One UI does not let apps read Never sleeping apps or "Put unused apps to sleep". Those two show as
"check by hand" warning rows until the user marks each one done after checking it, with **Mark
done**. The mark is kept on the device; once marked, the row no longer shows.

Each One UI check gives numbered steps, including the path through Settings for when its button
opens a different page:

- **Unrestricted:** tap the button, allow mux to always run in the background if Android asks, or
  choose Unrestricted on mux's Battery page (Settings → Apps → mux → Battery).
- **Never sleeping apps:** the button opens Never sleeping apps, or else Background usage limits or
  the Battery page. The list starts empty: tap + (Add apps), tick mux and tap Add. If mux is in
  Sleeping apps or Deep sleeping apps, remove it there.
- **Put unused apps to sleep:** the button opens Background usage limits, or else the Battery page.
  Turn the switch off, or keep mux in Never sleeping apps.

Each of these two One UI checks also has a button to the Battery page, one tap from Background usage
limits.

Anything else One UI is found to need is added to the background checks.
