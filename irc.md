# IRC

IRC is a chat network (P1, at the user's request). `most` connects to IRC servers itself, either
directly (Libera.Chat, OFTC or any other server) or through the user's own bouncer (soju or ZNC).
Channels and private messages (queries) become conversations, and nicks become identities.

## Why its own connector

| Option | Verdict |
|---|---|
| mautrix/irc (bridgev2, AGPL) | Has no release and calls itself "very early stage" (November 2026) |
| matrix-appservice-irc, heisenbridge | Server-side Matrix bridges (TypeScript, Python); `most` has no homeserver |
| **`most`'s own bridgev2 connector on ergochat/irc-go** | **Chosen.** IRC is simple and open, irc-go (from the authors of the Ergo server) has the most complete IRCv3 support of the Go libraries, and a bridgev2 connector gets `localmx`'s conversations, items, backfill, receipts and typing for free |

The connector is `irc` in the core (`core/networks/irc`), like Reddit's (see
[chat-networks.md](chat-networks.md#reddit-p1)). It uses irc-go's `ircevent` connection (TLS, SASL,
capability negotiation, batches, keepalive, reconnection) and `ircmsg` parser. irc-go is ISC,
and `ircevent`, which descends from thoj/go-ircevent, is BSD-3-Clause. Both are compatible with the
AGPL. It is pinned in `deliverable/deps.lock`.

## Accounts and login

Each login is one account, `irc:<nick>@<server>` (for a bouncer, `irc:<username>@<bouncer>`), named
"<nick> on <network>", where the network is the server's `NETWORK` name (for example
"matus on Libera.Chat"). Several accounts can run at once, on different servers or with different
nicks.

