package io.most.shared

import androidx.compose.ui.graphics.ImageBitmap
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.CoroutineStart
import kotlinx.coroutines.Job
import kotlinx.coroutines.launch
import kotlinx.coroutines.test.runTest
import kotlin.test.Test
import kotlin.test.assertFalse
import kotlin.test.assertSame
import kotlin.test.assertTrue

class MediaViewerRegionTest {
    private class Source : ViewerRegionSource {
        var closed = false
        override fun decode(info: ViewerImageInfo, r: SourceRect, sample: Int): ImageBitmap? = null
        override fun close() { closed = true }
    }

    @Test
    fun aRegionSourceOpenedForThePageStaysOpen() = runTest {
        val source = Source()
        assertSame(source, openViewerRegionOrClose("photo.jpg") { source })
        assertFalse(source.closed)
    }

    @Test
    fun aRegionSourceThatOpensAfterThePageWasLeftIsClosed() = runTest {
        val source = Source()
        val opening = CompletableDeferred<Unit>()
        lateinit var page: Job
        page = launch(start = CoroutineStart.LAZY) {
            openViewerRegionOrClose("photo.jpg") {
                // The page goes away while the file is being opened.
                page.cancel()
                opening.complete(Unit)
                source
            }
        }
        page.start()
        opening.await()
        page.join()
        assertTrue(source.closed)
    }
}
