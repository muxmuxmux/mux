package io.most.shared

import kotlin.test.Test
import kotlin.test.assertFalse
import kotlin.test.assertTrue

class AnalyzerEvalSaveTest {
    @Test
    fun refreshKeepsInFlightPickerAndHidesOldSources() {
        val review = AnalyzerEvalSaveState(activityId = 14)
        review.start()
        assertTrue(review.refreshAccess())
        assertTrue(review.saving)
        assertTrue(review.sourcesInvalidated)

        review.finish()
        assertFalse(review.saving)
        assertTrue(review.sourcesInvalidated)
        assertFalse(review.refreshAccess())
    }

    @Test
    fun cancellationWithoutAccessRefreshKeepsReviewReusable() {
        val review = AnalyzerEvalSaveState(activityId = 14)
        review.start()
        review.finish()
        assertFalse(review.saving)
        assertFalse(review.sourcesInvalidated)
    }
}
