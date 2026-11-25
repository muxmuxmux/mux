package io.most.shared

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertTrue

/** Opening a person (views.md "Opening a person"): no empty chat for someone who can't be written to. */
class PersonEntryTest {
    private val gphotosOnly = PersonDetail(
        id = 7, displayName = "Carol Diaz", networks = listOf("gphotos"),
        identities = listOf(IdentityInfo(id = 70, network = "gphotos", nativeId = "carol diaz", displayName = "Carol Diaz")),
    )

    @Test
    fun aGooglePhotosOnlyPersonOpensTheirProfile() {
        assertFalse(canMessage(gphotosOnly, emptyList()))
        assertEquals(Screen.Profile(7), personEntryScreen(gphotosOnly, emptyList()))
    }

    @Test
    fun aPersonWithAChatOpensThePersonView() {
        val p = gphotosOnly.copy(channels = listOf(PersonChannel(id = 1, network = "telegram", kind = "dm")))
        assertTrue(canMessage(p, emptyList()))
        assertEquals(Screen.Person(7), personEntryScreen(p, emptyList()))
    }

    @Test
    fun aNetworkToStartAChatOnOrAnAddressIsAWayToWrite() {
        val startable = gphotosOnly.copy(newChats = listOf(NewChatOption(network = "telegram", available = true)))
        assertEquals(Screen.Person(7), personEntryScreen(startable, emptyList()))
        // A network that cannot start the chat is no way to write.
        val blocked = gphotosOnly.copy(newChats = listOf(NewChatOption(network = "telegram", available = false, reason = "Not logged in")))
        assertEquals(Screen.Profile(7), personEntryScreen(blocked, emptyList()))
        assertEquals(Screen.Person(7), personEntryScreen(gphotosOnly, listOf(EmailAddressOption("carol@example.com"))))
    }

    @Test
    fun theUsersOwnPersonHasNoMessage() {
        val self = gphotosOnly.copy(isSelf = true, channels = listOf(PersonChannel(id = 1, network = "telegram")))
        assertFalse(canMessage(self, emptyList()))
    }

    @Test
    fun theNoChatsLineNamesThePerson() {
        assertEquals("No chats with Carol yet", noChatsLine("Carol Diaz"))
        assertEquals("No chats with this person yet", noChatsLine(""))
    }

    @Test
    fun aGooglePhotosOnlyProfileShowsItsSections() {
        // Graph on, a Google Photos identity, places and facts: Channels, About, Photos, Places, Connections.
        val sections = profileSections(ProfileContent(identityRows = 1, graphOn = true, aboutFacts = 2, places = 1, googlePhotos = true))
        assertEquals(listOf(ProfileSection.Channels, ProfileSection.About, ProfileSection.Photos, ProfileSection.Places,
            ProfileSection.Connections), sections)
    }

    @Test
    fun aViewerPersonChipOpensTheProfile() {
        val stack = BackStack(Screen.Hub, Screen.GPhotosTimeline(3, "Alice"))
        applyNavRequest(stack, NavRequest.Profile(7))
        assertEquals(Screen.Profile(7), stack.top.screen)
        // A second tap does not stack a copy.
        applyNavRequest(stack, NavRequest.Profile(7))
        assertEquals(3, stack.size)
    }
}
