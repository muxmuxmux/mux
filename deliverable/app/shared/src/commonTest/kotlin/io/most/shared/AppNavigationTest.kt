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
        val stack = BackStack(Screen.Hub, Screen.Person(7))
        applyNavRequest(stack, NavRequest.Conversation(42, "Nadja"))
        assertEquals(listOf(Screen.Hub, Screen.Person(7), Screen.Channel(42, "Nadja")), stack.screens)
        // The same conversation again (a second tap) does not stack a copy.
        applyNavRequest(stack, NavRequest.Conversation(42, "Nadja"))
        assertEquals(3, stack.size)
        // Another conversation opens on top.
        applyNavRequest(stack, NavRequest.Conversation(43, "Eve"))
        assertEquals(Screen.Channel(43, "Eve"), stack.top.screen)
    }

    @Test
    fun muxImportAndExportRemainDistinctSavedRoutes() {
        val legacy = """{"type":"io.most.shared.Screen.MuxAccount"}"""
        assertEquals(Screen.MuxAccount, MostJson.decodeFromString<Screen>(legacy))
        val routes = listOf<Screen>(Screen.MuxAccount, Screen.MuxImport)
        assertEquals(routes, MostJson.decodeFromString<List<Screen>>(MostJson.encodeToString(routes)))
    }

    @Test
    fun theExportShortcutKeepsItsSourceEmailOnTheBackStack() {
        val email = Screen.Channel(42, "Export archive")
        val stack = BackStack(Screen.Hub, email)
        val route: Screen = Screen.EmailExportImport(84)
        val request = NavRequest.EmailExportImport(84)
        applyNavRequest(stack, request)
        applyNavRequest(stack, request)
        assertEquals(listOf(Screen.Hub, email, route), stack.screens)
        assertEquals(route, MostJson.decodeFromString<Screen>(MostJson.encodeToString(route)))
        stack.pop()
        assertEquals(email, stack.top.screen)
    }

    @Test
    fun theHubRequestReturnsToTheHub() {
        val stack = BackStack(Screen.Hub, Screen.Accounts, Screen.Channel(1, ""))
        applyNavRequest(stack, NavRequest.Hub("work"))
        assertEquals(listOf<Screen>(Screen.Hub), stack.screens)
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
