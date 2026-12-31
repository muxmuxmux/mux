package io.most.shared

import kotlinx.coroutines.test.runTest
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertTrue

class OneTimeCodeBannerOffscreenTest {
    @Test
    fun copyKeepsTheOfferOnFailureAndDismissesItAfterRetry() = runTest {
        val api = Api(FakeCore())
        val offer = OneTimeCode(7, 9102, "284160", "284 160", "Example", "gmessages", "",
            nowMillis() + 60_000, "high", false)
        val attempts = mutableListOf<String>()
        OneTimeCodeState.offer(offer)
        try {
            probePage({
                OneTimeCodeBanner(api, copyCode = {
                    attempts += it.code
                    attempts.size == 2
                }, onOpen = { _, _ -> error("Copy opened the conversation") })
            }) {
                awaitText("284 160")
                click("Copy")
                awaitText("Couldn’t copy the code. Try again.")
                assertTrue(shows("284 160"))
                click("Copy")
                await("the copied code to dismiss") { !shows("284 160") }
                assertEquals(listOf("284160", "284160"), attempts)
            }
        } finally {
            OneTimeCodeState.handled(offer.itemId)
        }
    }
}
