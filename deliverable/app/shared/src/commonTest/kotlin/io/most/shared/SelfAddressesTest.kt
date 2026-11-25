package io.most.shared

import kotlin.test.Test
import kotlin.test.assertEquals

class SelfAddressesTest {
    @Test
    fun notesSayWhereAnAddressCameFrom() {
        assertEquals("From your account", selfAddressNote(SelfAddress(network = "gmail", nativeId = "alice@example.com", account = true)))
        assertEquals("Marked by you", selfAddressNote(SelfAddress(network = "gmail", nativeId = "alice.alias@example.com", marked = true)))
        assertEquals("On 1 message you sent", selfCandidateNote(SelfAddress(nativeId = "alice.alias@example.com", messages = 1)))
        assertEquals("On 3 messages you sent", selfCandidateNote(SelfAddress(nativeId = "alice.alias@example.com", messages = 3)))
    }

    @Test
    fun myAddressesIsUnderPeopleAndContacts() {
        assertEquals(SettingsSection.Contacts, SettingsSection.MyAddresses.parentSection)
        assertEquals(SettingsTarget.Page(SettingsSection.MyAddresses), settingsRoute("my-addresses"))
    }
}
