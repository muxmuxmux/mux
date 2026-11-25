package io.most.shared

import kotlinx.serialization.decodeFromString
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNotNull
import kotlin.test.assertNull
import kotlin.test.assertTrue

/** Android Live Updates (tracking.md "Android Live Updates"). All data is made up. */
class LiveUpdatesTest {
    private val hour = 3_600_000L
    private val min = 60_000L
    // 2026-12-12 09:00 in a made-up zone: only the instants and the day strings matter.
    private val nine = 1_796_000_000_000L
    private fun clock(now: Long = nine, today: String = "2026-12-12") = LiveClock(now, today, nine + 15 * hour)
    private val on = LiveSwitches()

    private val parcel = LiveEntry(conversationId = 3, kind = "delivery", lead = "Example Shop: Wool socks", status = "in_transit",
        statusLabel = "In transit", stage = 2, carrier = "UPS", expectedDay = "2026-12-12", copyValue = "1Z999AA10123456784",
        copyLabel = "Tracking number", trackUrl = "https://www.ups.com/track?tracknum=1Z999AA10123456784")

    private val flight = LiveEntry(conversationId = 7, kind = "flight", lead = "AC 856 YYZ→LHR", status = "on_time", fromCode = "YYZ",
        toCode = "LHR", terminal = "1", gate = "D41", departTs = nine + 9 * hour + 30 * min, departLocal = "2026-12-12T18:30",
        arriveTs = nine + 16 * hour + 30 * min, arriveLocal = "2026-12-13T06:40", checkinHours = 24, checkinKnown = true,
        copyValue = "XK7Q2P", copyLabel = "Booking code")

    @Test
    fun settingsDefaultsAreDeliveriesAndFlightsOnRidesOff() {
        val d = LiveSwitches()
        assertTrue(d.master && d.deliveries && d.flights && !d.rides)
        val s = TrackingStatus()
        assertEquals(d, s.liveSwitches)
        assertEquals(d, TrackingLive().switches)
        // The decoded answer of an older core, without the fields, keeps the defaults.
        assertEquals(d, MostJson.decodeFromString(TrackingStatus.serializer(), """{"enabled":true}""").liveSwitches)
        assertFalse(LiveSwitches(master = false).on("delivery"), "the master switch turns every kind off")
        assertFalse(d.on("lodging"), "stays get no Live Update")
    }

    @Test
    fun stagesMapToFourSegmentsWithATruck() {
        assertEquals(listOf(25, 25, 25, 25), deliverySegments())
        assertEquals(LIVE_MAX, deliverySegments().sum())
        assertEquals(listOf(25, 50, 75), deliveryPoints())
        assertEquals(listOf(0, 25, 50, 75, 100), (0..4).map { deliveryProgress(it) })
        assertEquals(0, deliveryProgress(-1))
        val spec = assertNotNull(liveUpdateFor(parcel, clock(), on, showing = false))
        assertEquals(50, spec.progress)
        assertEquals(LiveTracker.Truck, spec.tracker)
        assertEquals("Arriving today · In transit · UPS", spec.text)
        assertEquals("Today", spec.chip)
        assertEquals(clock().endOfToday, spec.endsAt)
        assertEquals("Tracking number", spec.copyLabel)
        assertTrue(spec.trackUrl.isNotEmpty() && spec.ongoing)
    }

    @Test
    fun deliveryWindowIsItsDay() {
        assertNull(liveUpdateFor(parcel.copy(expectedDay = "2026-12-13"), clock(), on, false), "tomorrow is not today")
        val out = parcel.copy(status = "out_for_delivery", stage = 3, expectedDay = "", statusTs = nine - 2 * hour)
        val spec = assertNotNull(liveUpdateFor(out, clock(), on, false))
        assertEquals("Out for delivery · UPS", spec.text)
        assertEquals(75, spec.progress)
        assertEquals(out.statusTs + LIVE_OUT_FOR_DELIVERY_MS, spec.endsAt)
        assertNull(liveUpdateFor(out.copy(statusTs = nine - 20 * hour), clock(), on, false), "a stale out for delivery")
        assertEquals("18:00", liveUpdateFor(parcel.copy(expectedBy = "18:00"), clock(), on, false)?.chip)
        assertNull(liveUpdateFor(parcel, clock(), on.copy(deliveries = false), false))
        assertNull(liveUpdateFor(parcel.copy(muted = true), clock(), on, false), "a muted profile shows none")
    }

