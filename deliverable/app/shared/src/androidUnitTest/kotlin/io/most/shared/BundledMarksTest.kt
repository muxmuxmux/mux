package io.most.shared

import java.security.MessageDigest
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNotNull

/** The bundled bitmap marks are the files recorded in deliverable/deps.lock, unaltered. */
class BundledMarksTest {
    @Test
    fun bonjourMarkIsTheSuppliedFile() {
        val bytes = assertNotNull(BundledMarkFiles.bytes("bonjour"), "marks/bonjour.png is not bundled")
        val sha = MessageDigest.getInstance("SHA-256").digest(bytes).joinToString("") { "%02x".format(it) }
        assertEquals("6e9f4d45aa72a4d3fc77bcfb3cd6b9a29a120428958a1c989493959f03796e09", sha)
    }
}
