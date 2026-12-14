package io.most.shared

import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.launch
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.encodeToJsonElement
import kotlinx.serialization.json.put
import kotlin.test.Test
import kotlin.test.assertEquals

@OptIn(ExperimentalCoroutinesApi::class)
class MuxAICalendarWriteHostTest {
    @Test
    fun internalHostDispatchObtainsPermissionAndAcknowledgesExactWrite() = runTest {
        val core = CalendarWriteCore()
        val original = CalendarHook.write
        val originalPermission = CalendarHook.requestWrite
        val writes = mutableListOf<CalendarDraft>()
        var permissions = 0
        try {
            CalendarHook.write = { writes += it; CalendarSaveResult("9") }
            CalendarHook.requestWrite = { permissions++; it(true) }
            backgroundScope.launch { Api(core).serveMuxAICalendarWrites() }
            runCurrent()
            val request = McpCalendarWrite("op", expiresAt = nowMillis() + 10_000, calendarId = "7",
                accountName = "alice@example.com", accountType = "com.google", title = "Planning",
                start = 1_000, end = 2_000, zone = "UTC")
            core.deliver("mcp.calendar.write", request)
            runCurrent()
            assertEquals(emptyList(), writes)
            assertEquals(emptyList(), core.replies)
            core.deliver("muxai.calendar.write", request)
            runCurrent()
            val written = writes.single()
            assertEquals("7", written.calendarId)
            assertEquals("alice@example.com", written.accountName)
            assertEquals("com.google", written.accountType)
            assertEquals("Planning", written.title)
            assertEquals(1, permissions)
            val reply = core.replies.single()
            assertEquals(JsonPrimitive("op"), reply["operation_id"])
            assertEquals(JsonPrimitive(true), reply["ok"])
            assertEquals(JsonPrimitive("9"), reply["event_id"])
        } finally {
            CalendarHook.write = original
            CalendarHook.requestWrite = originalPermission
        }
    }

    @Test
    fun deniedPermissionAndUnconfirmedProviderWritesHaveDifferentReceipts() = runTest {
        val core = CalendarWriteCore()
        val api = Api(core)
        val original = CalendarHook.write
        val originalPermission = CalendarHook.requestWrite
        var writes = 0
        try {
            CalendarHook.write = { writes++; throw CalendarWriteProblem("unconfirmed", outcomeUnknown = true) }
            val request = McpCalendarWrite("op", expiresAt = nowMillis() + 10_000)
            CalendarHook.requestWrite = { it(false) }
            api.mcpPerformCalendarWrite(request, askForPermission = true)
            assertEquals(0, writes)
            assertEquals(JsonPrimitive("permission_denied"), core.replies.single()["error"])
            CalendarHook.requestWrite = { it(true) }
            core.pending = false
            api.mcpPerformCalendarWrite(request, askForPermission = true)
            assertEquals(0, writes)
            assertEquals(JsonPrimitive("cancelled"), core.replies.last()["error"])
            core.pending = true
            api.mcpPerformCalendarWrite(request, askForPermission = true)
            assertEquals(1, writes)
            assertEquals(JsonPrimitive("unknown"), core.replies.last()["error"])
            api.mcpPerformCalendarWrite(request.copy(expiresAt = nowMillis() - 1), askForPermission = true)
            assertEquals(1, writes)
            assertEquals(JsonPrimitive("expired"), core.replies.last()["error"])
        } finally {
            CalendarHook.write = original
            CalendarHook.requestWrite = originalPermission
        }
    }

    private class CalendarWriteCore : CoreClient {
        override val events = MutableSharedFlow<JsonObject>()
        val replies = mutableListOf<JsonObject>()
        var activeProfile = GlobalProfileId
        var pending = true
        var claims = 0
        var accessChecks = 0

        override suspend fun call(method: String, params: JsonObject): JsonElement {
            if (method == "prefs.get") return buildJsonObject { put(ActiveProfilePref, activeProfile) }
            if (method == "mcp.calendar.check_local_access") {
                assertEquals(JsonPrimitive("op"), params["operation_id"])
                assertEquals(JsonPrimitive(activeProfile), params["profile_id"])
                accessChecks++
                return buildJsonObject { put("pending", pending) }
            }
            if (method == "mcp.calendar.claim_write") {
                assertEquals(JsonPrimitive("op"), params["operation_id"])
                claims++
                return buildJsonObject { put("claimed", pending) }
            }
            assertEquals("mcp.calendar.write_done", method)
            replies += params
            return JsonNull
        }