The sign-in methods, each one user input step in the generic login UI (see
[login-and-health.md](login-and-health.md#sign-in-methods)):

| Method | Server | Fields |
|---|---|---|
| **Libera.Chat** | `irc.libera.chat:6697`, TLS | Nick; sign-in (SASL password, SASL client certificate, or none); account name (optional, the nick by default); password; channels |
| **OFTC** | `irc.oftc.net:6697`, TLS | Nick; sign-in (NickServ password, client certificate, or none; OFTC offers no SASL **[unverified]**); password; channels |
| **Bouncer (soju, ZNC)** (recommended) | The user's bouncer: host, port, TLS | Username; password; nick (optional); stay connected |
| **Other server** | Host, port, TLS | Nick; sign-in (SASL password, SASL client certificate, client certificate only, NickServ password, server password, or none); account name; password; channels |

- **Recommended:** the bouncer, "Keeps history while the phone sleeps". Without one the method list
  still offers every server.
- **Channels** are typed comma- or space-separated (`#libera, #most`); a missing `#` is added.
  `most` joins only these and the channels the user later joins from New conversation. On a bouncer
  the bouncer's own channels are used and none are joined.
- **Client certificates** (SASL EXTERNAL, and OFTC's and other servers' CertFP) are pasted as one PEM
  text holding the certificate and its private key, in a second step that only appears when a
  certificate method was picked. The user registers the certificate's fingerprint with the network's
  services first (on Libera.Chat `/msg NickServ CERT ADD`), from another client.
- **TLS** is on by default, on port 6697. Plain text (port 6667) is offered only by Other server and
  Bouncer, labelled "Plain text (not private)".
- **Stay connected** is a choice of **While most is open** and **Always (uses more battery)**. The
  default is Always for a bouncer and While most is open for a server (see
  [Battery](#battery-and-connection)). The direct methods offer it too.
- The login connects once before the account is saved, so a wrong password, a refused certificate or
  an unreachable server is shown on the login screen (see
  [login-and-health.md](login-and-health.md#login-errors)). SASL failures say "The server refused
  the password or certificate (SASL)". A nick that is in use is not an error: the server's nick is
  used and `most` asks for the chosen one again at each keepalive.
- Logging in again with the same nick and server (or bouncer username) replaces the login and keeps
  its conversations, so it is how the user changes a password, channels or the connection choice.
- **Credentials** (password, certificate and key) are kept in the login's data in the bridge
  database, like other bridges' session data (see [data-model.md](data-model.md#secrets)). They are
  never logged: the connector logs commands, never lines it sends.

### Bouncers

IRC servers keep no history, so a phone that sleeps misses what was said. A bouncer is a server the
user runs (or rents) that stays connected and keeps the history; `most` connects to it as a client.

- **soju** with `soju.im/bouncer-networks`: the login lists the bouncer's upstream networks
  (`BOUNCER LISTNETWORKS`) and opens one connection per network, authenticating as
  `<username>/<network name>`, the way soju's other clients do **[unverified]** on a real soju. One account then covers every network
  on the bouncer; each network's conversations and identities stay apart. Networks the user adds to
  soju later appear after logging in to the bouncer again.
- **soju** without that extension, and **ZNC**: one connection, with the username as typed. For ZNC
  that is `<user>/<network>`; another ZNC network is another account.
- Bouncers are signed in with SASL PLAIN when they offer it, and otherwise with the server password
  (`PASS`); the login finds out which on its first connection and keeps the answer.
- **History:** soju's `chathistory` gives the backfill described below. ZNC's `znc.in/playback`
  module replays what was said since the account last connected (`PLAY * <time>`). Without either,
  ZNC replays its buffer on connect; messages already stored are recognised and not repeated.
- **Read state:** with `draft/read-marker` (soju), marking a chat read in `most` sends `MARKREAD`, and
  a chat read in another client is marked read here too.

## Battery and connection

IRC is connection-based: nothing arrives unless a TCP connection stays open, and the server drops a
client that does not answer its `PING` within a few minutes. Keeping it open costs battery on
Android:

- the foreground service stays up for it (it is already up for the other chat networks), and the
  shared keepalive wakes the CPU about once a minute to send one `PING` on each open IRC connection
  (see [chat-networks.md](chat-networks.md#telegram-keepalive)); a `PING` unanswered within 8 s
  reconnects that connection, as for Telegram;
- every message in every joined channel wakes the radio. Busy channels on a direct connection can
  wake the phone many times a minute, which is the main cost. The cost per night with the screen off
  is **[unverified]** and is measured on the test phone from Settings → Battery & background.

So by default:

- **Direct connections stay open only while most is open** (While most is open). When the grace
  period after `most` leaves the screen ends (3 minutes by default; see [battery.md](battery.md#nearby-features-after-leaving-the-app)), each
  connection sends `QUIT` and closes; it opens
  again, joins its channels and catches up when `most` returns. While closed the account shows grey
  "Paused while most is closed", not an error. Messages sent while it was closed are missed, unless
  the server offers `chathistory`.
- **Bouncer connections stay open always** (Always), because the bouncer keeps history and a
  connection to it carries only what the user's channels say. The user can choose While most is open
  for a bouncer too; the bouncer then fills the gap on return.
- Always on a direct connection is allowed, with the battery warning in its label.
- Until the app first reports `app.visible` after the core starts, `most` counts as not open. The
  Android app reports it on every resume and pause; the macOS app must report it too before While
  most is open works there.

## IRCv3

The connector requests these capabilities; each is used only when the server acknowledges it:

| Capability | Use |
|---|---|
| `sasl` | SASL PLAIN or EXTERNAL at login |
| `server-time` | Message times from the `time` tag instead of arrival |
| `message-tags`, `batch` | Message IDs (`msgid`), replies, reactions, typing, and history batches |
| `echo-message` | The server echoes what the user sent; a send waits up to 10 s for its echo, so its ID and time are the server's, and the echo is not stored twice |
| `away-notify` | The server reports away changes of nicks the user shares a channel with, instead of the client polling `WHO`; the state is kept for the connection and not shown yet |
| `account-tag`, `extended-join` | The services account of a sender, kept as the identity's username |
| `chghost`, `multi-prefix`, `userhost-in-names` | Accurate hosts and member lists |
| `draft/chathistory` (or `chathistory`) | History backfill (below) |
| `draft/read-marker` | Read state with the bouncer |
| `soju.im/bouncer-networks` | One account for every network on a soju bouncer |
| `znc.in/playback` | ZNC's replay since the last connection |
| `invite-notify`, `setname`, `labeled-response` | Not needed; not requested |

Client tags are sent only where the server allows them (its `CLIENTTAGDENY` does not deny them):
`+draft/reply`, `+draft/react` and `+typing`.

## History

With `chathistory` the conversation's history comes from the server, within the shared human-like
backfill limits (see [chat-networks.md](chat-networks.md#localmx)):

- a channel or query seen for the first time loads its latest messages (`CHATHISTORY LATEST`);
- after a reconnect, each conversation catches up from its last stored message
  (`CHATHISTORY AFTER`), and the bouncer's or server's list of conversations with recent activity
  (`CHATHISTORY TARGETS`) opens queries that started while `most` was away;
- scrolling up loads older messages (`CHATHISTORY BEFORE`).

Without it, a conversation starts empty when it is first joined and has gaps for the times the
connection was closed. Every message has a stable ID: the server's `msgid`, or else one made from
its time, sender, target and text, so a replay never adds a message twice.

## Conversations

- **Channels** are group conversations, named by the channel (`#most`), with the topic as their
  description. They **start muted** on this device, like Slack's channels; the user unmutes the ones
  they want notifications from. Members are added as they speak, not from the full member list,
  so a large channel does not create thousands of identities; the member count is the server's.
- **Queries** (private messages) are 1:1 conversations with the nick. They start unmuted.
- **Notices** from a nick, such as NickServ's, go to that nick's query. Notices and numerics from
  the server itself are written to the diagnostic log only.
- When the user is kicked from or leaves a channel elsewhere, its conversation stays, and `most`
  does not rejoin it until the user joins it again.
- **Starting chats:** New conversation starts a query with a nick, and sends nothing until the user
  sends a message. Typing a channel name (`#name`) joins that channel, at the user's tap. `most`
  creates no channels on purpose, but joining a channel that does not exist creates it on most
  servers.

## Identities

- An identity is one nick on one network, keyed by the network and the nick in the server's case
  mapping (`irc.libera.chat/alice`), named by the nick. On a bouncer the network is the upstream
  network's host.
- With `account-tag` or `extended-join`, the nick's services account is kept as the identity's
  username. IRC has no phone or email keys, so IRC identities join persons only by a name
  suggestion or a manual merge (see [people.md](people.md#merge-rules)).
- A nick change makes the new nick a new identity, and an open query stays with the old nick.
- The user's own nick on each server is the user (self).

## Capabilities

- Text, `/me` actions (shown as actions) and notices arrive. IRC formatting (bold, colours) is
  stripped.
- The user sends text and, by starting the message with `/me `, actions. Each line of a message is
  one `PRIVMSG`; a line longer than the server allows is split at a word boundary. Media and files
  are not sent ("IRC can't send files"); incoming links are shown as text with link previews as on
  every network.
- Replies and reactions (any emoji) arrive and are sent with `+draft/reply` and `+draft/react`,
  where the server allows client tags. Elsewhere replying sends a plain message and reacting is
  hidden.
- Typing notifications both ways with `+typing`, subject to the Incognito and typing settings.
- Marking read sends `MARKREAD` only with `draft/read-marker`; IRC has no read receipts otherwise,
  so IRC messages never show "read". Incognito withholds `MARKREAD`.
- Edits and deletes are not offered: IRC has no edit, and message redaction is a draft that few
  servers support.

## Safety

- `most` sends to IRC only what the user typed, tapped or scheduled, plus the protocol itself:
  registration, capability negotiation, SASL, `PONG`, keepalive `PING`, `JOIN` of the user's
  channels, `QUIT` on pause, the chathistory, playback and read-marker commands above, and, for the
  NickServ method only, one `IDENTIFY` to NickServ after connecting. Echoes of `IDENTIFY`, which
  carries the password, and of commands to ZNC's `*` modules are never stored as messages.
- It answers no CTCP requests (no `VERSION`, `TIME` or `PING` replies), so it does not reveal the
  client. Its real name is the nick, and its `QUIT` message is "Leaving".
- It never registers nicks or channels, never changes channel modes, and never kicks, bans or
  invites.
- Broadcasts never send on IRC (see [outbound.md](outbound.md#ban-safety)): the same text sent to
  many nicks looks like spam and gets the user banned from the network.

## Tests

The Go tests run against a fake IRC server in the test (no real network): registration with TLS,
SASL PLAIN and EXTERNAL and their refusal, joining channels, channel and query messages, `/me`,
`server-time`, echo-message, reactions and replies, typing, chathistory backfill and catch-up,
`MARKREAD`, a soju bouncer with two networks, a ZNC-style replay without duplicates, the keepalive and
its reset, and the pause while `most` is closed. Shared tests cover the app's IRC label, colour and
icon.
