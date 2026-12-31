package io.most.shared

import kotlin.test.Test
import kotlin.test.assertFalse
import kotlin.test.assertTrue

class AnalyzerEvalBytesTest {
    @Test
    fun savedBytesMustEqualTheEntireFixture() {
        val bytes = "Résumé. 📎".encodeToByteArray()
        assertTrue(bytes.inputStream().matchesAnalyzerEval(bytes))
        assertFalse(bytes.copyOf(bytes.size - 1).inputStream().matchesAnalyzerEval(bytes))
        assertFalse((bytes + 0.toByte()).inputStream().matchesAnalyzerEval(bytes))
        val changed = bytes.copyOf().also { it[2] = 0 }
        assertFalse(changed.inputStream().matchesAnalyzerEval(bytes))
    }
}