        suspend fun deliver(type: String, request: McpCalendarWrite) {
            events.emit(buildJsonObject {
                put("type", type)
                put("data", MostJson.encodeToJsonElement(request))
            })
        }
    }

    @Test
    fun localCalendarChecksTheExactLiveRequestBeforePromptingForAccess() = runTest {
        val core = CalendarWriteCore()
        val original = CalendarHook.createLocalCalendar
        val originalPermission = CalendarHook.requestCollectionAccess
        val creates = mutableListOf<CalendarCollectionDraft>()
        var permissions = 0
        var answer = CalendarCollectionAccess.ReadDenied
        try {
            CalendarHook.createLocalCalendar = { creates += it; CalendarCollectionSaveResult("43", "local") }
            CalendarHook.requestCollectionAccess = { permissions++; it(answer) }
            backgroundScope.launch { Api(core).serveMuxAICalendarWrites() }
            runCurrent()
            val request = McpCalendarWrite("op", expiresAt = nowMillis() + 10_000, action = "create_local_calendar",
                profileId = "work", title = "Projects")
            suspend fun deliver(write: McpCalendarWrite = request) {
                core.deliver("muxai.calendar.write", write)
                runCurrent()
            }

            deliver()
            assertEquals(JsonPrimitive("profile_changed"), core.replies.last()["error"])
            core.activeProfile = "work"
            deliver(request.copy(expiresAt = nowMillis() - 1))
            assertEquals(JsonPrimitive("expired"), core.replies.last()["error"])
            assertEquals(0, core.accessChecks)

            core.pending = false
            deliver()
            assertEquals(JsonPrimitive("cancelled"), core.replies.last()["error"])
            assertEquals(0, permissions)

            core.pending = true
            deliver()
            assertEquals(JsonPrimitive("read_required"), core.replies.last()["error"])
            answer = CalendarCollectionAccess.WriteDenied
            deliver()
            assertEquals(JsonPrimitive("permission_denied"), core.replies.last()["error"])
            assertEquals(emptyList(), creates)
            assertEquals(0, core.claims)

            answer = CalendarCollectionAccess.Granted
            deliver()
            assertEquals(3, permissions)
            assertEquals(1, core.claims)
            assertEquals(listOf(CalendarCollectionDraft("op", "Projects", "work")), creates)
            assertEquals(JsonPrimitive("43"), core.replies.last()["calendar_id"])
            assertEquals(JsonPrimitive("local"), core.replies.last()["account_id"])
        } finally {
            CalendarHook.createLocalCalendar = original
            CalendarHook.requestCollectionAccess = originalPermission
        }
    }

    @Test
    fun changingProfileOrCancellingDuringThePermissionsDialogDoesNotWrite() = runTest {
        val core = CalendarWriteCore()
        val original = CalendarHook.createLocalCalendar
        val originalPermission = CalendarHook.requestCollectionAccess
        var writes = 0
        var answer: ((CalendarCollectionAccess) -> Unit)? = null
        try {
            CalendarHook.createLocalCalendar = { writes++; CalendarCollectionSaveResult("43", "local") }
            CalendarHook.requestCollectionAccess = { answer = it }
            core.activeProfile = "work"
            backgroundScope.launch { Api(core).serveMuxAICalendarWrites() }
            runCurrent()
            val request = McpCalendarWrite("op", expiresAt = nowMillis() + 10_000, action = "create_local_calendar",
                profileId = "work", title = "Projects")

            core.deliver("muxai.calendar.write", request)
            runCurrent()
            core.activeProfile = GlobalProfileId
            checkNotNull(answer)(CalendarCollectionAccess.Granted)
            runCurrent()
            assertEquals(JsonPrimitive("profile_changed"), core.replies.last()["error"])
            assertEquals(0, core.claims)

            core.activeProfile = "work"
            core.deliver("muxai.calendar.write", request)
            runCurrent()
            core.pending = false
            checkNotNull(answer)(CalendarCollectionAccess.Granted)
            runCurrent()
            assertEquals(JsonPrimitive("cancelled"), core.replies.last()["error"])
            assertEquals(1, core.claims)
            assertEquals(0, writes)
        } finally {
            CalendarHook.createLocalCalendar = original
            CalendarHook.requestCollectionAccess = originalPermission
        }
    }
}
