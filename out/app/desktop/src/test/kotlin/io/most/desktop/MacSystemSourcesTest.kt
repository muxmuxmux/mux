package io.most.desktop

import io.most.shared.CoreClient
import io.most.shared.SystemSourcesHook
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.runBlocking
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.jsonPrimitive
import java.util.prefs.AbstractPreferences
import java.util.prefs.Preferences
import kotlin.test.AfterTest
import kotlin.test.BeforeTest
import kotlin.test.Test
import kotlin.test.assertEquals

class MacSystemSourcesTest {
    /** Preferences kept in memory, so the test never touches the user's own. */
    private class MemoryPreferences : AbstractPreferences(null, "") {
        private val values = HashMap<String, String>()
        override fun putSpi(key: String, value: String) { values[key] = value }
        override fun getSpi(key: String): String? = values[key]
        override fun removeSpi(key: String) { values.remove(key) }
        override fun keysSpi(): Array<String> = values.keys.toTypedArray()
        override fun childrenNamesSpi(): Array<String> = emptyArray()
        override fun childSpi(name: String): AbstractPreferences = throw UnsupportedOperationException()
        override fun removeNodeSpi() = Unit
        override fun syncSpi() = Unit
        override fun flushSpi() = Unit
    }

    /** Answers each source read with its scripted state and records the order of reads. */
    private class FakeCore(val states: MutableMap<String, String>) : CoreClient {
        val reads = mutableListOf<String>()
        override val events = MutableSharedFlow<JsonObject>()
        override suspend fun call(method: String, params: JsonObject): JsonElement {
            if (method != "desktop.sources.run") return JsonNull
            val source = params.getValue("source").jsonPrimitive.content
            reads += source
            return JsonPrimitive(states.getValue(source))
        }
    }

    @BeforeTest
    @AfterTest
    fun reset() { SystemSourcesHook.states.value = emptyMap() }

    private fun sources(core: CoreClient, scope: CoroutineScope, vararg enabled: String): MacSystemSources {
        val preferences: Preferences = MemoryPreferences()
        for (source in enabled) preferences.putBoolean("system-source-$source", true)
        return MacSystemSources(core, preferences, scope)
    }

    @Test
    fun catchingUpReadsOnlyTheSourceThatIsBehind(): Unit = runBlocking {
        val core = FakeCore(mutableMapOf("maccontacts" to "ready", "maccalendar" to "ready", "imessage" to "catching_up"))
        val sources = sources(core, this, "maccontacts", "maccalendar", "imessage")
        sources.refresh()
        assertEquals(setOf("maccontacts", "maccalendar", "imessage"), core.reads.toSet())

        // Contacts and Calendar are complete, so their full contents are not read again.
        core.reads.clear()
        sources.refresh(catchingUpOnly = true)
        assertEquals(listOf("imessage"), core.reads)

        core.states["imessage"] = "ready"
        sources.refresh(catchingUpOnly = true)
        core.reads.clear()
        sources.refresh(catchingUpOnly = true)
        assertEquals(emptyList<String>(), core.reads)

        // The next full round reads everything again.
        sources.refresh()
        assertEquals(3, core.reads.size)
    }

    @Test
    fun aSourceWaitingForAccessIsCheckedAgain(): Unit = runBlocking {
        val core = FakeCore(mutableMapOf("maccontacts" to "waiting", "imessage" to "ready"))
        val sources = sources(core, this, "maccontacts", "imessage")
        sources.refresh()
        core.reads.clear()
        sources.refresh(catchingUpOnly = true)
        assertEquals(listOf("maccontacts"), core.reads)
    }
}
