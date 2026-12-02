# Shopping

Shopping (P1, phase A, at the user's request) follows orders, returns, refunds, store and
marketplace messages and price watches, built entirely from the emails and texts already on the
device. It is part of [Tracking](tracking.md): the same source, detection pipeline, authentication
gate, store, backfill and lookback. The research behind it, and the later phases (store app
notifications, official APIs, data-export imports), are in
[plan/networks-catalogue.md](plan/networks-catalogue.md#10-shopping-researched-2026-11-24-not-built).
Nothing is scraped from any store's site, and nothing is ever sent.

## Kinds

Shopping adds four Tracking kinds:

| Kind | What it is | Sidebar |
|---|---|---|
| `order` | one order from one store: its confirmation, shipping and delivery notices, invoices and receipts, cancellation, returns, refunds and seller messages | **Shopping → Orders**, or **Returns** while a return is open |
| `pricewatch` | one watched product's price-drop alerts (Keepa, camelcamelcamel) | **Shopping → Price watch** |
| `listing` | one marketplace conversation per ad and person (Kijiji, Craigslist), from the site's relayed reply emails | **Shopping → Marketplace**, beside Facebook Marketplace |
| `delivery` | a parcel, as before | **Shopping → Deliveries** |

## Orders

- **One chat per order**, keyed by its store and order number (`order:<store>:<number>`). It gathers,
  as their own email and text bubbles (see [tracking.md](tracking.md#what-is-in-a-chat)), every
  email of the store that names the order: confirmation, shipped, delivered, invoice or receipt,
  cancellation, return, refund and seller messages.
- **Its parcels stay deliveries**, each its own item with its own chat and stage. A delivery whose
  order number is the order's belongs to it; the order card lists its parcels. A delivery with no
  order email stands alone, as before.
- **Card:** the store, the order number with Copy, the order date, the items (name and quantity
  where given), the total with its currency, each parcel with its carrier and stage (tap to open
  its chat), the status (Placed, Shipped, Delivered, Cancelled, Return started, Return label,
  Return received, Refunded, Replacement), the refund amount, and the return-by date. A dated IKEA
  order notice contributes its explicit **Estimated delivery date**, including when the value is on
  the line below the label. The order shows that date even before it has a parcel number. An explicit
  clock range on the next line is shown in the delivery's local time. A date without a clock range
  stays date-only. Conflicting dates omit the estimate, and conflicting clock ranges keep the date.
  In an IKEA delivery confirmation, general Click & Collect instructions and a tracking link are
  informational. A separate notice that explicitly confirms collection or shipment still advances the
  order’s status.
  A parser update checks the locally stored Tracking window again, so saved notices also gain the estimate.
- An order keeps the status its emails give it; it is never marked completed because its order
  date or expected day has passed. A shop's stage notice without a tracking number (such as "out
  for delivery") advances the order itself. The newest such notice is also the order's current
  parcel stage, which its Live Update follows (see [tracking.md](tracking.md#what-gets-one)), so
  a later box of a several-box order still gets its own out-for-delivery day.
- **Title:** "🛍️ <Store>: <first item or Order number>". Collapsed: store and item · status ·
  total, and the parcels' mini stage graph when it has one parcel.
- **Merging:** the order email and the carrier's emails meet through the existing rules (see
  [tracking.md](tracking.md#merging)): the tracking number joins the parcel, and the parcel's order
  number joins the order; a carrier reference that is the order number does too.
- **Archived:** an order is archived 30 days after its last update or delivery, unless a return is
  open; a food or grocery order the next day.

## Returns and refunds

- **Detected:** return started ("your return has been created", "return request"), return label
  ("drop off by", "return label", "QR code"), return received ("we've received your return"),
  refund issued ("refund of CA$23.45", "has been refunded"), and replacement ("replacement order").
- **Return window:** the return-by date the store states ("return by", "eligible for return
  until", "return window closes"). Without one, a known store default from the delivery day,
  marked **estimated** on the card: Amazon 30 days, Walmart 90, Costco 90, Best Buy 15, Target 90,
  Canadian Tire 90, IKEA 365 **[unverified: the stores' policies vary by item]**.
- **Returns** in the sidebar lists orders while a return is open (started, label, received and not
  yet refunded).
- **Reminder:** "Return window closing" three days before the return-by date, off by default.

## Stores

Markup first (schema.org `Order`, `ParcelDelivery`, `Invoice`), then the store's sender domain and
its template rules, behind the same [authentication gate](tracking.md#the-authentication-gate):

- **Big stores:** Amazon (.ca, .com), Walmart, Costco, Best Buy, Target, Canadian Tire, IKEA.
- **Marketplaces:** eBay, Etsy, Vinted, Poshmark.
- **Cross-border:** AliExpress, Temu, Shein, with their long-haul tracking numbers: Cainiao
  (`LP` and 14 digits), YunExpress (`YT` and 16 digits), 4PX (`4PX` and 11 to 15 digits) and Yanwen
  (S10 numbers ending `YP`), each with its carrier's tracking page.
- **Shopify stores:** one rule set for Shopify's standard order and shipping templates, whatever
  the shop: an email is Shopify's when its HTML loads Shopify's assets (`cdn.shopify.com`) or links
  a Shopify order-status page, or its headers name Shopify **[unverified: the header names]**. The
  shop is the sender's display name; the order is "Order #1001"; items are "Name × 2".
- **Food and groceries:** Instacart, Uber Eats, DoorDash, SkipTheDishes. Their orders are short-lived:
  archived the next day, and never rides.
- **Payments:** PayPal and Klarna receipts ("Receipt for your payment to <merchant>"). A receipt
  joins the order of the same merchant (the names match), the same total, within three days; with
  no such order, it is an order of its own.
- **Price watches:** Keepa and camelcamelcamel price-drop alerts, one item per watched product, with
  the price now and the target. Optional: **Price watches** in Tracking's settings, off by default.

- **Any other shop:** an order number from another sender is an order only when something is
  shipped or picked up (a shipping or delivery address, "shipped", a tracking number, pick-up).
  Domain renewals, subscriptions, tickets and permits carry order numbers too and are not
  shopping. A personal mailbox (Gmail, Outlook, iCloud and the like) is never a shop. Shops that
  send through Shopify's mail domain are told apart by their names, so two shops' "#1001" stay apart.
- **Where the order number is:** a labelled number ("Order #", "Order number:"), for a known store
  also a bare one in the subject ("Your Example.ca order 1180012345 is confirmed!"), and an order
  parameter in a link (`?orderId=…`), in the HTML or written out in the text, for shops whose
  buttons go through a click-tracking redirect. "Order … is confirmed" is Ordered.
- **Bodies:** a text/plain part that is the HTML source again (some shop templates send their
  markup as both parts) is read as the HTML part's text, never as markup.

Fixtures for every store are fictional.

## Store and marketplace messages

- **Seller messages:** Amazon's buyer–seller messages (relayed from `marketplace.amazon.*`), eBay
  member messages and Etsy shop messages join the order they name, as their email bubbles.
- **Kijiji and Craigslist:** each relayed reply email belongs to one `listing` chat per ad and
  person (`listing:<site>:<ad>:<person>`), a Marketplace thread, never merged into People.
- **Read-only:** `mux` never answers on its own. A message with a reply address offers **Reply by
  email** (it opens the email thread, where the user writes), and a site link offers **Reply in
  <site>**. Nothing is sent automatically.

## Chat pictures

An order's, a parcel's and a listing's chat, and its row in the hub, show the product pictures of
its emails, from email only:

- **Which pictures:** the schema.org items' `image` first, then the pictures in the item rows: an
  image whose alt text names an item, or whose nearest enclosing block with text (its cell, row or
  list item) holds an item's name or a price, and is short enough to be one item's row rather than
  the whole email's layout. Logos, banners, spacers, social icons, buttons, rating stars and tracking pixels never
  count: an image smaller than 48 px or wider than 600 px is none, and neither is one whose address,
  alt text, class or id says logo, banner, spacer, pixel, icon and the like.
- **One item** fills the picture. **Two** split it, **three** are one half and two quarters, and
  **four or more** are a 2×2 mosaic of the first four.
- A parcel with no pictures of its own shows its order's, and an order with none shows its
  parcels'.
- **Fallback:** the store's logo from [sender logos](sender-logos.md) (its BIMI logo while BIMI is
  on, else its website icon while website icons are on), else initials. The sender-logo poll looks
  up the stores' domains too.
- **The user's choice wins:** a photo chosen for the chat stays, as for any group chat (see
  [data-model.md](data-model.md#chosen-photo)).
- **Everywhere the chat shows:** the same picture as the hub row is in the chat's top bar, its
  message notifications' large icon and its [Android Live Update](tracking.md#android-live-updates)
  (its large icon); none of them falls back to the kind's glyph while the chat has a picture.

**Privacy:**

- Only emails that passed the [authentication gate](tracking.md#the-authentication-gate) give
  pictures.
- Embedded (`cid:`) pictures are read from the email at once.
- A remote picture is fetched only when the user allowed it, in any of three ways:
  - **Product pictures from shop emails** is on (Settings → Privacy & security → Email, off by
    default), for every shop email;
  - the user tapped **Load once** in a view holding that email (see [email.md](email.md#rendering)):
    the core remembers that one email, so its pictures may be fetched for its order's chat;
  - the user tapped **Always for this contact** for its sender.

  Otherwise the chat uses the embedded pictures or the fallback.
- It is fetched only from the email's own image hosts: the sender's domain, any of a known
  store's own domains (a `costco.ca` email shows pictures from `costco.com`), or the store's known
  image hosts (for example Amazon's `media-amazon.com`, eBay's `ebayimg.com`, Shopify's
  `cdn.shopify.com` in a Shopify email) **[unverified: the stores' image hosts]**. The fetch is one
  plain https GET with no cookies, a neutral client name, at most 2 MB, an image type.
- The address's fragment is dropped before the fetch, and its query too, except, for a known
  store's image hosts, the size and format parameters an image CDN may need (`width`, `w`, `wid`,
  `height`, `format`, `fmt`, `auto`, `fit`, `canvas`, `quality` and the like) with short plain values. A
  parameter that names a recipient or looks like a token is never kept. An address whose path
  carries a recipient's address or a long opaque token (a per-recipient tracking path) is never
  fetched.
- Remote pictures are fetched at the sender-logo poll, never on their own wake-up (see
  [battery.md](battery.md)), at most 40 a poll, and once right after the user taps **Load once** or
  **Always for this contact**, while the app is in use. Each is read once and kept locally; one that
  fails is not tried again, unless it failed under an older version of the fetch, which gets one
  more try.
- A failed fetch is logged with its host, never its path or query: the HTTP status, the content
  type, the host a redirect led to, and whether the 2 MB cap cut it off, or that the picture could
  not be read and its format by its first bytes. Each poll also logs, per host, how many pictures
  were fetched and how many failed.
- **Formats:** the request accepts PNG, JPEG, WebP and GIF first, so an image CDN that negotiates
  sends one of them. A picture is read by its first bytes, never its content type. PNG, JPEG, GIF
  and WebP make the mosaic; an AVIF or HEIC picture is kept as it is and, when it is the chat's
  only one, is the chat picture itself, which Android decodes (AVIF from Android 12, HEIC from
  Android 9). A host that refuses the plain request (an HTTP 403 to a bot) is not retried with a
  browser's identity: the chat shows the store's logo.

## Sidebar and search

- The rail's **Shopping** group holds **Orders**, **Deliveries** (Tracking's parcels),
  **Returns**, **Price watch** and **Marketplace** (Facebook Marketplace and the `listing` chats), in
  that order (see [views.md](views.md#channel-rail)). They use the rail's tracking types (`orders`,
  `deliveries`, `returns`, `pricewatch`, `marketplace`), and the Shopping group's own entry filters to
  all of them.
- Search has **Orders** and **Returns** chips; orders are found by store, order number, item and
  total.

## Backfill and lookback

The backfill version and the lookback version are bumped, so the two-year mail is read once more,
and the lookback searches for the store phrases too: "order confirmation", "order #", "your
refund", "return", "receipt for your payment", "price drop".
