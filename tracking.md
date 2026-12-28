# Tracking: deliveries and flights

Tracking (P1, at the user's request) follows deliveries, flights and other bookings automatically.
It reads the emails and texts `mux` already stores, makes **one chat per parcel, flight or
booking**, collects every later update in that chat, and shows a status card at its top. Detection
is local parsing on the device: nothing is sent anywhere. Live updates from a tracking service are
optional, off by default, and use the user's own API keys.

Tracking is a native source like Quick Share arrivals (see [nearby-share.md](nearby-share.md)): it
has one account, `tracking:device`, of kind `tracking` on the network `tracking`, and it writes
its own conversations and items. It never sends, replies or clicks anything.

## What it reads

- **Emails** of every Gmail and Outlook account (see [email.md](email.md)): the subject, the text,
  the HTML body and the headers, read from the cached raw MIME. An email whose raw MIME is not on
  the device is read from its stored text only, which finds no markup and cannot pass the
  [authentication gate](#the-authentication-gate).
- **Texts** in Google Messages 1:1 conversations (SMS and RCS, see
  [chat-networks.md](chat-networks.md#google-messages-sms-mms-and-rcs-p1)).
- Never the user's own messages, group chats, or other chat networks.

New items are read as they arrive: each new email or text queues a scan, which runs a moment later
off the receiving path. A scan that finds nothing leaves no trace except its cursor.

## Shopping

Orders, returns and refunds, price watches and Kijiji or Craigslist listing conversations are
Tracking kinds too (`order`, `pricewatch`, `listing`), described in [shopping.md](shopping.md). A
delivery whose order number is an order's belongs to that order; the order card lists its parcels.

## Detection

Each email or text yields zero or more **findings**: one parcel, one flight segment, or one
booking, with what it says about it. One email can hold several (a round trip is two flights; an
order can ship in two parcels). Within one email, a finding from markup and a heuristic finding
about the same parcel or flight are one finding, the markup's fields winning.

### Structured markup

Many stores, carriers and airlines put schema.org data in their HTML emails. `mux` reads both
forms:

- **JSON-LD**: every `<script type="application/ld+json">` block, as one object, an array, or a
  `@graph` list.
- **Microdata**: elements with `itemscope` and an `itemtype` under `schema.org`, with their
  `itemprop` values (`content`, `href`, `src`, `datetime` or the element's text) and nested items.

Types read:

| Type | Becomes | Fields used |
|---|---|---|
| `ParcelDelivery` (also inside `Order.orderDelivery`) | a delivery | `trackingNumber`, `carrier` or `provider` name, `trackingUrl`, `expectedArrivalFrom` and `expectedArrivalUntil`, `itemShipped` names, `partOfOrder` (`orderNumber`, `merchant` or `seller`, `orderStatus`), `deliveryStatus` |
| `Order` | a delivery | `orderNumber`, `merchant` or `seller`, `orderStatus`, `acceptedOffer` item names, `orderDelivery` |
| `FlightReservation` | a flight | `reservationNumber`, `reservationStatus`, `underName`, `reservationFor` (`flightNumber`, `airline`, `departureAirport`, `arrivalAirport` with `iataCode`, `departureTime`, `arrivalTime`, `departureTerminal`, `departureGate`, `arrivalTerminal`, `arrivalGate`), `airplaneSeat`, `boardingGroup`, `ticketToken`, `checkinUrl` or a `CheckInAction`, `modifyReservationUrl` |
| `LodgingReservation` | a hotel stay | `reservationNumber`, `reservationFor` (`name`, `address`), `checkinTime`, `checkoutTime` |
| `RentalCarReservation` | a car rental | `reservationNumber`, `reservationFor` (`name`, `rentalCompany`), `pickupTime`, `pickupLocation`, `dropoffTime`, `dropoffLocation` |
| `TrainReservation`, `BusReservation` | a train or bus trip | `reservationNumber`, `reservationFor` (`trainNumber` or `busNumber`, `provider`, `departureStation` or `departureBusStop`, `arrivalStation` or `arrivalBusStop`, `departureTime`, `arrivalTime`), `reservedTicket` (`ticketToken`, `ticketedSeat`) |
| `EventReservation` | an event | `reservationNumber`, `reservationFor` (`name`, `startDate`, `endDate`, `location`), `reservedTicket` or `ticketToken` |
| `FoodEstablishmentReservation` | a restaurant booking | `reservationNumber`, `reservationFor` (`name`, `address`), `startTime`, `partySize` |

A reservation whose `reservationStatus` is `ReservationCancelled` marks its booking cancelled.
Markup with an empty `departureTime` (some airlines leave it blank) takes the flight's date and
times from the email's text, matched by airline and flight number. Order
statuses map to delivery stages: `OrderProcessing` and `OrderPaymentDue` → Ordered,
`OrderInTransit` → In transit, `OrderPickupAvailable` → Ready for pickup, `OrderDelivered` →
Delivered, `OrderProblem` and `OrderReturned` → Exception, `OrderCancelled` → Cancelled.

### Known senders without markup

Emails and texts without markup are read by fixed rules, the same on every device.

- **Stores and carriers** are recognised by the sender's domain: Amazon (`amazon.*`), Walmart
  (`walmart.com`, `walmart.ca`), FedEx, UPS, USPS, Canada Post, Purolator and DHL. Other stores are
  named by the sender's display name.
- **Tracking numbers** are found by pattern, and each pattern names its carrier:

  | Carrier | Pattern | Check |
  |---|---|---|
  | UPS | `1Z` and 16 letters or digits | UPS check digit |
  | Amazon Logistics | `TBA`, `TBC` or `TBM` and 12 digits | none |
  | USPS | 20 to 22 digits starting `9`; or two letters, 9 digits, `US` | USPS mod-10; S10 check digit |
  | Canada Post | 16 digits; or two letters, 9 digits, `CA` | Canada Post mod-10 on 16 digits [unverified]; S10 check digit |
  | FedEx | 12 or 15 digits, near "FedEx" | FedEx mod-11 on 12 digits |
  | Purolator | 12 digits, or 3 letters and 9 digits, near "Purolator" | none |
  | DHL | 10 digits near "DHL"; `JJD` and 18 digits; `GM` and 16 to 18 digits | none |

  A number that needs a carrier's name nearby is taken only with that name in the same email or
  text and a word such as "tracking" within 80 characters of it.
- **Carrier links:** an email without a number in its text may still link the carrier's tracking
  page (`ups.com/track?tracknum=…`, `canadapost-postescanada.ca/…#/details/…`, FedEx's `trknbr`,
  USPS's `tLabels`, Purolator's `pin`, DHL's `tracking-id`); the number and carrier are read from
  that link.
- **Track buttons:** a shop's own "Track package" or "Track your order" button, or any link with a
  tracking parameter (`tracking_number`, `trackingNumber`, `tracknum`, `tn`, `awb`, …), gives its
  number when it matches a carrier's pattern, or, for a plain number, when the email names the
  carrier. Numbers in the email's text come first: a link's plain number counts only when the
  text has none, and never when it is the email's own order number (a shop's tracking page often
  carries the order in its path, `shipmenttracking.example.com/…/odn/<order>`). An order number in
  such a link (`orderId`, Amazon's `123-1234567-1234567`) counts as the email's order number. A
  track button in a shop's email with an order or a number marks the stage
  as Shipped when the text states none, as in Amazon-style "Shipment 1 of 2 … Track package"
  sections far down the email. A redirect that hides the number cannot be read.
- **Bodies:** an email is read from its text/plain part and, when that part is a short teaser of
  the HTML part (under a third of the HTML part's text, as in "Today's the day! Your shipment is out
  for delivery with UPS. https://…" above a full HTML page), from the HTML part's text too: shops
  put the tracking number and order number only in the HTML. The HTML's text keeps what sits in
  inline-block columns under a zero font size (see [email.md](email.md#rendering)), where shops
  lay out "Order Number" and "Tracking Number".
- **Order numbers:** Amazon's `123-1234567-1234567`, and elsewhere the value after "Order #",
  "Order number" or "Order no." (5 to 20 letters, digits and dashes, with at least one digit).
- **Item names:** the quoted product in Amazon-style subjects (`Shipped: "Wool socks…" and 1 more
  item`), or the line after "Item:" or "Ordered:".
- **Stage words:** "delivered" → Delivered, except in a notice about the future: "will be
  delivered", "to be delivered", "scheduled", "estimated delivery" or "expected delivery" make a bare
  "delivered to" or "delivered today" not count, while "was delivered" and "has been delivered"
  still do; "out for delivery", "arriving today", "will be delivered today" and "scheduled for
  delivery today" → Out for delivery; "in transit",
  "on its way", "on the way" → In transit; "shipped", "has shipped", "dispatched" → Shipped; "order
  confirmation", "thanks for your order", "order received", "Ordered:" → Ordered; "delivery
  exception", "delivery attempt", "unable to deliver", "held at", "returned to sender" → Exception;
  "ready for pickup" → Ready for pickup. The latest stage mentioned in the subject wins over the
  body.
- **Expected date:** "Arriving <date>", "Estimated delivery: <date>", "Expected delivery <date>",
  "Arriving today" or "tomorrow" (from the message's own date).
- **Airlines:** Air Canada, WestJet, Porter, Flair, Air Transat, United, Delta, American, Alaska,
  JetBlue, Southwest, British Airways, Virgin Atlantic, Lufthansa, Swiss, Austrian, Air France,
  KLM, Iberia, Aer Lingus, TAP, SAS, Finnair, LOT, Turkish Airlines, Ryanair, easyJet and Wizz Air,
  each by IATA code, name and sender domains.
- **Booking sites:** Expedia, Booking.com, Kayak, Hopper, FlightHub, Priceline, Trip.com,
  Skyscanner, Orbitz, Travelocity, eDreams, Kiwi.com, CheapOair, JustFly, Aeroplan, TripIt, Airbnb,
  Hotels.com, Agoda and Google are read like airlines: their emails name other airlines' flights.
- **Flights:** a known airline's code and a 1-to-4 digit number ("AC 856", "AC856", "Flight 856"
  in that airline's own email), or its name and a number ("WestJet 655", "Air Canada flight 856";
  a year such as "Air Canada 2026" is not a flight). Its date is ("Fri 12 Dec 2026", "12 Dec",
  "December 12, 2026", "2026-12-12", or day first "12.12.2026"; a date without a year is the next
  one on or after the message's date):
  - a date right after the number ("AC 856 Sat 12 Dec");
  - else, in itineraries whose segments start with their date ("Departure • Sat 12 Dec … Toronto
    YYZ … 18:30 06:40 … AC 856"), the date before the number when the times stand between them,
    with the airport codes between the date and the number;
  - else the nearest date after the number, or shortly before it;
  - else a date in the subject ("Your flight is ready for check-in … on 12 Dec").
  Departure and arrival times ("18:30", "6:30 PM"; an arrival earlier than the departure is the
  next day) are local at each airport, whatever zone the email names. Airports are IATA codes
  ("YYZ → LHR", "Toronto (YYZ)", or bare codes in a dated segment). In a
  multi-leg itinerary, airport evidence belongs only to its flight segment.
  An explicitly labeled origin or destination can stand on its own. An
  unlabeled single airport or conflicting route does not supply a missing end.
- **Without a date:** a check-in reminder or change notice that names a flight but no date ("Check
  in for your trip … Your flight AC856") links into that flight's chat when one departs from two
  days before to three days after the message, and never creates one.
- **Booking codes (PNR):** six letters and digits with at least one letter, after "booking
  reference", "booking code", "confirmation code", "confirmation number", "record locator",
  "reservation code" or "PNR".
- **Passengers, seats, baggage, gate and terminal:** "Passenger: …", "Seat 23A", "Terminal 1",
  "Gate D41", "1 checked bag" or "Baggage: …", when the text states them.
- **Flight changes:** "cancelled" → Cancelled; "delayed", "new departure time" → Delayed; "gate
  change", "now departs from gate" → a new gate; "boarding" → Boarding.

### Texts

Texts from carriers, stores and airlines ("UPS: Your package 1Z… is out for delivery", "Air Canada:
AC 856 now departs from gate D41") go through the same rules. A text from an airline is read only
when the airline is named in it or is the sender's name.

- **Carrier senders:** a text from a carrier's own short code names that carrier even when its text
  does not: UPS `69877` (UPS's SMS terms list it for the US and Canada); FedEx `463339` and Amazon
  `262966` **[unverified]**.
- **Links in a text** are read like an email's: a carrier link gives its number and carrier, and a
  link to a known store's site (`shipmenttracking.example.com/…/odn/<order>?…`) names that store.
  Every run of 5 to 34 letters and digits with a digit in a link's path or query is a **link
  token**.
- **A text without a tracking number** that states a delivery stage (Shipped, In transit, Out for
  delivery, Delivered, Exception, Ready for pickup), as many stores and carriers send them ("Today's
  the day! Your shipment is out for delivery with UPS. https://…"), links into **the one delivery it
  fits**, first match wins:
  1. **By link token:** a token equal to a delivery's tracking number, or, with the store known from
     the link, to that store's order number on a delivery. When the token names an order shipped in
     several parcels, the parcels by the named carrier that are not yet delivered or cancelled must
     narrow it to one.
  2. **By carrier and day:** with the carrier named in the text or by the sender and no token
     matching, the delivery by that carrier (and that store, when a link names one) whose expected
     day, or delivered day, is the text's own day.
  More than one fit, or none, links nothing: the text stays where it is. Such a text never creates
  a chat, never merges chats and adds no keys; when authenticated it moves the stage forward and
  is folded like any source. One that is not authenticated links only by a link token, as **Not
  verified**.

## The authentication gate

Anyone can send an email that looks like a shipping notice. Only an **authenticated** email or text
may create a tracking chat or change its status card:

- **Email:** the email passes DMARC for its From domain. `mux` reads the topmost
  `Authentication-Results` header, the one the user's own mail server added on receipt; any lower
  one could have been written by the sender. For Gmail its authserv-id must be `mx.google.com`; for
  Outlook it must be absent or end in `outlook.com` or `hotmail.com` (Microsoft's header carries
  none) **[unverified]**. The header must say `dmarc=pass` with `header.from` equal to the From
  address's domain or, as Gmail writes for mail from a subdomain, its parent domain (DMARC's relaxed
  alignment: `header.from=example.com` for `news.example.com`). Anything else (no header, `fail`, `none`, `temperror`, another domain) is not
  authenticated.
- The result is stored with the email when it is fetched (its payload's `auth`: the DMARC result
  and domain), and for older emails read from the cached raw MIME when Tracking reads them.
- **Text:** a text from a short code (3 to 6 digits), from a North American toll-free number (`+1`
  and area code 800, 833, 844, 855, 866, 877 or 888), or from an alphanumeric or business sender ID
  is authenticated; a text from any other phone number is not. Stores and carriers send their
  delivery texts from toll-free numbers as well as short codes; US and Canadian carriers carry
  business texts from a toll-free number only once its sender is verified **[unverified]**. A Google Messages sender with no
  phone number whose name is a short code or a business name counts as such a sender (how
  mautrix-gmessages presents verified RCS business senders is **[unverified]**).

An unauthenticated email or text that names an existing parcel, order or flight is still linked
into that chat as a message, marked "Not verified", but it never changes the status card, never
merges chats, and never notifies.

Links on the card are safe by construction: **Track on <carrier>** is built by `mux` from the
carrier and number, never taken from an email. An email's check-in or manage-booking link is used
only from an authenticated email, and only when its host is the email's authenticated domain, the
airline's own domain, or a subdomain of either.

<a id="connections-on-follow-ups"></a>
## Connections on Matters

In a Matter's details, **Add tracked item** lists deliveries and flights in the active profile.
A connection opens the existing Tracking chat and card. It keeps the original source binding if
Tracking merges duplicate chats. The Matter can disconnect a tracked item without removing the
Tracking chat, its sources, or its status. Editing or closing the Matter keeps its connections.

Mux checks the tracked chat and its underlying source records each time it offers, attaches, or
opens a connection. It needs an authenticated local source and keeps the connection unavailable
when any of its original sources falls outside the current profile or is unavailable. Connected
Tracking items stay on their own device. A Global Matter with eligible Global Tracking evidence
can still sync its ordinary shared fields.

<a id="missing-information-from-analyzer"></a>
### Missing information from Mux AI

Mux AI uses the same Matter tools during an interactive request or an incoming
turn. A purchase, delay and delivery can each add evidence to one Matter and link
to the same Tracking item. The tool shows what Tracking already found. An
authenticated email that Tracking matched to exactly one parcel by its number or
one flight by its number and departure date can supply a missing fact from its
unquoted text. The supported facts are an expected delivery date and a departure gate.

A review can fill a field that Tracking missed. It can also propose a change to a gate or to a
date-only delivery estimate from the same authenticated Gmail sender on the same account.
The original messages must have server-assigned append positions in the same mailbox
generation, and mailbox order must agree with Tracking order for the current value and the
proposed update. Missing or conflicting mailbox evidence leaves the confirmed field alone.
Terminal evidence, an unverified sender, and delivery estimates with a time or range also hold
corrections.

The ordinary Mux AI turn records the exact Tracking item, source and supported
fact. A change to an established field shows the previous value and uses the
normal approval flow. Core rechecks the original messages, profile, confirmed
field and ordering in the same transaction that records a change. A saved fact
retains its source. Tracking can recompute it from saved evidence, and newer
verified automatic findings continue to take precedence. A Mux AI turn cannot
create a Tracking item from a guess or call a Tracking provider.

## One chat per item

Each parcel, flight or booking is one conversation of kind `thread` on the Tracking account, a
**standalone thread** (see [views.md](views.md#threads)). Its native ID is
`tracking/<kind>/<first key>`.

### Merging

Findings are matched to chats by keys:

| Key | Strong (creates and merges) | Example |
|---|---|---|
| Tracking number | yes | `tn:1Z…` |
| Order number, per store | yes | `order:amazon:123-…` |
| A shop's order number as a carrier's reference number | yes, shop to carrier only | `oref:10452` ↔ `cref:10452` |
| Flight number and local departure date | yes | `flight:AC856:2026-12-12` |
| Booking confirmation number, per kind | yes | `res:lodging:H7Q2…` |
| Booking code (PNR) | no: only links | `pnr:ABC123` |

- A finding whose strong keys match a chat joins it and adds its other keys there. That is how the
  store's "shipped" email (order number and tracking number) and the carrier's text (tracking
  number only) land in one chat, as do the airline's confirmation and its gate-change text.
- A finding that matches two chats merges them into the older one: its items, keys and sources
  move over, and the newer chat is removed. Only authenticated findings merge.
- A finding with only a booking code links into every flight chat with that code (a "your booking
  changed" email without flight numbers), and never creates one.
- A round trip is two chats, one per flight, both with the same booking code, and both in one trip
  (see [Trips](#trips)).
- With no match, an authenticated finding creates a chat, unless it is already over (see
  [Backfill](#backfill)). An unauthenticated one creates nothing.

A shop's shipping notice and the carrier's own notices for the same parcel are one delivery, by
semi-reliable signals only; carriers' sites are never looked up:

- **Strong:** the same tracking number in both, spacing and case aside, anywhere in the message: in
  its text (also below what the stored text drops as a signature or quoted history), a carrier link
  or a "Track package" button. Always merged.
- **Medium:** the carrier's "Reference Number(s)" equals the shop's order number (letters and
  digits, at least five with a digit). Merged. Two shops' order numbers never match by number alone.
- **Weak, only together:** the shipper the carrier names is the shop (their names, or the shop's
  domain label, contain one another), the carrier's notice comes within five days after the shop's
  last notice, the expected delivery days agree (or one is missing), no tracking number conflicts,
  and exactly one shop delivery fits. Then the carrier's notice joins the shop's delivery, which is
  marked **Grouped automatically** with **Split** on its card: Split takes the carrier's messages
  out into a delivery of their own, and the shop's delivery is never grouped automatically again.
- **Never:** two deliveries that both know tracking numbers and share none are never merged, by any
  rule.
- Grouping runs whenever a new source arrives, so a carrier's later notice joins an existing shop
  delivery, and the backfill and every re-read apply the same rules (the backfill version is bumped
  when they change, so existing duplicates merge after an update).

### Folded in the hub

The emails and texts a tracking chat gathers do not also show as their own rows in the hub: the hub
shows one row, the delivery, flight or trip, the way a merged person folds their chats. An email
thread or text chat is folded when every message in it is an authenticated source of a tracking
chat; a thread with anything else in it stays. Folded threads stay in their own conversations, in
search and in the tracking chat, which shows them inline. **Show tracked emails separately in the
inbox** in Tracking's settings (off by default) lists them as well. `most_tracking_folded` lists the
folded conversations, rebuilt after every change (see [data-model.md](data-model.md#tracking)).

### Titles

- **Delivery:** "📦 <Store>: <item or order>": "📦 Amazon: Wool socks", "📦 Example Shop: Order
  12345", and "📦 UPS: 1Z…" while neither store nor item is known. A long item name is cut at 40
  characters.
- **Flight:** "✈️ AC 856 YYZ→LHR · Fri 12 Dec", the airline code and number, the airports, and the
  local departure date.
- **Hotel:** "🏨 <name> · 12–15 Dec". **Car:** "🚗 <company> · 12 Dec". **Train:** "🚆 <number>
  <from>→<to> · Fri 12 Dec". **Bus:** "🚌 …". **Event:** "🎟️ <name> · Fri 12 Dec". **Restaurant:**
  "🍽️ <name> · Fri 12 Dec 19:30".

The title follows the card: it changes when the store, item or route becomes known.

### What is in a chat

A tracking chat is an automatic merge of its sources, like a merged person view: it shows the
**emails and texts themselves**, each rendered as it is in its own thread (an email bubble with its
body or preview, which opens full-screen as usual; a text bubble), in time order, with the status
card pinned on top. Nothing moves: every email and text stays in its own thread too, and the
tracking chat is a view that gathers them.

- Each gathered item carries a small label naming where it comes from ("from Amazon.ca email",
  "from 69877 text"), which opens its own thread, and the **Not verified** chip when it did not pass
  the [authentication gate](#the-authentication-gate).
- Underneath, each source is recorded as one item of kind `tracking` in the chat, at the email's or
  text's own time: its summary is the stage or change it brought and the subject or first line
  ("Shipped · Your order is on the way"), which the hub row, notifications and search use; its
  payload names the source (item ID, native ID and conversation, network, sender name, subject,
  whether it was authenticated, markup or rules). The chat lists the source in its place, and the
  record itself only when the source is no longer on the device.
- Live updates from a tracking service (see [Live updates](#live-updates)) add one `tracking` item
  per checkpoint ("In transit · Departed facility · Mississauga, ON"), and reminders one each
  ("Check-in is open"); they show as update rows.
- An email or text that speaks of two items of one trip shows once in the trip.

## Status card

The top of a tracking chat or trip shows a status card, built from the authenticated findings in
time order and the live updates; later facts replace earlier ones, field by field. The channel view
reads it with `tracking.card`.

### Collapsed and expanded

The card floats over the timeline, pinned to the top of the chat, on a translucent raised surface;
the timeline scrolls underneath it, with room at its top so the first message is never hidden.

- **Collapsed** (the default): a slim pill of **one line** that never wraps and ends in "…" when it
  does not fit (at 360 dp with the rail open too):
  - **Delivery:** the store or item · the stage · the expected or delivered day ("Amazon: Wool
    socks · In transit · ETA Tue 9 Dec"), and under it a **mini stage graph**: tiny dots for
    Ordered, Shipped, In transit, Out for delivery and Delivered joined by the line, the stages
    reached filled and the current one larger in its colour, no labels. Like the full stage bar, the
    dots and line sit in one fixed-height row, so nothing can shift the line.
  - **Flight:** flight and route · departure · gate ("AC 856 YYZ→LHR · Fri 09:40 · Gate C32"), and
    under it a **status chip** with its colour, and a **mini progress line** from the departure to
    the arrival airport, with a plane moving along it by elapsed time while in the air. The chip is,
    first match wins: Cancelled (red); Landed; In the air (between departure and arrival); Boarding;
    Delayed +45 min (amber, at 15 minutes or more); Gate change (highlighted); Check-in open (inside
    the airline's window); else On time or Scheduled.
  - **Other bookings:** name · when, and the status as a chip.
  - **Trip:** name · dates, and the next leg as a chip ("Next: OS 71 VIE→YYZ Sat 15 Aug 10:30").
  - On its right, small icon buttons where they fit: **Copy** the tracking number or booking code,
    and **Track on <carrier>**.
- **Expanded:** tapping the pill opens the full card below with every detail and action described
  here, at most half the screen high, scrolling inside. Tapping its header, swiping it up or Back
  collapses it again. Opening and closing animate, and are instant under the system's reduced
  motion.
- The core words the collapsed line's parts (`brief`: `lead`, `status`, `when`, `extra`,
  `progress`, `stage`, `copy_value`, `copy_label`, `track_url`, `track_label`, and for flights
  `depart_ts`, `arrive_ts`, `delay_min`, `gate_changed`, `checkin_hours`); the app joins them per
  kind and picks the flight chip from them at the current time.

### Delivery

- A **stage bar**: Ordered → Shipped → In transit → Out for delivery → Delivered, the current stage
  highlighted. A delivery's stage never moves backwards, except that an exception shows until a
  later stage arrives. Exception and Ready for pickup show as a coloured label above the bar;
  Cancelled replaces it.
- The **carrier**, and each **tracking number** with **Copy**. An order shipped in several parcels
  lists every number.
- **Track on <carrier>**, which opens the carrier's public tracking page for the number:

  | Carrier | URL |
  |---|---|
  | UPS | `https://www.ups.com/track?tracknum=<n>` |
  | FedEx | `https://www.fedex.com/wtrk/track/?trknbr=<n>` |
  | USPS | `https://tools.usps.com/go/TrackConfirmAction?tLabels=<n>` |
  | Canada Post | `https://www.canadapost-postescanada.ca/track-reperage/en#/details/<n>` |
  | Purolator | `https://www.purolator.com/en/shipping/tracker?pin=<n>` |
  | DHL | `https://www.dhl.com/global-en/home/tracking/tracking-express.html?submit=1&tracking-id=<n>` |
  | Amazon Logistics | `https://track.amazon.com/tracking/<n>` |

  UPS, FedEx and USPS were checked to answer (November 2026); the others are **[unverified]**.
- The **expected date** ("Arriving Tue 9 Dec", or a range), the **store**, and the **order
  number** with Copy.
- **Mark delivered:** when no message says a parcel arrived (no delivered email or text, and no
  tracking service is set up), the user can say so. It is offered on an active delivery that is not
  delivered, cancelled or archived: in the chat's menu and as an action on its Live Update.
  - It sets the stage to Delivered at that moment, marked as the user's ("Delivered · marked by
    you" on the card), and adds a "Marked delivered" item to the chat. It never notifies.
  - It is the user's own statement, so it is stored like an authenticated source of the chat
    (`user:delivered`), and the backfill and re-reading keep it.
  - A real status that arrives later, from an email, a text or a tracking service, replaces it,
    even one before Delivered (an exception, or "out for delivery" the next day): the mark then no
    longer counts, and the stage is what the messages say.
  - Its Live Update ends as for any delivery: the normal 10-minute "Delivered · UPS" notification.
  - The delivery is archived 2 days after the mark, like any delivered parcel.

### Flight

- The **booking code (PNR)** with **Copy**.
- The **airline**, **flight number**, and the **from and to airports** with terminal and gate when
  known.
- **Scheduled times**, in each airport's local time, and **estimated** or actual times when a live
  update or an email gives them, with the delay in minutes.
- **Seat**, **passenger names** (from the email) and **baggage**, when present.
- **Check in** (a button) when a check-in link is known, and **Manage booking** when a manage link
  is.
- The **boarding pass barcode** when the markup carries a `ticketToken`: `qrCode:`, `aztecCode:`,
  `barcode128:` or `pdf417:` followed by the data, drawn on the device (QR, Aztec, PDF417 and
  Code 128). An unknown prefix shows nothing.
- The **live status**: On time, Delayed (with minutes), Cancelled, Boarding, Departed or Landed.
  Without a live update it is Scheduled, or what the latest airline email or text said.

Airport local times come from a table of airport time zones built into `mux`. For an airport not
in it, times show as the email wrote them, and reminders use the phone's time zone.

### Other bookings

Hotel stays show the name, address, check-in and check-out; car rentals the company, pick-up and
drop-off place and time; trains and buses the number, stations, times and seat; events the name,
place and time; restaurants the name, address, time and party size. Each shows its confirmation
number with Copy and its barcode when it has a `ticketToken`.

### Trips

Flights, hotel stays, car rentals, trains and buses that belong together form a **trip**:

- they share a booking code;
- a stay or rental overlaps another's dates, allowing one day either side;
- a flight leaves within a day from the airport the previous one landed at (a connection);
- a rental is picked up or returned at a flight's airport within two days of that flight.

A trip is **a chat of its own**, a merge of its items' chats: it shows every email, text, live
update and reminder of its flights, stays and rentals in one timeline, in time order, as each item
chat does (see [What is in a chat](#what-is-in-a-chat)). Its native ID is `tracking/trip/` and the
native ID of its earliest item's chat.

- **Title:** "🧳 Trip to Vienna, Aug 2026": the destination is where the longest stop was made (a
  round trip's turning point), or the last arrival of a one-way trip, or the stay's name; the month
  is the first departure.
- **Trip card** on top: the trip's status (Upcoming, In progress, Completed) and a compact
  itinerary, one row per flight, stay or rental in time order, each with its date, route or place,
  booking code and status. Tapping a row opens that item's own chat and card.
- **In the hub:** Tracking lists trips in place of their items; an item that is in no trip is
  listed on its own. A trip that is upcoming or in progress is active, among the active items; a
  trip whose items are all past is under **Past**. The trip's unread count is its items', and
  reading the trip reads them.
- **The item chats stay:** each flight, stay or rental keeps its own chat and card, whose "Part of
  Trip to Vienna, Aug 2026" opens the trip.
- **By hand:** long-pressing a row of the trip card offers **Remove from trip**, which takes that
  item out for good; **Add an item…** under the itinerary lists the other flights, stays and
  rentals and adds the chosen one. Both are preferences of scope `tracking` keyed by the item chats'
  native IDs (`trip.split.<native id>`, `trip.join.<native id>`), so they survive a re-read.
- The trips are recomputed after every change, and `most_tracking_trip` records which item chats
  each trip gathers (see [data-model.md](data-model.md#tracking)).

### Rides

Taxi and ride-hailing trips are their own kind, **rides**, one item per ride. Rides belong to the
sidebar's **Travel** group with flights, stays and rentals.

- **Sources:** emails from Uber, Lyft, Bolt, FREENOW, Beck Taxi and Curb (by their sender domains):
  receipts ("Thanks for riding", "Your Tuesday evening trip with Uber"), scheduled-ride
  confirmations; their texts ("Your Uber is arriving now", "Lyft: Alex is arriving in a white
  Prius"), read when the sender is the service; and schema.org `TaxiReservation` markup from any
  authenticated sender. The [authentication gate](#the-authentication-gate) applies as usual.
- **What a ride holds:** the service; the pick-up and drop-off as the message gives them, with their
  times; the date; the fare with its currency ("CA$23.45"); the driver's first name and the car when
  given; the trip ID; and the receipt link from an authenticated email.
  A stop may have its address on the label's line or below it. An unlabelled
  pair of timed stops supplies both roles only when the pair is unambiguous.
  Text can fill an omitted endpoint in matching ride markup.
- **Merging:** a ride's confirmation, its "arriving" text and its receipt are one ride: by the
  service's trip ID when both have it (`res:ride:<id>`), otherwise by the service and the pick-up
  time within half an hour (`ride:<service>:<half hour>`, the two half hours around it).
- **Status:** a scheduled ride in the future is **Scheduled** and active; **Arriving** while its
  driver is on the way; **Completed** once its time has passed or its receipt came, and then it is
  archived (a past ride, see [Past trips](#past-trips)).
- **Reminder:** optional, off by default: 15 minutes before a scheduled ride's pick-up, "Ride in 15
  minutes · <pick-up>". Past rides never remind.
- **Trips:** a ride during a stay, or within six hours of a flight's departure or arrival (an
  airport transfer), joins that trip.
- **Card:** the service, pick-up and drop-off with their times, the fare, the driver and car, the
  trip ID with Copy, and **Receipt**. Title: "🚕 Uber · Sat 12 Dec 18:12 · Example St → Toronto
  Pearson". Collapsed: service and route · time · status · fare.
- **Search:** the **Rides** type chip, and rides are found by service, place and date (see
  [views.md](views.md#search-and-filters)).

### Car rentals

Rentals are read from `RentalCarReservation` markup and, without markup, from Enterprise,
National, Hertz, Avis, Budget, Alamo, Sixt, Europcar and Turo (by their sender domains) and from
booking sites that name one of them with a pick-up. The rules read the confirmation number, the
pick-up and return place (an airport code in parentheses, or the line naming the airport, station or
branch) with their dates and times, local at the place, and the car class ("Car class: Compact"),
and the company's manage-booking link from an authenticated email.

The card shows the confirmation number with Copy, the company, the car class, the pick-up and the
return ("Sat 1 Aug 10:00 · Vienna Airport (VIE)") and **Manage booking**. Its trip row shows the
company, the places, the pick-up and return times and the confirmation number.

## Live updates

Off by default. With them off, everything above works from emails and texts alone.

In Settings → Tracking, the user can choose one service for deliveries and one for
flights, and paste their own API key for it:

| For | Service | Free use | Key from |
|---|---|---|---|
| Deliveries | **AfterShip** | no free plan: the API needs the Premium plan (from about US$70 a month, 500 shipments); the plans have a free trial | aftership.com → sign up → organization.automizely.com/api-keys → **Create an API key** |
| Deliveries | **Ship24** | free plan: 10 shipments a month; Pro US$39 a month for 1,000 | ship24.com → sign up and pick the free plan → dashboard.ship24.com/integrations/api-keys (a "Default" key is made for you) |
| Flights | **AviationStack** | free plan: 100 requests a month, HTTPS included, non-commercial use | aviationstack.com → sign up for the free plan → the key is on the Dashboard |
| Flights | **FlightAware AeroAPI** | Personal tier: the first US$5 of queries each month free; a flight lookup costs US$0.005 (about 1,000 a month) | flightaware.com/commercial/aeroapi → Personal → Get started → the key in the AeroAPI portal |

Prices and plans were read on the services' own pages in November 2026 and may change. AfterShip
is offered because the user asked for it, but Ship24 is the free choice for deliveries.

`mux` never creates an account or a key. The keys are kept in the secret store under
`tracking/<service>/key` (see [data-model.md](data-model.md#secrets)), never in the database or the
log.

### Deliveries

- Each active delivery's tracking number is registered with the service once (AfterShip:
  `POST /tracking/2026-07/trackings` with the number and carrier slug; Ship24:
  `POST /public/v1/trackers/track`, which is idempotent).
- Then it is polled: about every 3 hours while shipped or in transit, about every 30 minutes while
  out for delivery, and every 6 hours while only ordered.
- Each new checkpoint becomes a `tracking` item in the chat and updates the card (stage, expected
  date).
- Once delivered, polling stops and the tracking is deleted from AfterShip, so it no longer counts.
  An archived delivery is unregistered the same way.

### Flights

- Polled by flight number (AviationStack's free plan has no date filter, so its answer is matched
  to the flight's date; AeroAPI asks for the departure day): from 24 hours before departure, hourly; in the last 3 hours
  before departure, every 15 minutes; then hourly until landed. After landing, polling stops.
- Each poll updates status, estimated times, terminals and gates. A change adds a `tracking` item.

### Budgets

- `mux` counts each service's requests per calendar month (AfterShip: new trackings; the others:
  requests) and stops calling it once the month's budget is used up, until the next month.
- The budget defaults to the service's free allowance (Ship24 10, AviationStack 100, AeroAPI 1,000)
  or, for AfterShip, 100, and the user can change it.
- Flight polls are spread so the month's remaining budget lasts: when the planned polls of the
  month's flights would exceed it, each flight's polls are spaced further apart, keeping at least
  one poll at 24 hours, 3 hours and 30 minutes before departure.
- A flight that has not landed when the budget runs out is polled again from the start of the next
  month, never earlier than 24 hours before its departure.
- Settings show each service's requests used this month, the budget and what is left, and the last
  error ("AfterShip rejected the key", "Budget used up until 1 Jan").

### Polling

Polls go through the wake policy as **polls**, never an exact alarm (see
[battery.md](battery.md#polls)): they run at passes the phone makes anyway, at most every 30
minutes while the screen is off on Balanced, so a 15-minute cadence applies while the phone is in
use. A service that answers `401` or `403` stops until the key is replaced; `429` and `5xx` back
off, doubling from 5 minutes to 2 hours.

An answer that refuses one tracking number or flight (`400`, `404`, `409`, `410` or `422`) concerns
only that one: its card says so, a delivery is asked about again after 6 hours and a flight after an
hour, and the service's other polls go on.

## Reminders and notifications

- **Check-in opens:** at departure minus the airline's check-in window (24 hours unless the
  airline's is known: Air France and KLM 30 hours, TAP and Finnair 36 hours, Lufthansa, Swiss and
  Austrian 23 hours, SAS 22 hours **[unverified]**), a "Check-in is open" item is added to the
  flight's chat and notifies. On by default.
- **Car pick-up and return:** optional, each off by default: two hours before a rental's pick-up
  and two hours before its return, "Car pick-up in 2 hours · Vienna Airport". A past rental never
  reminds.
- **Leave for the airport:** optional, off by default: at departure minus a lead time the user
  sets (default 3 hours), "Time to leave for the airport" is added and notifies.
- Reminders are exact schedules (see [battery.md](battery.md#exact-schedules)): the user expects
  them on time. A reminder missed while the phone was off fires once, while the flight has not
  departed.
- **Only meaningful changes notify**: a delivery going out for delivery, delivered, or hitting an
  exception; a flight delayed (15 minutes or more, or further), cancelled, or changing gate or
  terminal; check-in opening; the reminders. Every other update is added silently, and the chat's
  unread count moves only with notifying items. Notifications follow the usual rules (see
  [chat-networks.md](chat-networks.md#notifications)) on the Tracking account's channel.
- Nothing notifies during [Backfill](#backfill).

## Android Live Updates

On Android, a delivery on its day, a flight around its departure and, optionally, a scheduled ride
get an ongoing notification that Android 16 and later can promote to a **Live Update**: pinned at
the top of the shade and on the lock screen, always expanded, with a small **chip** in the status
bar. On a Samsung phone with One UI 8 or later, the same promoted notification also shows in the
**Now Bar** on the lock screen. These are not the [live updates from a tracking
service](#live-updates) above, which only feed the card; a Live Update shows the card's state.

### What gets one

| Kind | Default | Starts | Ends |
|---|---|---|---|
| Delivery | on | the delivery is **Out for delivery**, or its expected day is today (the last day of a range) | **Delivered**, an **exception** or a cancellation, or the end of its day |
| Order without a parcel | on (the Delivery switch) | as for a delivery, from the order's current parcel stage and expected day, when no parcel of its own is tracked (a shop's "out for delivery" email with no tracking number) | as for a delivery |
| Flight | on | **check-in opens**: departure minus the airline's check-in window (see [Reminders](#reminders-and-notifications)); 4 hours before departure when the airline is not in `mux`'s table and no check-in link is known | **30 minutes after landing** (the actual, else the estimated, else the scheduled arrival), or a cancellation |
| Ride | off | **60 minutes before a scheduled ride's pick-up** | the pick-up time, the driver on the way (**Arriving**), Completed or a cancellation |

- Only active, unarchived chats count, and only when the times are known: a flight needs its
  departure instant, a ride its pick-up time.
- An Out for delivery counts only on the local day it was reached: at midnight its Live Update
  ends quietly, while the chat and its card keep the stage. So a parcel whose delivered message
  never comes (no email or text says so, and no tracking service is set up) never keeps a
  notification overnight.
- An order's **current parcel stage** is the stage of its newest dated delivery notice (ordered,
  shipped, in transit, out for delivery, delivered, an exception). An order shipped in several boxes
  without tracking numbers has one status, where Delivered outranks the rest, so a later box's
  "out for delivery" day would otherwise show nothing once an earlier box was delivered; its Live
  Update follows the current parcel stage instead. The order's own status is unchanged.
- An order counts as a delivery only while no parcel of its own is tracked; once a parcel is, the
  parcel's Live Update covers it, so the two never show at once.
- **Trips** get no Live Update of their own: the flight's covers the trip. Stays, rentals, trains,
  buses, events and orders get none.
- **Rides:** only rides booked ahead (Scheduled), never an on-demand ride. Once the driver is on
  the way, Uber, Lyft and the other ride apps post their own Live Update; `mux` ends its
  countdown at that point (the Arriving status, or the pick-up time when no text says so), so the
  two never show at once. It is off by default because the ride app's own notification usually
  covers it.
- **End states:** when a delivery is delivered, hits an exception or is cancelled, or a flight is
  cancelled, while its Live Update shows, the notification turns into a normal, dismissible one for
  **10 minutes**: "Delivered · UPS", the exception's latest line ("Delivery attempt failed · UPS"),
  or "Cancelled". Android withdraws it at the end (`setTimeoutAfter`). An item that reaches its end state
  without a Live Update showing gets none. Every other end withdraws the notification at once.
- Android's guidance is that Live Updates are for imminent, user-started activities and that a
  parcel is usually not one; `mux` keeps deliveries to their day and makes each kind its own
  switch for that reason.

### What it shows

- **Delivery:** the title is the card's lead ("Amazon: Wool socks"); the text is the stage and the
  carrier ("Out for delivery · UPS", or "Arriving today · In transit · Canada Post"). Its
  **progress** is a `ProgressStyle` bar of four equal segments between Ordered, Shipped, In
  transit, Out for delivery and Delivered, with a **truck** tracker icon at the current stage and
  no points (the gaps between segments mark the stages). The **chip** reads the expected time when the expected window
  is today with a time ("18:00", its end), else "Today".
- **Flight before departure:** the title is the flight and route ("AC 856 YYZ→LHR"); the text is
  the status, terminal, gate and boarding time ("On time · Terminal 1 · Gate D41 · Boards 09:10").
  A delay of 15 minutes or more is the status with the new time ("Delayed 45 min · departs 10:25 ·
  …"), and after a gate change the gate reads "Gate changed to D41". The **chip** shows the gate and the boarding time ("D41 9:10"), or the boarding
  time alone without a gate. The **boarding time** is estimated as 30 minutes before the
  (estimated, else scheduled) departure, local to the departure airport.
- **Flight in the air:** "In the air · YYZ→LHR · lands 14:05", the plane tracker icon moving
  along one bar from the departure to the arrival airport. The plane's place is **estimated on the phone** from the departure and arrival
  instants: the elapsed share of the flight, from the actual or estimated times when known, else
  the scheduled ones. No position is ever looked up. The chip shows the arrival time ("14:05").
- **Flight landed:** "Landed · 14:12", the plane at the end, until 30 minutes after landing.
- **Ride:** "Uber · pick-up 18:12 · Example St", a countdown to the pick-up as the chip (Android's
  chronometer counting down) and a bar filling over the 60 minutes, with a car tracker icon.
- Times are local to the airport or place, as on the card.
- **Picture:** the tracking chat's picture, as its hub row shows it (the product pictures or the
  store's logo, see [shopping.md](shopping.md#chat-pictures)), cropped round, is the **large
  icon** at the right of the notification, promoted or not, as for a message notification; a chat
  without one has none. The progress bar has no start or end icon: that slot is 20 dp, too small
  for a photo, and One UI draws it as a pale grey circle. The picture is read again at the next
  refresh when it could not be read (its file not there yet), rather than the notification
  staying without one.
- **The bar's look (Android 16 and later)**, the same in light and dark mode:
  - **One colour per bar**, set on every segment and as the notification's colour (`setColor`,
    never `setColorized`, which would block promotion): `mux`'s teal normally, amber for a
    delayed flight before it departs, red for a delivery exception or a cancellation. Without a
    colour, One UI draws the bar in its neutral near-black or near-white. Each colour is a mid
    tone with at least 3:1 contrast against both light and dark notification backgrounds, the
    contrast Android itself enforces on progress colours, so the system does not have to shift
    it.
  - The part behind the tracker is filled; the part ahead is the same colour, thinner and faded
    (`setStyledByProgress`).
  - **Few, even segments:** four equal ones for a delivery, one for a flight or a ride. **No
    points**: Android draws them as 12 dp squares, too heavy on a 6 dp bar.
  - **Tracker icon:** a filled circle in the bar's colour with the white truck, plane or car glyph
    inside, drawn by the app at the tracker slot's 20 dp height, so it reads on a light and a dark
    background alike. Android does not tint the tracker, so a bare white glyph would vanish in
    light mode.
- **What each surface can show:** the small icon is the kind's glyph (truck, plane, car) and stays
  monochrome, as Android requires of every small icon, so the **status-bar chip** is that glyph
  with the chip text and never a photo. One UI's **Now Bar** builds its card for a promoted
  notification from the app's icon, the small icon, the title, the text and the progress; it reads
  neither the large icon nor the progress bar's icons (they are only in the notification itself),
  so it shows the `mux` icon, not the product picture. Read from One UI 9's SystemUI on the test
  phone; Samsung's own picture extras are for its partner apps only.
- **Tapping** it opens that tracking chat. **Actions:** **Copy** the tracking number or booking
  code (the card's copy value, through the same no-UI copy activity as one-time codes, marked
  sensitive), **Track** for a delivery with a carrier tracking page, and **Mark delivered** for a
  delivery (see [Delivery](#delivery)), which runs without opening the app.
- It is **silent**: its own channel, "Live updates", at default importance with no sound or
  vibration (a minimum-importance channel cannot be promoted), and every update only alerts
  once.
- On a secure lock screen its public version names only the kind ("Delivery today", "Flight").

### How it updates

- The core lists the candidates with `tracking.live` and announces a `tracking.live` event
  whenever Tracking changes (a new email or text, a service poll's result) and at each **live
  tick**. The app then works out, at the current time, which items get a Live Update and what it
  shows, and posts each one under the same notification ID (one per tracking chat), so an update
  replaces it in place.
- **Live ticks** move what changes with time alone: the plane, the countdown, the start and end of
  a window. They are a **poll** under the wake policy (see [battery.md](battery.md#polls)), never
  an exact alarm: due every **3 minutes** while an item is in or near its window (a flight
  departing within 37 hours or landed within the hour, a delivery expected from yesterday to
  tomorrow or out for delivery, a ride within two hours), so while the screen is on they run every
  3 minutes, and while it is off at most at the 30-minute poll passes the phone makes anyway (only
  on wake under Battery saver). With nothing in or near a window, or with Live Updates off, no tick
  is due. A candidate in its end state (delivered, an exception, cancelled) keeps no tick due: it
  changes only with Tracking.
- After the app restarts (an update, a crash), it reads back which Live Updates are still in the
  shade, so one left up still gets its end state or is withdrawn.
- Each refresh logs, in counts only, the candidates by kind, how many show, and why the others do
  not (ended before one showed, outside their window, muted, switched off).
- Android withdraws an ended notification on its own too: each one carries a timeout at its end
  (`setTimeoutAfter`), so a flight's update leaves 30 minutes after landing even when no tick runs
  then. **[unverified]** that Android honours the timeout for a promoted ongoing notification.
- A Live Update the user **dismisses** (Android 14 and later let the user swipe ongoing
  notifications away) is not posted again for that item until its window ends.

### Rules it follows

- **Profiles:** the tracking chat's profile decides as for a message (see
  [views.md](views.md#profile-notifications)). When its profile is Off, muted or muted outside its
  schedule at the time, there is no Live Update; Silent and Summarised still show one.
- **Quiet hours:** Live Updates keep updating; they are silent anyway.
- **Incognito** has no effect: a Live Update sends nothing and marks nothing read.
- Nothing during [Backfill](#backfill) starts one by itself: it is the current state that counts,
  so a flight found by the backfill that departs tomorrow starts at its check-in time.
- Logs carry counts only ("Live updates: 1 delivery, 1 flight"), never titles, numbers or codes
  (see [safety.md](safety.md)).

### Android versions

- **Android 16 and later:** the notification is a `Notification.ProgressStyle` with
  `setShortCriticalText` for the chip and requests promotion with the `android.requestPromotedOngoing`
  extra (`Notification.EXTRA_REQUEST_PROMOTED_ONGOING`, whose builder method
  `setRequestPromotedOngoing` arrived only in Android 16 QPR2, API 36.1). The app holds
  `android.permission.POST_PROMOTED_NOTIFICATIONS` (a normal permission, granted at install,
  required from API 36.1). Promotion also needs: ongoing, a content title, no custom view, not a
  group summary, not colorized, and a channel above minimum importance; the notification meets all
  of them.
- **The user's switch:** Android lets the user turn Live Updates off per app.
  `NotificationManager.canPostPromotedNotifications()` reads it, and
  `Settings.ACTION_APP_NOTIFICATION_PROMOTION_SETTINGS` (with `EXTRA_APP_PACKAGE`) opens it. With it
  off, the same notification is posted as an ordinary ongoing one.
- **Android 10 to 15:** an ordinary ongoing notification with the same title, text, actions and a
  plain progress bar (and the chronometer for a ride), without the chip, the tracker icon or
  promotion.
- **One UI:** One UI 8 and later bring promoted notifications into the Now Bar and the status-bar
  chip, with no Samsung-specific API. The Now Bar card shows the app's icon, the small icon, the
  title, the text and the progress, and the chip the small icon and the chip text (see
  [What it shows](#what-it-shows)); the shade shows the notification itself, with its picture.
  Whether Samsung adds promotion criteria of its own (Android lets makers do so) is
  **[unverified]** on the test phone.

## Archiving

- A delivery is archived 2 days after it is delivered, a flight 1 day after it lands (or, without
  live updates, 1 day after its scheduled arrival), a cancelled flight 1 day after its scheduled
  departure, and other bookings 1 day after they end.
- A delivery with no update for 30 days, not delivered, is archived too.
- Archiving sets the conversation's archive flag, like a Gmail thread out of the Inbox: the chat
  leaves the hub, stays under **Archived** and in search, and is never deleted. Each chat is
  archived once; a chat the user brings back stays.

## Backfill

When Tracking is first on, including on the upgrade that adds it, it reads the emails and texts of
the last **two years** already on the device (the account's setting: 6 months, 1 year or 2 years).
It is on by default, because it is only local parsing.

- It reads every email and Google Messages text of the window, groups the findings by their keys
  as above, and decides per group:
  - a delivery delivered more than **7 days** ago is not created;
  - a delivery whose newest finding is more than **21 days** old and not delivered is not created;
  - a flight whose arrival (or departure, when arrival is unknown) is more than 1 day past is not
    created; a flight known only by its day counts until that day is over, however long ago it
    was booked; other bookings that ended more than 1 day ago are not created.
  These groups are the backfill's **skipped** count, by kind and reason (`flight:past`,
  `delivery:stale`, …); a flight mention without a date, which can only link, counts as
  `flight:stale`.
- Then it applies the remaining findings in time order, silently.
- It is **idempotent**: each source is linked to a chat once (by its native ID), so running it again
  adds nothing twice, and a chat it created is found again by its keys. **Scan again** in
  Settings → Tracking reruns it.
- It reads emails only after a quick check of the subject, sender and text, so mux emails are
  never parsed in full.
- It sees only what is on the device. An email account's first sync keeps only its newest 200
  messages (see [email.md](email.md#gmail-p1)), often a few weeks, so the [Lookback](#lookback)
  first fetches the older bookings and orders from the server.
- Mail that arrives late (the lookback's, or a slow sync's) is read like new mail, but only news
  notifies: an item about a message or a service's update more than a day old is added silently.
- Progress and results ("Read 892 emails and 122 texts: 3 deliveries, 2 flights") show in
  Settings → Tracking while and after it runs.

## Past trips

Flights, hotel stays, car rentals, trains, buses, events and restaurant bookings found in the mail
that are already over are kept too, so the user can look back at earlier trips. Deliveries are not:
an old delivered parcel is not created.

- They are created **archived**: out of the hub and of Tracking's active count, never notifying,
  never polled and with no reminders.
- Each has a **final status**: a flight is **Landed** once its arrival has passed (or **Departed**
  when only its departure is known), a stay, rental, event or booking **Completed**, and a
  cancelled one stays Cancelled. The card keeps the date, route, booking code and seat.
- Upcoming items reach the same status after they end, and are archived as in
  [Archiving](#archiving).
- Under the rail's **Deliveries** (in the Shopping group) and **Travel**, the active chats come first, then a collapsed **Past (N)**
  section with the past ones, newest first.
- Past legs and stays group into trips like upcoming ones (see [Trips](#trips)).

## Re-reading after an update

The backfill and the lookback each carry a version. An update that changes detection or the
lookback's window bumps it, and the next start runs them once more: the lookback searches the
servers again, and the backfill re-reads the whole window. A source read again first
refreshes what it says in the chats it is already in, before it is matched: a chat that an earlier
misreading made (a parcel with a wrong number) then merges into the right one by the keys it
shares, its Live Update is withdrawn, and a tracking number no source of a chat states any more is
dropped from it. Re-reading is idempotent and silent:
each source is already linked to its chat, so cards are refolded and titles updated, nothing is
added twice, and nothing notifies. Changing **How far back** runs both again too.

## Lookback

A booking is often emailed months before the trip, long before the messages an email account keeps
on the device. So, when Tracking is first on and again on **Scan again**, each Gmail and Outlook
account searches its server once for likely bookings and orders of the last **two years** (the same
setting as the backfill) and stores
only the matches (see [email.md](email.md#lookback-for-tracking)). The backfill then reads the
window again with them.

- **Gmail:** one `UID SEARCH X-GM-RAW` on All Mail, with Gmail's own search syntax:
  `newer_than:730d ("itinerary" OR "booking reference" OR "booking confirmation" OR "confirmation
  code" OR "e-ticket" OR "boarding pass" OR "your flight" OR "flight confirmation" OR "check-in" OR
  "reservation" OR "order shipped" OR "has shipped" OR "out for delivery" OR "tracking number" OR
  "your order" OR "your trip with" OR "thanks for riding" OR "your ride")`. `X-GM-RAW` is Google's documented IMAP extension for Gmail search; that the
  `newer_than:` operator and quoted phrases behave over IMAP as in the web search is
  **[unverified]**.
- **Outlook:** a plain `UID SEARCH SINCE <date>` with an OR of `SUBJECT` and `BODY` for the same
  phrases, which any IMAP server supports.
- The connection is its own, short-lived and read-only: the mailbox is opened with `EXAMINE`, and
  bodies are fetched with `BODY.PEEK`, so nothing is marked read and no flag or label changes.
- Only the newest **600** matches per account are fetched, and only those not stored yet (by
  Message-ID), so a lookback cut short resumes where it stopped.
- The matches are stored through the usual email path: they appear in their email threads in the
  hub, like a first sync, silently, and pass the same [authentication gate](#the-authentication-gate)
  from their own `Authentication-Results` header.
- It is a **poll** under the wake policy (see [battery.md](battery.md#polls)): it runs at a poll
  pass while the phone is awake for something anyway, never in Doze and never offline, and it never
  sets an alarm. A failed search retries after 15 minutes.
- Its state is kept per account, so it runs once per account, and again for all of them on
  **Scan again**. Settings → Tracking shows how many messages it matched and stored.

## What the user sees

- **Rail** (see [views.md](views.md#channel-rail)): **Deliveries**, the parcels, is a member of the
  **Shopping** group, beside Orders (see [shopping.md](shopping.md#sidebar-and-search)); **Travel**
  is its own group, with one member per type the user has (Flights, Stays, Car rentals, Rides,
  Bookings, Trips). Each shows while it has chats, with the unread count like any channel. Tapping
  one filters the hub to its chats; a Travel member narrows to that type.
- **Hub:** each tracking chat is a standalone row with its title and its latest item.
- **Chat:** the status card floating at the top, collapsed to one line until tapped (see
  [Collapsed and expanded](#collapsed-and-expanded)), the items below it, no composer. The header's menu has
  **Refresh** (one live poll, when a service is set), **Mark delivered** on a delivery not yet
  delivered (see [Delivery](#delivery)), **Open source** on each item, and **Archive**.
- **Accounts:** a **Tracking** card. Its account settings have a **Tracking settings** shortcut to
  Settings → Tracking (see [views.md](views.md#sections)).
- **Settings → Tracking** holds:
  - **Track deliveries and flights** (on by default);
  - **How far back** to read and search (6 months, 1 year or 2 years; 2 years by default), with
    **Scan again**, and the last result,
    including what the lookback matched and stored;
  - **Show tracked emails separately in the inbox** (off);
  - **Reminders:** Check-in opens (on), Leave for the airport (off) with its lead time, Ride (off),
    Car pick-up
    (off) and Car return (off);
  - **Android Live Updates** (see [Android Live Updates](#android-live-updates)) are set in
    Settings → Notifications (see [views.md](views.md#notification-settings)), not here;
  - **Live updates for deliveries:** Off, AfterShip or Ship24, the key field, usage and budget;
  - **Live updates for flights:** Off, AviationStack or AeroAPI, the key field, usage and budget;
  - how to get each key, as in [Live updates](#live-updates).
- Removing the Tracking account deletes its chats, its keys and its stored findings; the emails
  and texts stay. Adding it again from **Add a network** turns it back on and runs the backfill.

## On the Map

The Map can show recognized parcel deliveries, flights, rides and stays, including Airbnb. It
uses the local Tracking record for each parcel, flight segment, ride or booking, with a link to
a verified original email or text. The activity is available only while Tracking and Graph are
on and the original evidence can be opened in the current profile. Hidden, excluded, redacted,
cancelled and unverifiable items are excluded. **Mine only** additionally requires an explicit
traveler, booker, rider or recipient address from the confirmation that matches an address of
the user. Mailbox delivery or a forwarded confirmation alone is insufficient.

An activity can have a named origin, destination, recorded parcel checkpoint or stay. Mux reads
the role and location only from the matching structured fields or the existing Tracking rules.
For an IATA airport it looks up the airport's published latitude and longitude in a local
subset of the December 20, 2026 [OurAirports public-domain airport data](https://ourairports.com/data/).
The bundled subset is about 90 KB. It includes scheduled airports and the airports already used by
Tracking's time-zone resolver. When the snapshot assigns the same code to more than one entry,
including a closed one, Mux omits it from the lookup.
It can also use coordinates explicitly supplied for that location or a matching phone contact
address already resolved in the local exact-address cache while that setting is on. This does
not send travel or delivery addresses to a geocoder. A later ride update repeating the same
explicit address does not replace a verified coordinate from the same endpoint's source.
The Map draws a straight line between two
distinct resolved endpoints, or keeps the available points. The line represents the endpoints
and does not show the actual route. A parcel checkpoint is the recorded location, never a live
position. A stay has a single pin.

By default the Map shows activities in progress, upcoming in the next 90 days, or finished
within the last seven days. Choosing **Past** in Map filters reads all eligible older tracked
activities retained on the device, newest first. Results appear as each page arrives. It uses the
event's relevant dates or, for deliveries lacking a dated
estimate or completion, the date of the latest verified tracking update. Records with no
resolvable location stay available in Tracking. Viewing the Map does not rescan mail, fetch
provider data or create new Tracking records.

`graph.map.activities` accepts `profile_id`, `mine_only`, optional `period` (`upcoming_recent`
or `past`) and an optional opaque `cursor`. It returns `activities` and, while more candidates
remain, `next_cursor`. Each activity contains an opaque `id`, `kind`, `title`,
`start` and `end` in Unix milliseconds, `status` (`upcoming`, `recent` or `past`), `owned`,
`source_label`, resolved `points` and a `source` pointer. A point has a `lat`, `lon`, `label`
and `role` (`origin`, `destination`, `current` or `stay`). The pointer gives
`conversation_id` and `item_id`. `graph.map.activity_source` accepts the same profile, Mine
only and period filters with an activity `id` and rechecks visibility and evidence before
returning the source pointer.

## In search

Hub search finds tracked items (see [views.md](views.md#hub-search)):

- **By code**, exactly (spacing, dashes and case ignored): tracking numbers, order numbers,
  booking codes (PNR), confirmation numbers and flight numbers ("AC856"). A code match ranks at
  the top of the list.
- **By name and place**: the store, item, carrier, airline (name and code), departure and arrival
  airports and their cities, hotel name and address, rental company, event or restaurant name,
  and the chat's title. A trip chat is found by its name and by what its legs are found by.
- Each result shows the status card's one line, the title and the status ("📦 Example Shop: Wool
  socks · Out for delivery"), and opens the tracking chat; a trip is its trip chat and opens it.
- The hub's type chips **Deliveries**, **Flights**, **Stays**, **Car rentals**, **Bookings**
  (trains, buses, events, restaurants) and **Trips** narrow search to one kind; a chip shows only
  while there is an item of its kind. With no query, a chip lists its items active first, then
  past ones.
- Search follows the channel rail; under **Deliveries** or **Travel** it covers their tracking chats. The
  `tracking` items in the chats are searchable like any other message.

## Store

See [data-model.md](data-model.md#tracking).

## Core API

- `tracking.status`: whether Tracking is on, the active count (deliveries, flights, other), the
  backfill's state and last result, reminder settings, and per service whether a key is set, the
  month's usage, the budget and the last error.
- `tracking.set`: `enabled`, `delivery_service` (`off`, `aftership`, `ship24`), `flight_service`
  (`off`, `aviationstack`, `aeroapi`), `checkin_reminder`, `leave_reminder`,
  `leave_minutes`, `budgets` (by service), and the [Android Live Updates](#android-live-updates)
  switches `live_updates` (on by default), `live_deliveries` (on), `live_flights` (on) and
  `live_rides` (off), kept in the `tracking` preference scope. Answers `tracking.status`, which
  carries them too.
- `tracking.live`: the Live Update candidates (see [How it updates](#how-it-updates)), each with
  its chat, kind, title, status and stage, the times its window and progress need (expected day,
  departure and arrival instants and local times, pick-up), the gate, terminal, delay, copy value
  and track link, the latest update's line, and `muted` when its profile is off; and the four
  switches. Only kinds whose switch is on; empty while Tracking or Live Updates are off.
- `tracking.set_key`: `service` and `key`; an empty key deletes it.
- `tracking.rescan`: runs the backfill again.
- `tracking.card`: `conversation_id` → the status card, or for a trip the trip card with its
  `legs`.
- `channel.items` on a tracking chat or trip answers the gathered items, each source with `via`
  (`label`, `authenticated`, its own `conversation_id`).
- `tracking.split_auto` (`conversation_id`): Split on a delivery grouped automatically.
- `tracking.mark_delivered` (`conversation_id`): Mark delivered on a delivery → its card. The card
  carries `marked_delivered` while the mark is what makes it Delivered.
- `tracking.trip_split` (`conversation_id`), `tracking.trip_join` (`conversation_id`,
  `into_conversation_id`) and `tracking.trip_candidates` (`conversation_id` of a trip).
- `tracking.refresh`: `conversation_id` → polls its service now, within the budget.
- Events: `tracking.changed` when a card, the active count or the status changes;
  `tracking.live` after such a change and at each live tick.

## Privacy and logging

- Detection runs on the device. Without a service set, nothing about a delivery or flight leaves
  the phone.
- With a service set, only the tracking number and carrier (deliveries) or the flight number and
  date (flights) are sent to it, with the user's key. Never names, addresses, booking codes or
  email text.
- Logs carry counts and kinds only: never tracking numbers, booking codes, names, addresses,
  subjects or message text (see [safety.md](safety.md)).
