package io.most.shared

import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.awaitCancellation
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.test.StandardTestDispatcher
import kotlinx.coroutines.test.TestScope
import kotlinx.coroutines.test.advanceTimeBy
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.jsonArray
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.put
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNull
import kotlin.test.assertTrue

private class FakeCore : CoreClient {
    val calls = mutableListOf<Pair<String, JsonObject>>()
    override val events = MutableSharedFlow<JsonObject>(extraBufferCapacity = 64)
    override suspend fun call(method: String, params: JsonObject): JsonElement {
        calls += method to params
        return JsonNull
    }

    fun last(method: String) = calls.last { it.first == method }.second
    fun count(method: String) = calls.count { it.first == method }
}

private class FakePlatform : PhonePlatform {
    override val tools = setOf("phone.battery.get", "phone.photo.pick", "phone.clipboard.paste_text", "phone.flashlight.set")
    var released = 0
    var cancelledRuns = 0
    val gate = CompletableDeferred<Unit>()
    override fun handsOff(tool: String) = tool == "phone.photo.pick"
    override fun releaseAll() { released++ }
    override suspend fun run(request: PhoneToolRequest, ui: PhoneUi): PhoneCompletion = when (request.tool) {
        "phone.battery.get" -> PhoneCompletion.ok(buildJsonObject { put("percent", 42) })
        "phone.photo.pick" -> try {
            gate.await()
            PhoneCompletion.ok(buildJsonObject { put("count", 1) })
        } finally {
            if (!gate.isCompleted) cancelledRuns++
        }
        "phone.clipboard.paste_text" -> {
            val text = ui.paste(5)
            if (text == null) PhoneCompletion.of(PhoneOutcome.DENIED)
            else PhoneCompletion.ok(buildJsonObject { put("chars", text.length) })
        }
        "phone.flashlight.set" -> awaitCancellation()
        else -> error("unexpected")
    }
}

private fun request(id: String, tool: String, deadline: Long = 10_000) = buildJsonObject {
    put("type", "phone.request"); put("request_id", id); put("tool", tool)
    put("args", JsonObject(emptyMap())); put("deadline_ms", deadline)
}

class PhoneToolsHostTest {
    private fun TestScope.host(): Triple<PhoneToolsHost, FakeCore, FakePlatform> {
        val core = FakeCore()
        val platform = FakePlatform()
        val scope = kotlinx.coroutines.CoroutineScope(StandardTestDispatcher(testScheduler))
        val host = PhoneToolsHost(core, platform, scope)
        host.start()
        runCurrent()
        return Triple(host, core, platform)
    }

    @Test
    fun reportsCapabilitiesAndState() = runTest {
        val (host, core, platform) = host()
        val tools = core.last("phonetools.host.capabilities")["tools"]!!.jsonArray.map { it.jsonPrimitive.content }
        assertEquals(platform.tools.sorted(), tools)
        host.setResumed(true); host.setUnlocked(true); runCurrent()
        assertEquals(JsonPrimitive(true), core.last("phonetools.host.state")["visible"])
        host.setUnlocked(false); runCurrent()
        assertEquals(JsonPrimitive(false), core.last("phonetools.host.state")["unlocked"])
        assertTrue(platform.released > 0)
    }

    @Test
    fun runsRequestAndCompletes() = runTest {
        val (host, core, _) = host()
        host.handle(request("r1", "phone.battery.get")); runCurrent()
        val done = core.last("phonetools.host.complete")
        assertEquals("r1", done["request_id"]!!.jsonPrimitive.content)
        assertEquals("ok", done["outcome"]!!.jsonPrimitive.content)
        assertEquals(42, done["result"]!!.jsonObject["percent"]!!.jsonPrimitive.content.toInt())
    }

    @Test
    fun unsupportedToolIsUnavailable() = runTest {
        val (host, core, _) = host()
        host.handle(request("r1", "phone.tts.speak")); runCurrent()
        assertEquals("unavailable", core.last("phonetools.host.complete")["outcome"]!!.jsonPrimitive.content)
    }

