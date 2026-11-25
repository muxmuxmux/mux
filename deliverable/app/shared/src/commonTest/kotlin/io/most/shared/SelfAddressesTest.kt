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
    fun profileMenuMarksAndUnmarks() {
        val other = PersonDetail(id = 5, identities = listOf(IdentityInfo(id = 50)))
        assertEquals(listOf(ProfileMenuItem("This is me", ProfileMenuAction.MarkSelf(5))), profileSelfMenuItems(other))

        val marked = PersonDetail(id = 6, isSelf = true, identities = listOf(IdentityInfo(id = 60), IdentityInfo(id = 61)), selfMarked = listOf(60, 61))
        assertEquals(listOf(ProfileMenuItem("This isn't me", ProfileMenuAction.UnmarkSelf(listOf(60, 61)))), profileSelfMenuItems(marked))

        // Marks from accounts cannot be undone, and the menu says so.
        val account = PersonDetail(id = 7, isSelf = true, identities = listOf(IdentityInfo(id = 70)))
        assertEquals(listOf(ProfileMenuItem("You, from your accounts: this can't be undone", null)), profileSelfMenuItems(account))
        val mixed = PersonDetail(id = 8, isSelf = true, identities = listOf(IdentityInfo(id = 80), IdentityInfo(id = 81)), selfMarked = listOf(81))
        assertEquals(listOf(ProfileMenuItem("This isn't me", ProfileMenuAction.UnmarkSelf(listOf(81))),
            ProfileMenuItem("Addresses from your accounts stay yours", null)), profileSelfMenuItems(mixed))
    }

    @Test
    fun myAddressesIsUnderPeopleAndContacts() {
        assertEquals(SettingsSection.Contacts, SettingsSection.MyAddresses.parentSection)
        assertEquals(SettingsTarget.Page(SettingsSection.MyAddresses), settingsRoute("my-addresses"))
    }
}
