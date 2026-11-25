package io.most.shared

import kotlin.test.Test
import kotlin.test.assertEquals

/** The rail as a two-stage drawer: closed, icons, labels (views.md "Channel rail"). */
class RailDrawerTest {
    // Px stops: the icon rail is 56 wide, the drawer with names 280; a flick is 400 px/s.
    private val icons = 56f
    private val labels = 280f
    private val flick = 400f

    private fun snap(at: Float, v: Float = 0f, canClose: Boolean = true) = railSnap(at, v, flick, icons, labels, canClose)

    @Test
    fun aSlowReleaseSnapsToTheNearestStop() {
        assertEquals(RailStage.Closed, snap(0f))
        assertEquals(RailStage.Closed, snap(27f))
        assertEquals(RailStage.Icons, snap(29f))
        assertEquals(RailStage.Icons, snap(56f))
        assertEquals(RailStage.Icons, snap(160f))
        assertEquals(RailStage.Labels, snap(170f))
        assertEquals(RailStage.Labels, snap(280f))
        // Below the flick speed the velocity does not count.
        assertEquals(RailStage.Icons, snap(100f, v = 399f))
        assertEquals(RailStage.Icons, snap(40f, v = -399f))
    }

    @Test
    fun aFlickGoesOnToTheNextStopInItsDirection() {
        // Opening: from a little way in, a flick right stops at icons, not all the way to labels.
        assertEquals(RailStage.Icons, snap(10f, v = 1200f))
        // Past icons, a flick right widens to labels even close to icons.
        assertEquals(RailStage.Labels, snap(70f, v = 1200f))
        // Resting at icons, a flick right goes to labels; a flick left closes.
        assertEquals(RailStage.Labels, snap(56f, v = 900f))
        assertEquals(RailStage.Closed, snap(56f, v = -900f))
        // Closing steps down one stage: from near labels a flick left stops at icons.
        assertEquals(RailStage.Icons, snap(260f, v = -1200f))
        assertEquals(RailStage.Closed, snap(50f, v = -1200f))
        // At the ends a flick past them stays there.
        assertEquals(RailStage.Labels, snap(280f, v = 2000f))
        assertEquals(RailStage.Closed, snap(0f, v = -2000f))
    }

    @Test
    fun whereTheRailCannotCloseItMovesOnlyBetweenIconsAndLabels() {
        // A wide window: the rail is always shown.
        assertEquals(RailStage.Icons, snap(56f, v = -2000f, canClose = false))
        assertEquals(RailStage.Icons, snap(60f, canClose = false))
        assertEquals(RailStage.Labels, snap(200f, canClose = false))
        assertEquals(RailStage.Labels, snap(60f, v = 900f, canClose = false))
    }

    @Test
    fun theNamesFadeInAsTheDrawerWidens() {
        assertEquals(0f, railNamesAlpha(0f))
        assertEquals(0f, railNamesAlpha(0.3f))
        assertEquals(1f, railNamesAlpha(1f))
        assertEquals(0.5f, railNamesAlpha(0.65f), 0.001f)
    }

    @Test
    fun backAtLabelsClosesTheDrawerButAtIconsKeepsTheInboxRule() {
        val whatsapp = RailChannel("net:whatsapp", "WhatsApp", "whatsapp")
        // Edit mode first, then the open drawer, before search or the selection.
        assertEquals(HubBack.ExitEdit, hubBack(true, true, whatsapp, editing = true, drawer = true))
        assertEquals(HubBack.CloseDrawer, hubBack(true, true, whatsapp, drawer = true))
        assertEquals(HubBack.CloseDrawer, hubBack(false, false, null, drawer = true))
        // At icons (or closed) Back from a selected network still returns to Inbox, not closing the rail.
        assertEquals(HubBack.ToInbox, hubBack(false, false, whatsapp, drawer = false))
        assertEquals(HubBack.Exit, hubBack(false, false, null, drawer = false))
    }
}
