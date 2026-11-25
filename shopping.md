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
  Return received, Refunded, Replacement), the refund amount, and the return-by date.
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

Fixtures for every store are fictional.

## Store and marketplace messages

- **Seller messages:** Amazon's buyer–seller messages (relayed from `marketplace.amazon.*`), eBay
  member messages and Etsy shop messages join the order they name, as their email bubbles.
- **Kijiji and Craigslist:** each relayed reply email belongs to one `listing` chat per ad and
  person (`listing:<site>:<ad>:<person>`), a Marketplace thread, never merged into People.
- **Read-only:** `most` never answers on its own. A message with a reply address offers **Reply by
  email** (it opens the email thread, where the user writes), and a site link offers **Reply in
  <site>**. Nothing is sent automatically.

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
