package io.most.shared

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNull

/** What translate mode may send (views.md "Composer"): only the translation of the text now in the composer. */
class ReplyComposerTranslationTest {
    private val ready = TranslatePreview.Ready("Áno, prídem", from = "en", to = "sk")

    @Test
    fun aTranslationOfAnEarlierTextIsNeverSent() {
        assertEquals(ready, sendableTranslation("Yes, I will come ", "Yes, I will come", ready))
        assertNull(sendableTranslation("Yes, I will come tomorrow", "Yes, I will come", ready))
        assertNull(textToSchedule("Yes, I will come tomorrow", translating = true,
            preview = sendableTranslation("Yes, I will come tomorrow", "Yes, I will come", ready)))
    }

    @Test
    fun anUnfinishedTranslationIsNeverSent() {
        assertNull(sendableTranslation("Hi", "Hi", null))
        assertNull(sendableTranslation("Hi", "Hi", TranslatePreview.Failed("No model")))
        assertNull(sendableTranslation("Hi", "Hi", TranslatePreview.NeedsModels(listOf("sk"), "en", "sk")))
    }
}
