package io.most.shared

import kotlin.test.Test
import kotlin.test.assertEquals

class MuxAIGraniteTest {
    @Test fun downloadDoesNotSelectUntilThePinnedCacheIsAvailable() {
        val provider = MuxAIProvider(kind = "granite", localState = "needs_download")
        assertEquals(listOf(GraniteAction.Download), graniteActions(provider, selected = false))
        assertEquals(listOf(GraniteAction.Cancel), graniteActions(provider.copy(localState = "downloading"), selected = false))
        val cached = provider.copy(localState = "downloaded", ready = true)
        assertEquals(listOf(GraniteAction.Select), graniteActions(cached, selected = false))
        assertEquals(emptyList(), graniteActions(cached, selected = true))
        assertEquals(emptyList(), graniteActions(provider.copy(localState = "unsupported"), selected = false))
    }
}