    @Test
    fun deliveredAndExceptionsEndWithAShortState() {
        val done = parcel.copy(status = "delivered", stage = 4)
        assertNull(liveUpdateFor(done, clock(), on, showing = false), "no end state without a Live Update up")
        val spec = assertNotNull(liveUpdateFor(done, clock(), on, showing = true))
        assertFalse(spec.ongoing)
        assertEquals("Delivered · UPS", spec.text)
        assertEquals(LIVE_MAX, spec.progress)
        assertEquals(nine + LIVE_END_STATE_MS, spec.endsAt)
        val failed = parcel.copy(status = "exception", line = "Delivery attempt failed")
        assertEquals("Delivery attempt failed · UPS", liveUpdateFor(failed, clock(), on, true)?.text)
        assertEquals(false, liveUpdateFor(failed, clock(), on, true)?.ongoing)
    }

    @Test
    fun flightWindowStartsAtCheckInAndEndsAfterLanding() {
        val (start, end) = assertNotNull(flightWindow(flight))
        assertEquals(flight.departTs - 24 * hour, start)
        assertEquals(flight.arriveTs + 30 * min, end)
        val unknown = flight.copy(checkinKnown = false)
        assertEquals(flight.departTs - 4 * hour, flightWindow(unknown)?.first)
        assertNull(liveUpdateFor(unknown, clock(), on, false), "9.5 hours before departure with no known check-in")
        assertNotNull(liveUpdateFor(flight, clock(), on, false))
        assertNull(liveUpdateFor(flight, clock(now = end), on, false), "gone 30 minutes after landing")
        assertNotNull(liveUpdateFor(flight, clock(now = end - 1), on, false))
        assertNull(flightWindow(flight.copy(departTs = 0)), "no window without a departure instant")
        assertEquals(flight.departTs - 36 * hour, flightWindow(flight.copy(checkinHours = 36))?.first)
    }

    @Test
    fun beforeDepartureShowsGateAndBoarding() {
        val spec = assertNotNull(liveUpdateFor(flight, clock(), on, false))
        assertEquals("On time · Terminal 1 · Gate D41 · Boards 18:00", spec.text)
        assertEquals("D41 18:00", spec.chip)
        assertEquals(0, spec.progress)
        assertEquals(LiveTracker.Plane, spec.tracker)
        val late = flight.copy(status = "delayed", delayMin = 45, departLocal = "2026-12-12T09:25", gate = "C32", gateChanged = true)
        val l = assertNotNull(liveUpdateFor(late, clock(), on, false))
        assertEquals("Delayed 45 min · departs 09:25 · Terminal 1 · Gate changed to C32 · Boards 08:55", l.text)
        assertEquals("C32 8:55", l.chip)
        assertEquals("8:55", liveUpdateFor(late.copy(gate = ""), clock(), on, false)?.chip)
    }

    @Test
    fun planeMovesAlongTheFlightFromItsTimes() {
        assertEquals(0f, flightFraction(100, 200, 50))
        assertEquals(0.5f, flightFraction(100, 200, 150))
        assertEquals(1f, flightFraction(100, 200, 250))
        assertEquals(0f, flightFraction(0, 200, 150))
        val mid = flight.departTs + (flight.arriveTs - flight.departTs) / 4
        val spec = assertNotNull(liveUpdateFor(flight, clock(now = mid), on, false))
        assertEquals(25, spec.progress)
        assertEquals("In the air · YYZ→LHR · lands 06:40", spec.text)
        assertEquals("06:40", spec.chip)
        val landed = assertNotNull(liveUpdateFor(flight, clock(now = flight.arriveTs + 5 * min), on, false))
        assertEquals(LIVE_MAX, landed.progress)
        assertEquals("Landed · 06:40", landed.text)
    }

