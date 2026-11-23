package io.most.shared

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNull

class AppNavigationTest {
    @Test
    fun notificationExtrasBecomeRequests() {
        assertEquals(NavRequest.Conversation(42, "Nadja"), notificationRequest(42, "Nadja", null))
        assertEquals(NavRequest.Conversation(42, ""), notificationRequest(42, null, "work"))
        assertEquals(NavRequest.Hub("work"), notificationRequest(0, null, "work"))
        assertNull(notificationRequest(0, null, null))
    }

    @Test
    fun aConversationOpensOnTopOfWhateverIsShown() {
        val stack = mutableListOf<Screen>(Screen.Hub, Screen.Person(7))
        applyNavRequest(stack, NavRequest.Conversation(42, "Nadja"))
        assertEquals(listOf(Screen.Hub, Screen.Person(7), Screen.Channel(42, "Nadja")), stack)
        // The same conversation again (a second tap) does not stack a copy.
        applyNavRequest(stack, NavRequest.Conversation(42, "Nadja"))
        assertEquals(3, stack.size)
        // Another conversation opens on top.
        applyNavRequest(stack, NavRequest.Conversation(43, "Eve"))
        assertEquals(Screen.Channel(43, "Eve"), stack.last())
    }

    @Test
    fun theHubRequestReturnsToTheHub() {
        val stack = mutableListOf<Screen>(Screen.Hub, Screen.Accounts, Screen.Channel(1, ""))
        applyNavRequest(stack, NavRequest.Hub("work"))
        assertEquals(listOf<Screen>(Screen.Hub), stack)
    }

    @Test
    fun aNewerRequestIsNotClearedByAnOlderOne() {
        val first = NavRequest.Conversation(1, "")
        val second = NavRequest.Conversation(2, "")
        AppNavigation.request(first)
        AppNavigation.request(second)
        AppNavigation.consumed(first)
        assertEquals(second, AppNavigation.requests.value)
        AppNavigation.consumed(second)
        assertNull(AppNavigation.requests.value)
    }
}
