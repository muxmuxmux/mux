package io.most.shared

import androidx.compose.material3.MaterialTheme
import androidx.compose.ui.ExperimentalComposeUiApi
import androidx.compose.ui.ImageComposeScene
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.input.pointer.PointerEventType
import androidx.compose.ui.input.pointer.PointerType
import androidx.compose.ui.unit.Density
import kotlin.test.Test
import kotlin.test.assertEquals

@OptIn(ExperimentalComposeUiApi::class)
class AnalyzerReviewOffscreenTest {
    @Test
    fun reviewRowOpensExactProposalAtCompactAndWideWidths() {
        for (width in listOf(350, 1024)) {
            val proposal = AnalyzerReview(42, "fixture-revision", "review", "Check the fixture delivery",
                "The sources disagree", 20, FollowUpEvidence(19, 42))
            var opened: Pair<Long, String>? = null
            val scene = ImageComposeScene(width, 100, Density(1f, 1.25f)) {
                MaterialTheme { AnalyzerReviewRow(proposal) { opened = proposal.itemId to proposal.reviewRevision } }
            }
            try {
                scene.render().close()
                val tap = Offset(width / 2f, 20f)
                scene.sendPointerEvent(PointerEventType.Press, tap, type = PointerType.Touch)
                scene.sendPointerEvent(PointerEventType.Release, tap, type = PointerType.Touch)
                assertEquals(42L to "fixture-revision", opened)
            } finally { scene.close() }
        }
    }
}
