package io.most.shared

import kotlin.test.Test
import kotlin.test.assertEquals

/** The pin strip's tiers (views.md "Pinning"). */
class StripTilesTest {
    private fun story(id: Long, network: String, ts: Long, viewed: Boolean = false) = GraphStoryPerson(GraphPerson(id, "P$id"), listOf(network),
        unseenTs = if (viewed) 0 else ts, preview = GraphStoryPreview(key = "$network:$id", ts = ts, network = network))

    private fun status(id: Long, network: String, ts: Long, kind: String = "") = GraphStoryPerson(GraphPerson(id, "P$id"), listOf(network),
        preview = GraphStoryPreview(key = if (kind.isBlank()) "$network:$id" else "", kind = kind, ts = ts, network = network, status = true))

    @Test
    fun storiesRoundRobinAcrossNetworksNewestFirstWithinEach() {
        val wa1 = story(1, "whatsapp", 100)
        val wa2 = story(2, "whatsapp", 90)
        val wa3 = story(3, "whatsapp", 80)
        val tg1 = story(4, "telegram", 95)
        val tg2 = story(5, "telegram", 10)
        val fb1 = story(6, "messenger", 50)
        assertEquals(listOf(wa1, tg1, fb1, wa2, tg2, wa3), interleaveStories(listOf(wa3, tg2, fb1, wa1, wa2, tg1)))
    }

    @Test
    fun defaultOrderShowsNearbyThenOnlineStoriesAndActivityAfterThePins() {
        val pin = Thread("person:1", kind = "person", personId = 1)
        val pinnedStory = story(1, "whatsapp", 500)
        val ig = story(2, "instagram", 300)
        val wa = story(3, "whatsapp", 200)
        val discord = status(4, "discord", 400, kind = "discord_status")
        val slack = status(5, "slack", 450)
        val playing = SteamPlayingContact(6, "Frank", "", "Fixture Game")
        val onlineStoryPerson = OnlineContact(2, "P2", networks = listOf("messenger"))
        val onlinePinned = OnlineContact(1, "P1", networks = listOf("discord"))
        val onlinePlaying = OnlineContact(6, "Frank", networks = listOf("steam"))
        val gina = OnlineContact(7, "Gina", networks = listOf("messenger"))
        val nearby = NearbyEndpoint("localsend", "wifi", "device", "Laptop")
        val separatePlaying = SteamPlayingContact(9, "Ira", "", "Fixture Game")
        val tiles = stripTiles(listOf(pin), listOf(pinnedStory, discord, wa, slack, ig), listOf(playing, separatePlaying),
            listOf(onlineStoryPerson, onlinePinned, onlinePlaying, gina), listOf(nearby))
        assertEquals(listOf<StripTile>(
            StripTile.Nearby(nearby),
            StripTile.Online(onlineStoryPerson), StripTile.Online(onlinePlaying), StripTile.Online(gina),
            StripTile.Story(wa), StripTile.Status(slack), StripTile.Status(discord),
            StripTile.Playing(separatePlaying),
        ), tiles)
        assertEquals(listOf("person:1", nearby.key, "online:2", "online:6", "online:7", "story:3", "status:5", "status:4", separatePlaying.key),
            pinStripPositions(listOf(pin.id), emptyList(), tiles.map { it.key }).keys.toList())
    }

    @Test
    fun aFriendStatusWithoutTheStatusFlagIsStillAStatus() {
        val line = GraphStoryPerson(GraphPerson(8, "Hana"), listOf("line"), preview = GraphStoryPreview(kind = "line_status", ts = 1))
        assertEquals(listOf<StripTile>(StripTile.Status(line)), stripTiles(emptyList(), listOf(line), emptyList(), emptyList(), emptyList()))
    }

