package io.most.app

import io.most.shared.AccountExportGuide
import org.junit.Assert.*
import org.junit.Test

class MetaMultipartAcquisitionTest {
    private fun part(index: Int) = MetaArchivePart(
        "fixture", "fixture-profile", AccountExportGuide.Facebook, "", "fixture-manifest", 7, index, "fixture-key",
    )

    private val indices = (1..7).toList()
    private val verified = (1..4).toSet()

    @Test fun acquiresMissingFilesInOrderWhileEarlierTransfersArePending() {
        val acquisition = MetaMultipartAcquisition()
        assertEquals(5, acquisition.next(indices, verified))
        acquisition.accept(part(5))
        assertEquals(6, acquisition.next(indices, verified))
        acquisition.accept(part(6))
        assertEquals(7, acquisition.next(indices, verified))
        acquisition.accept(part(7))
        assertNull(acquisition.next(indices, verified))
        assertEquals(3, acquisition.queued)
        assertNull(acquisition.recoverMissing(mapOf(part(5) to MetaArchivePartState.Downloading)))
    }

    @Test fun uncertainOrFailedHandoffReopensOnlyThatMissingFile() {
        val acquisition = MetaMultipartAcquisition()
        acquisition.accept(part(5))
        acquisition.accept(part(6))
        assertEquals(5, acquisition.recoverMissing(mapOf(part(5) to MetaArchivePartState.Uncertain,
            part(6) to MetaArchivePartState.Ready)))
        assertEquals(5, acquisition.next(indices, verified))
        assertEquals(7, acquisition.next(indices, verified + 5))
        assertEquals(1, acquisition.queued)
    }

    @Test fun anotherCollectionCannotRetireAnAcceptedFile() {
        val acquisition = MetaMultipartAcquisition()
        acquisition.accept(part(5))
        assertNull(acquisition.recoverMissing(mapOf(part(5).copy(collectionKey = "other") to MetaArchivePartState.Failed)))
        assertEquals(6, acquisition.next(indices, verified))
    }
    @Test fun manualTapCannotSkipTheFirstMissingPartOrRepeatAnAcceptedPart() {
        val acquisition = MetaMultipartAcquisition()
        assertTrue(acquisition.permits(5, indices, verified, null))
        assertFalse(acquisition.permits(6, indices, verified, null))
        acquisition.accept(part(5))
        assertFalse(acquisition.permits(5, indices, verified, 5))
        assertTrue(acquisition.permits(6, indices, verified, null))
        acquisition.recoverMissing(mapOf(part(5) to MetaArchivePartState.Uncertain))
        assertTrue(acquisition.permits(5, indices, verified, 5))
        assertFalse(acquisition.permits(6, indices, verified, 5))
    }
}
