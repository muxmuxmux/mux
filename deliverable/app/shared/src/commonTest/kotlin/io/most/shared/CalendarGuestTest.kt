package io.most.shared

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNull

class CalendarGuestTest {
    @Test
    fun exactTypedEmailRejectsDisplayNamesMultipleAddressesAndMalformedAddresses() {
        assertEquals("Alice.Smith+events@example.com", calendarGuestEmail("  Alice.Smith+events@example.com  "))
        for (invalid in listOf("Alice <alice@example.com>", "alice@example.com,bob@example.com",
            "alice@example", ".alice@example.com", "alice..smith@example.com", "alice@-example.com")) {
            assertNull(calendarGuestEmail(invalid), invalid)
        }
    }

    @Test
    fun aMergedContactOffersEveryDistinctValidAddress() {
        val person = PersonSummary(1, "Alice", identities = listOf(
            IdentityInfo(1, emails = listOf("Alice@example.com", "broken")),
            IdentityInfo(2, emails = listOf("alice@example.com", "alicesmith@example.com")),
        ))
        assertEquals(listOf(CalendarGuest("Alice@example.com", "Alice"), CalendarGuest("alicesmith@example.com", "Alice")),
            calendarContactAddresses(person))
        assertEquals(emptyList(), calendarContactAddresses(PersonSummary(2, "Bob")))
    }
}