    @Test
    fun viewedStoriesFollowUnviewedStoriesAndStatusesInTheirOwnCategory() {
        val newIg = story(1, "instagram", 300)
        val newWa = story(2, "whatsapp", 200)
        val seenWa = story(3, "whatsapp", 400, viewed = true)
        val seenTg = story(4, "telegram", 350, viewed = true)
        val seenWa2 = story(5, "whatsapp", 100, viewed = true)
        val slack = status(6, "slack", 450)
        val gina = OnlineContact(7, "Gina", networks = listOf("messenger"))
        val seenAndOnline = OnlineContact(3, "P3", networks = listOf("whatsapp"))
        val nearby = NearbyEndpoint("localsend", "wifi", "device", "Laptop")
        val tiles = stripTiles(emptyList(), listOf(seenWa, newIg, seenTg, slack, newWa, seenWa2), emptyList(),
            listOf(gina, seenAndOnline), listOf(nearby))
        assertEquals(listOf<StripTile>(
            StripTile.Nearby(nearby), StripTile.Online(gina), StripTile.Online(seenAndOnline),
            StripTile.Story(newIg), StripTile.Story(newWa), StripTile.Status(slack),
            StripTile.Story(seenTg), StripTile.Story(seenWa2),
        ), tiles)
    }

    @Test
    fun aPinnedPersonStaysInTheirPinWhetherTheirStoryIsNewOrViewed() {
        val pins = listOf(Thread("person:1", kind = "person", personId = 1), Thread("person:2", kind = "person", personId = 2))
        val pinnedNew = story(1, "whatsapp", 500)
        val pinnedViewed = story(2, "instagram", 400, viewed = true)
        val other = story(3, "telegram", 300, viewed = true)
        val nearby = NearbyEndpoint("localsend", "wifi", "device", "Laptop")
        val tiles = stripTiles(pins, listOf(pinnedViewed, pinnedNew, other), emptyList(), emptyList(), listOf(nearby))
        assertEquals(listOf<StripTile>(StripTile.Nearby(nearby), StripTile.Story(other)), tiles)
        assertEquals(listOf("person:1", "person:2", nearby.key, "story:3"),
            pinStripPositions(pins.map { it.id }, emptyList(), tiles.map { it.key }).keys.toList())
    }

    @Test
    fun hidingAndReorderingShortcutsKeepsTheFirstEnabledExactContact() {
        val nearby = NearbyEndpoint("bitchat", "mesh", "peer", "Alice", personId = 4)
        val sameName = nearby.copy(id = "other-peer", personId = 5)
        val location = OnlineContact(4, "Alice", nearbyOnly = true, locationOnly = true)
        val alice = story(4, "whatsapp", 20)
        val bob = story(6, "telegram", 10)
        val activity = SteamPlayingContact(8, "Cara", "", "Fixture Game")
        val input = PinPreferences(categories = listOf(PinShortcutCategory.Stories, PinShortcutCategory.Nearby,
            PinShortcutCategory.Online, PinShortcutCategory.Activity), hiddenCategories = setOf(PinShortcutCategory.Activity))
        val reordered = stripTiles(emptyList(), listOf(alice, bob), listOf(activity), listOf(location), listOf(nearby, sameName), input)
        assertEquals(listOf(StripTile.Story(alice), StripTile.Story(bob), StripTile.Nearby(sameName)), reordered)
        assertEquals(listOf(alice, bob), storyViewOrder(reordered))
        val hidden = input.copy(hiddenCategories = setOf(PinShortcutCategory.Stories, PinShortcutCategory.Nearby, PinShortcutCategory.Activity))
        assertEquals(listOf(StripTile.Online(location)),
            stripTiles(emptyList(), listOf(alice, bob), listOf(activity), listOf(location), listOf(nearby, sameName), hidden))
        val pin = Thread("person:4", kind = "person", personId = 4)
        assertEquals(emptyList(), stripTiles(listOf(pin), listOf(alice), listOf(activity), listOf(location), listOf(nearby), hidden))
    }

    @Test
    fun aMergedGroupPinUsesItsSavedGroupIdToSuppressTheStoryShortcut() {
        val latest = Thread("conv:8", kind = "group", groupId = 8, conversationId = 9)
        val group = story(1, "whatsapp", 20).copy(groupId = 8)
        val person = story(1, "whatsapp", 20)
        assertEquals(listOf(StripTile.Story(person)),
            stripTiles(listOf(latest), listOf(group, person), emptyList(), emptyList(), emptyList()))
    }

}
