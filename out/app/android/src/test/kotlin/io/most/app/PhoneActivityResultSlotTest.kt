package io.most.app

import kotlinx.coroutines.runBlocking
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class PhoneActivityResultSlotTest {
    @Test
    fun cancelledPickerKeepsItsSlotUntilItsResultReturns() {
        val slot = PhoneActivityResultSlot()
        val first = checkNotNull(slot.begin(PhoneActivityResultKind.OnePhoto))
        first.answer.cancel()

        assertNull(slot.begin(PhoneActivityResultKind.OnePhoto))
        assertNull(slot.begin(PhoneActivityResultKind.TwoPhotos))
        slot.delivered(PhoneActivityResultKind.TwoPhotos, listOf("different launcher"))
        assertNull(slot.begin(PhoneActivityResultKind.OnePhoto))
        slot.delivered(PhoneActivityResultKind.OnePhoto, listOf("discarded result"))
        assertTrue(first.answer.isCancelled)

        val second = checkNotNull(slot.begin(PhoneActivityResultKind.OnePhoto))
        assertFalse(second.answer.isCompleted)
        slot.delivered(PhoneActivityResultKind.OnePhoto, listOf("second result"))
        assertEquals(listOf("second result"), runBlocking { second.answer.await() })
    }

    @Test
    fun aDifferentLauncherCannotResolveThePendingOperation() {
        val slot = PhoneActivityResultSlot()
        val request = checkNotNull(slot.begin(PhoneActivityResultKind.Contact))
        slot.delivered(PhoneActivityResultKind.Camera, true)
        assertFalse(request.answer.isCompleted)
        slot.delivered(PhoneActivityResultKind.Contact, "picked row")
        assertEquals("picked row", runBlocking { request.answer.await() })
    }

    @Test
    fun cancellingForRecreationRetainsOnlyTheOldLaunchUntilItDrains() {
        val retained = PhoneActivityResultSlot()
        val request = checkNotNull(retained.begin(PhoneActivityResultKind.Camera))
        retained.cancelWaiting()

        assertTrue(request.answer.isCancelled)
        assertNull(retained.begin(PhoneActivityResultKind.Camera))
        retained.delivered(PhoneActivityResultKind.Camera, true)
        val next = checkNotNull(retained.begin(PhoneActivityResultKind.Camera))
        assertFalse(next.answer.isCompleted)
        retained.delivered(PhoneActivityResultKind.Camera, false)
        assertEquals(false, runBlocking { next.answer.await() })
    }

    @Test
    fun failedLaunchAndFinalShutdownReleaseOnlyTheirOwnOperation() {
        val slot = PhoneActivityResultSlot()
        val failed = checkNotNull(slot.begin(PhoneActivityResultKind.TwoPhotos))
        slot.launchFailed(failed)
        assertTrue(failed.answer.isCancelled)

        val pending = checkNotNull(slot.begin(PhoneActivityResultKind.TwoPhotos))
        slot.launchFailed(failed)
        assertFalse(pending.answer.isCompleted)
        slot.close()
        assertTrue(pending.answer.isCancelled)
        slot.delivered(PhoneActivityResultKind.TwoPhotos, listOf("discarded after shutdown"))
        assertNull(slot.begin(PhoneActivityResultKind.TwoPhotos))
    }
}