    @Test
    fun cancelStopsWithoutCompleting() = runTest {
        val (host, core, platform) = host()
        host.handle(request("r1", "phone.photo.pick")); runCurrent()
        host.handle(buildJsonObject { put("type", "phone.cancel"); put("request_id", "r1"); put("reason", "background") })
        runCurrent()
        assertEquals(1, platform.cancelledRuns)
        assertEquals(0, core.count("phonetools.host.complete"))
    }

    @Test
    fun deadlineGivesTimeout() = runTest {
        val (host, core, _) = host()
        host.handle(request("r1", "phone.flashlight.set", deadline = 1_000)); runCurrent()
        advanceTimeBy(1_001); runCurrent()
        assertEquals("timeout", core.last("phonetools.host.complete")["outcome"]!!.jsonPrimitive.content)
    }

    @Test
    fun handoffKeepsMuxVisible() = runTest {
        val (host, core, platform) = host()
        host.setResumed(true); host.setUnlocked(true); runCurrent()
        host.handle(request("r1", "phone.photo.pick")); runCurrent()
        host.setResumed(false); runCurrent() // the system picker covers mux
        assertEquals(JsonPrimitive(true), core.last("phonetools.host.state")["visible"])
        platform.gate.complete(Unit); runCurrent()
        assertEquals("ok", core.last("phonetools.host.complete")["outcome"]!!.jsonPrimitive.content)
        assertEquals(JsonPrimitive(false), core.last("phonetools.host.state")["visible"])
    }

    @Test
    fun pastePromptAnswersAndDeclines() = runTest {
        val (host, core, _) = host()
        host.handle(request("r1", "phone.clipboard.paste_text")); runCurrent()
        assertTrue(host.prompt.value is PhonePrompt.Paste)
        host.answerPaste("hello world"); runCurrent()
        assertNull(host.prompt.value)
        val done = core.last("phonetools.host.complete")
        assertEquals(5, done["result"]!!.jsonObject["chars"]!!.jsonPrimitive.content.toInt())
        host.handle(request("r2", "phone.clipboard.paste_text")); runCurrent()
        host.answerPaste(null); runCurrent()
        assertEquals("denied", core.last("phonetools.host.complete")["outcome"]!!.jsonPrimitive.content)
    }

    @Test
    fun approvalCardOpensClosesAndDecides() = runTest {
        val (host, core, _) = host()
        host.handle(buildJsonObject {
            put("type", "phone.approval"); put("proposal_id", "p1"); put("tool", "phone.tts.speak")
            put("args", buildJsonObject { put("text", "Hello Alice") }); put("expires_at", 1L)
        })
        assertEquals("p1", host.approval.value?.proposalId)
        assertEquals(listOf("Text to speak:", "Hello Alice"), phoneApprovalDetails("phone.tts.speak", host.approval.value!!.args))
        host.handle(buildJsonObject { put("type", "phone.approval.closed"); put("proposal_id", "other") })
        assertEquals("p1", host.approval.value?.proposalId)
        host.decide(true); runCurrent()
        assertNull(host.approval.value)
        val d = core.last("phonetools.approval.decide")
        assertEquals("p1", d["proposal_id"]!!.jsonPrimitive.content)
        assertEquals(JsonPrimitive(true), d["approve"])
        host.handle(buildJsonObject {
            put("type", "phone.approval"); put("proposal_id", "p2"); put("tool", "phone.alarm.open_clock")
        })
        host.handle(buildJsonObject { put("type", "phone.approval.closed"); put("proposal_id", "p2") })
        assertNull(host.approval.value)
    }

    @Test
    fun duplicateRequestRunsOnce() = runTest {
        val (host, core, _) = host()
        host.handle(request("r1", "phone.photo.pick"))
        host.handle(request("r1", "phone.photo.pick")); runCurrent()
        host.handle(buildJsonObject { put("type", "phone.cancel"); put("request_id", "r1") }); runCurrent()
        assertEquals(0, core.count("phonetools.host.complete"))
    }
}