    @Test
    fun cancelledFlightEndsWithAShortState() {
        val c = flight.copy(status = "cancelled")
        assertNull(liveUpdateFor(c, clock(), on, false))
        val spec = assertNotNull(liveUpdateFor(c, clock(), on, true))
        assertFalse(spec.ongoing)
        assertEquals("Cancelled", spec.text)
    }

    @Test
    fun scheduledRidesCountDownAndAreOffByDefault() {
        val ride = LiveEntry(conversationId = 9, kind = "ride", lead = "Uber · Example St → Toronto Pearson", status = "scheduled",
            service = "Uber", pickupTs = nine + 30 * min, pickupLocal = "2026-12-12T09:30", pickup = "Example St")
        assertNull(liveUpdateFor(ride, clock(), on, false), "rides are off by default")
        val rides = on.copy(rides = true)
        val spec = assertNotNull(liveUpdateFor(ride, clock(), rides, false))
        assertEquals("Uber · pick-up 09:30 · Example St", spec.text)
        assertEquals(ride.pickupTs, spec.countdownTo)
        assertNull(spec.chip, "the chip is the countdown")
        assertEquals(50, spec.progress)
        assertEquals(LiveTracker.Car, spec.tracker)
        assertEquals(ride.pickupTs, spec.endsAt)
        assertNull(liveUpdateFor(ride, clock(now = nine - 31 * min), rides, false), "more than an hour ahead")
        assertNull(liveUpdateFor(ride, clock(now = ride.pickupTs), rides, false), "ends at pick-up")
        assertNull(liveUpdateFor(ride.copy(status = "arriving"), clock(), rides, true), "the ride app's own Live Update takes over")
    }

    @Test
    fun clocksAndBoarding() {
        assertEquals("18:30", clockOf("2026-12-12T18:30"))
        assertEquals("", clockOf("2026-12-12"))
        assertEquals("23:45", clockBefore("2026-12-13T00:15", 30))
        assertEquals("", clockBefore("", 30))
        assertEquals("9:10", shortClock("09:10"))
        assertEquals("19:10", shortClock("19:10"))
    }

    @Test
    fun liveUpdatesListsOnlyThoseThatShow() {
        val live = TrackingLive(entries = listOf(parcel, flight, parcel.copy(conversationId = 4, expectedDay = "2026-12-20")))
        assertEquals(listOf(3L, 7L), liveUpdates(live, clock(), emptySet()).map { it.conversationId })
        assertEquals(listOf(7L), liveUpdates(live.copy(liveDeliveries = false), clock(), emptySet()).map { it.conversationId })
        assertEquals(emptyList(), liveUpdates(live.copy(liveUpdates = false), clock(), emptySet()))
    }

    /**
     * The phone's report: one candidate, nothing posted. The candidate was a parcel already delivered
     * before any Live Update showed (the core keeps it a candidate for its short Delivered state), and
     * the other parcel was expected two days later. Neither shows, and the log line says why.
     */
    @Test
    fun deliveredBeforeAnyShowedPostsNothingAndTheLogSaysWhy() {
        val delivered = parcel.copy(status = "delivered", stage = 4, expectedDay = "2026-12-12")
        val live = TrackingLive(entries = listOf(delivered))
        val specs = liveUpdates(live, clock(), showing = emptySet())
        assertEquals(emptyList(), specs)
        val line = liveLogLine(live, specs)
        assertTrue("1 candidates (1 deliveries, 0 flights, 0 rides), 0 shown" in line, line)
        assertTrue("1 ended before one showed" in line, line)
        assertTrue("1Z" !in line && "Example" !in line, "counts only: $line")
        assertEquals(1, liveUpdates(live, clock(), showing = setOf(3L)).size, "with its Live Update up, Delivered shows")
        val later = TrackingLive(entries = listOf(parcel.copy(expectedDay = "2026-12-14")))
        assertTrue("1 outside their window" in liveLogLine(later, liveUpdates(later, clock(), emptySet())))
    }

