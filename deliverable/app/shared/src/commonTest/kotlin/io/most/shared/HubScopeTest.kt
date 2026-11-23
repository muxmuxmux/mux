package io.most.shared

import kotlin.test.Test
import kotlin.test.assertEquals

/** A filtered hub opens a person or merged group filtered the same way (views.md "Network filter and search"). */
class HubScopeTest {
    private val nadja = Thread(id = "p:42", kind = "person", personId = 42, networks = listOf("gmail"))
    private val group = Thread(id = "c:7", kind = "group", groupId = 7, networks = listOf("whatsapp"))

    @Test
    fun unfilteredHubOpensEverything() {
        assertEquals(emptyList(), hubScope(HubFilter(), nadja))
        assertEquals(Screen.Person(42), threadScreen(nadja, hubScope(HubFilter(), nadja)))
    }

    @Test
    fun networkChipAccountRailAndLabelAllCarryThrough() {
        val rail = RailChannel("acct:gmail:me", "Gmail", "gmail", accountId = "gmail:me")
        for (f in listOf(HubFilter(networks = listOf("gmail")), rail.apply(HubFilter()), HubFilter(labelIds = listOf(3L)))) {
            assertEquals(Screen.Person(42, listOf("gmail")), threadScreen(nadja, hubScope(f, nadja)), "filter $f")
        }
        assertEquals(Screen.Group(7, listOf("whatsapp")), threadScreen(group, hubScope(HubFilter(networks = listOf("whatsapp")), group)))
    }

    @Test
    fun kindAndUnreadFiltersDoNotNarrowTheNetworks() {
        assertEquals(emptyList(), hubScope(HubFilter(kinds = listOf("person"), unreadOnly = true), nadja))
    }
}
