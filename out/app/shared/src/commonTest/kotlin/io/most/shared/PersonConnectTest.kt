package io.most.shared

import kotlin.test.Test
import kotlin.test.assertEquals

// people.md "Connect and add".
class PersonConnectTest {
    @Test
    fun networkIconsExposeTheActionAndKnownState() {
        assertEquals("Open in Contacts · In your contacts", connectActionLabel(
            ConnectOption(kind = "open_phone_contact", label = "Open in Contacts", state = "In your contacts")))
        assertEquals("Discord · Friends", connectActionLabel(
            ConnectOption(kind = "add", displayName = "Discord", label = "Add friend", state = "Friends")))
        assertEquals("Open Discord chat · Friends", connectActionLabel(
            ConnectOption(kind = "open_app", displayName = "Discord", label = "Open Discord chat", state = "Friends")))
    }

    @Test
    fun discordProfileLookupUsesOnlyCanonicalUserLinks() {
        assertEquals("12345", discordProfileId("https://discord.com/users/12345"))
        assertEquals(null, discordProfileId("https://discord.com.example.org/users/12345"))
        assertEquals(null, discordProfileId("https://discord.com/channels/@me/12345"))
    }
    @Test
    fun phoneContactsOnlyWhereThereIsAnAddressBook() {
        val options = listOf(ConnectOption(kind = "add", network = "telegram"), ConnectOption(kind = "phone_contact", network = "androidcontacts"))
        assertEquals(listOf("add", "phone_contact"), visibleConnectOptions(options, hasAddressBook = true).map { it.kind })
        assertEquals(listOf("add"), visibleConnectOptions(options, hasAddressBook = false).map { it.kind })
    }

    @Test
    fun confirmationNamesTheNetwork() {
        assertEquals("Add friend — Alice on Discord?",
            connectConfirmTitle(ConnectOption(kind = "add", label = "Add friend", displayName = "Discord"), "Alice Example"))
        assertEquals("Start a chat with Bob on Matrix?",
            connectConfirmTitle(ConnectOption(kind = "start_chat", displayName = "Matrix"), "Bob"))
    }
}