    /** After a restart the shade is read back, so an update left up still gets its end state. */
    @Test
    fun showingIsRestoredFromTheShade() {
        val shade = listOf(LiveActive("live_updates", true, 3), LiveActive("live_updates", false, 4),
            LiveActive("msg2_gmail", true, 5), LiveActive("live_updates", true, 0))
        val showing = liveShowingFrom(shade, "live_updates")
        assertEquals(setOf(3L), showing)
        val delivered = TrackingLive(entries = listOf(parcel.copy(status = "delivered", stage = 4)))
        assertEquals(false, liveUpdates(delivered, clock(), showing).single().ongoing)
    }

    @Test
    fun promotionRowWords() {
        assertEquals("Allowed", livePromotionText(LivePromotion.Allowed).first)
        assertEquals("Blocked", livePromotionText(LivePromotion.Blocked).first)
        assertEquals("Shown as ordinary ongoing notifications", livePromotionText(LivePromotion.NotAvailable).second)
    }

    @Test
    fun theLargeIconIsTheChatsPicture() {
        val pic = "mxc://most.local/mosaic1"
        assertEquals(pic, liveUpdateFor(parcel.copy(avatar = pic), clock(), on, false)?.avatar)
        assertEquals(pic, liveUpdateFor(flight.copy(avatar = pic), clock(nine + 2 * hour), on, false)?.avatar)
        assertEquals("", liveUpdateFor(parcel, clock(), on, false)?.avatar, "no picture: the default icon")
        assertEquals(pic, MostJson.decodeFromString<LiveEntry>("""{"conversation_id":3,"kind":"delivery","avatar":"$pic"}""").avatar)
    }

    @Test
    fun thePictureIsTheStartIconWhenPromotedElseTheLargeIcon() {
        val pic = "mxc://most.local/mosaic1"
        val ongoing = liveUpdateFor(parcel.copy(avatar = pic), clock(), on, false)!!
        assertEquals(LivePicturePlace.ProgressStart, livePicturePlace(ongoing, 36, true), "Android 16, promoted")
        assertEquals(LivePicturePlace.ProgressStart, livePicturePlace(ongoing, 37, true))
        assertEquals(LivePicturePlace.LargeIcon, livePicturePlace(ongoing, 36, false), "the user's Live Updates switch off")
        assertEquals(LivePicturePlace.LargeIcon, livePicturePlace(ongoing, 35, true), "Android 15: no ProgressStyle")
        assertEquals(LivePicturePlace.LargeIcon, livePicturePlace(ongoing, 29, false))
        val ended = liveUpdateFor(parcel.copy(avatar = pic, status = "delivered", stage = 4), clock(), on, true)!!
        assertFalse(ended.ongoing)
        assertEquals(LivePicturePlace.LargeIcon, livePicturePlace(ended, 36, true), "an end state is not promoted")
        val none = liveUpdateFor(parcel, clock(), on, false)!!
        assertEquals(LivePicturePlace.None, livePicturePlace(none, 36, true), "no picture: neither icon")
        assertEquals(LivePicturePlace.None, livePicturePlace(none, 33, false))
    }

    @Test
    fun aTrackingChatsTopBarShowsItsHubPicture() {
        val pic = "mxc://most.local/mosaic1"
        assertEquals(pic, chatHeaderPicture(Conversation(id = 3, network = TrackingNetwork, title = "Example Shop: Wool socks", avatar = pic)))
        assertEquals("", chatHeaderPicture(Conversation(id = 3, network = TrackingNetwork, title = "Example Shop: Wool socks")),
            "no picture: the same fallback as the hub row")
        assertNull(chatHeaderPicture(Conversation(id = 4, network = "whatsapp", title = "Alice", avatar = pic)))
    }
}
