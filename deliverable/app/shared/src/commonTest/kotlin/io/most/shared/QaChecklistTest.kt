package io.most.shared

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertTrue

class QaChecklistTest {
    @Test
    fun pendingAndDismissedItemsSurviveRestartUpgradeAndRollback() {
        var saved: String? = null
        fun open(build: String, items: String) =
            QaChecklist("""{"buildId":"$build","items":[$items]}""", "local", "0.1", saved) { saved = it }

        val map = item("map-change", "map")
        val calendar = item("calendar-change", "calendar")
        val initial = open("first", "$map,$map,$calendar")
        assertEquals(listOf("map-change", "calendar-change", "build:release:first"), initial.pending.map { it.id })
        initial.dismiss("map-change")
        assertEquals(initial.pending, open("first", "$map,$calendar").pending)

        val upgraded = open("second", "$map,${item("picker-change", "new-conversation")}")
        assertEquals(
            listOf("picker-change", "build:release:second", "calendar-change", "build:release:first"),
            upgraded.pending.map { it.id },
        )
        upgraded.dismiss("build:release:first")
        assertFalse(open("first", "$map,$calendar").pending.any { it.id == "build:release:first" || it.id == "map-change" })
    }

    @Test
    fun buildCheckHasIndependentIdentityWithNoEntries() {
        fun generic(manifest: String?, fallback: String) = qaBuildItems(manifest, fallback, "0.1").single()

        val first = generic("""{"buildId":"one","items":[]}""", "first")
        val second = generic("""{"buildId":"two","items":[]}""", "first")
        assertEquals("build:release:one", first.id)
        assertEquals("build:release:two", second.id)
        assertTrue(first.description.contains("one"))
        assertEquals(first, generic("""{"buildId":"one","items":[]}""", "other"))
        val fallback = generic(null, "local-revision")
        assertEquals(QaDestination.Inbox, fallback.destination)
        assertEquals("build:local:local-revision", fallback.id)
        assertEquals(fallback, generic("invalid JSON", "local-revision"))
        assertEquals(fallback, generic("""{"schemaVersion":2,"buildId":"one"}""", "local-revision"))
    }

    @Test
    fun onlyAllowlistedDestinationsAndNonReservedIdsAreAccepted() {
        val manifest = """
            {"buildId":"one","items":[
                ${item("valid", "accounts")},
                ${item("url", "https://example.com")},
                ${item("send", "send")},
                ${item("archive", "archive")},
                ${item("rsvp", "rsvp")},
                ${item("authorize", "authorize")},
                ${item("build:release:one", "inbox")}
            ]}
        """.trimIndent()
        assertEquals(listOf("valid", "build:release:one"), qaBuildItems(manifest, "local", "0.1").map { it.id })
    }

    @Test
    fun eachAllowedDestinationResolvesToItsSafeEntryPoint() {
        assertEquals(
            listOf(Screen.Hub, Screen.GraphMap(), Screen.Hub, Screen.GraphNetwork(), Screen.Accounts,
                Screen.Settings, Screen.NewConversation, Screen.Qa),
            QaDestination.entries.map { it.screen() },
        )
    }

    private fun item(id: String, target: String) =
        """{"id":"$id","description":"Check a change.","destination":"$target"}"""
}
