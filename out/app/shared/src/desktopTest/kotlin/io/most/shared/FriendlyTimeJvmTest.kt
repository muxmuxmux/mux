package io.most.shared

import java.util.Locale
import java.util.TimeZone
import kotlin.test.Test
import kotlin.test.assertEquals

class FriendlyTimeJvmTest {
    @Test
    fun theYearIsTheSameInEveryRegion() {
        val locale = Locale.getDefault()
        val zone = TimeZone.getDefault()
        try {
            TimeZone.setDefault(TimeZone.getTimeZone("UTC"))
            for (region in listOf("en-CA", "th-TH", "ja-JP-u-ca-japanese")) {
                Locale.setDefault(Locale.forLanguageTag(region))
                val parts = localParts(1_798_156_800_000)
                assertEquals(listOf(2026, 12, 25, 5), listOf(parts.year, parts.month, parts.day, parts.weekday), region)
            }
        } finally {
            Locale.setDefault(locale)
            TimeZone.setDefault(zone)
        }
    }
}
