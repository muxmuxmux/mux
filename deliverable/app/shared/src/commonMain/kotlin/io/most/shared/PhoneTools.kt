package io.most.shared

import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Job
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import kotlinx.coroutines.withTimeoutOrNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.contentOrNull
import kotlinx.serialization.json.longOrNull
import kotlinx.serialization.json.put
import kotlinx.serialization.json.putJsonArray

/** Wire outcomes a host may report for a phone tool request (phone-tools.md "Outcomes"). */
object PhoneOutcome {
    const val OK = "ok"
    const val UNAVAILABLE = "unavailable"
    const val PERMISSION_MISSING = "permission_missing"
    const val FOREGROUND_REQUIRED = "foreground_required"
    const val DENIED = "denied"
    const val CANCELLED = "cancelled"
    const val BUSY = "busy"
    const val TIMEOUT = "timeout"
}

/** One `phone.request` the Core asks this host to run. */
data class PhoneToolRequest(val id: String, val tool: String, val args: JsonObject, val deadlineMs: Long)

/** One `phone.approval` card. */
data class PhoneToolApproval(
    val proposalId: String,
    val tool: String,
    val description: String,
    val args: JsonObject,
    val expiresAt: Long,
)

/** How a platform adapter ends a request. Receipt tools put only receipt fields in [result]. */
data class PhoneCompletion(val outcome: String, val result: JsonObject? = null) {
    companion object {
        fun ok(result: JsonObject = JsonObject(emptyMap())) = PhoneCompletion(PhoneOutcome.OK, result)
        fun of(outcome: String) = PhoneCompletion(outcome)
    }
}

/** What mux's own UI shows during a request. */
sealed interface PhonePrompt {
    val requestId: String

    /** The user pastes text, sees it and confirms; null declines. */
    data class Paste(override val requestId: String, val maxChars: Int, val answer: CompletableDeferred<String?>) : PhonePrompt

    /** A sensitive value shown only to the user, such as a location or a contact field. */
    data class Show(override val requestId: String, val title: String, val value: String, val answer: CompletableDeferred<Unit>) : PhonePrompt
}

/** An effect that outlives its request, with an immediate Stop (the torch, speech). */
data class PhoneEffect(val id: String, val title: String, val stop: () -> Unit)

/** The parts of a request that need mux's own UI. */
interface PhoneUi {
    suspend fun paste(maxChars: Int): String?
    suspend fun show(title: String, value: String)
    fun effectStarted(effect: PhoneEffect)
    fun effectEnded(id: String)
}

/** A platform's device adapters. Tests use a fake. */
interface PhonePlatform {
    /** The tools this host supports right now. */
    val tools: Set<String>

    /**
     * Runs one request and returns its typed outcome. Cancellation (a `phone.cancel`, background,
     * lock or deadline) must release every listener, file, handle and effect it holds.
     */
    suspend fun run(request: PhoneToolRequest, ui: PhoneUi): PhoneCompletion

    /** Whether running [tool] opens a system activity in front of mux (picker, camera, Clock). */
    fun handsOff(tool: String): Boolean = false

    /** Stops every running effect; called when mux leaves the foreground. */
    fun releaseAll() {}
}

/**
 * The native side of the phone tool bridge (core-api.md "Phone tool bridge"): reports capabilities
 * and visibility, shows approval cards and runs requests through [platform]. It only calls the
 * host-only `phonetools.*` methods.
 */
class PhoneToolsHost(
    private val core: CoreClient,
    private val platform: PhonePlatform,
    private val scope: CoroutineScope,
) {
    private val _approval = MutableStateFlow<PhoneToolApproval?>(null)
    val approval: StateFlow<PhoneToolApproval?> = _approval.asStateFlow()

    private val _prompt = MutableStateFlow<PhonePrompt?>(null)
    val prompt: StateFlow<PhonePrompt?> = _prompt.asStateFlow()

    private val _effects = MutableStateFlow<List<PhoneEffect>>(emptyList())
    val effects: StateFlow<List<PhoneEffect>> = _effects.asStateFlow()

    private val jobs = MutableStateFlow<Map<String, Job>>(emptyMap())

    private data class HostState(val resumed: Boolean = false, val unlocked: Boolean = false, val handoffs: Int = 0) {
        val visible get() = resumed || handoffs > 0
    }

    private val state = MutableStateFlow(HostState())

    /** Reports capabilities, then follows Core events and host state until [scope] ends. */
    fun start() {
        scope.launch {
            runCatching {
                core.call("phonetools.host.capabilities", buildJsonObject {
                    putJsonArray("tools") { platform.tools.sorted().forEach { add(JsonPrimitive(it)) } }
                })
            }
        }
        scope.launch {
            var sent: Pair<Boolean, Boolean>? = null
            state.collect { s ->
                val now = s.visible to s.unlocked
                if (now == sent) return@collect
                sent = now
                if (!(s.visible && s.unlocked)) platform.releaseAll()
                runCatching {
                    core.call("phonetools.host.state", buildJsonObject {
                        put("visible", now.first)
                        put("unlocked", now.second)
                    })
                }
            }
        }
        scope.launch { core.events.collect { handle(it) } }
    }

    /** The app's main screen is resumed (true) or paused (false). */
    fun setResumed(resumed: Boolean) = state.update { it.copy(resumed = resumed) }

    /** The device is unlocked with the screen on (true), or locked or off (false). */
    fun setUnlocked(unlocked: Boolean) = state.update { it.copy(unlocked = unlocked) }

    /** The user's tap on the approval card. */
    fun decide(approve: Boolean) {
        val card = _approval.value ?: return
        _approval.value = null
        scope.launch {
            runCatching {
                core.call("phonetools.approval.decide", buildJsonObject {
                    put("proposal_id", card.proposalId)
                    put("approve", approve)
                })
            }
        }
    }

    internal fun handle(evt: JsonObject) {
        when (evt.type()) {
            "phone.approval" -> {
                val id = evt.str("proposal_id") ?: return
                val tool = evt.str("tool") ?: return
                _approval.value = PhoneToolApproval(id, tool, evt.str("description").orEmpty(),
                    evt["args"] as? JsonObject ?: JsonObject(emptyMap()),
                    (evt["expires_at"] as? JsonPrimitive)?.longOrNull ?: 0L)
            }
            "phone.approval.closed" -> {
                val id = evt.str("proposal_id")
                _approval.update { if (it?.proposalId == id) null else it }
            }
            "phone.request" -> {
                val id = evt.str("request_id") ?: return
                val tool = evt.str("tool") ?: return
                val deadline = (evt["deadline_ms"] as? JsonPrimitive)?.longOrNull ?: return
                run(PhoneToolRequest(id, tool, evt["args"] as? JsonObject ?: JsonObject(emptyMap()), deadline))
            }
            "phone.cancel" -> evt.str("request_id")?.let { id -> jobs.value[id]?.cancel() }
        }
    }

    private fun run(request: PhoneToolRequest) {
        if (jobs.value.containsKey(request.id)) return
        val job = scope.launch(start = kotlinx.coroutines.CoroutineStart.LAZY) {
            val handoff = platform.handsOff(request.tool) && request.tool in platform.tools
            if (handoff) state.update { it.copy(handoffs = it.handoffs + 1) }
            try {
                val completion = try {
                    if (request.tool !in platform.tools) PhoneCompletion.of(PhoneOutcome.UNAVAILABLE)
                    else withTimeoutOrNull(request.deadlineMs) { platform.run(request, uiFor(request.id)) }
                        ?: PhoneCompletion.of(PhoneOutcome.TIMEOUT)
                } catch (e: CancellationException) {
                    throw e
                } catch (_: Exception) {
                    PhoneCompletion.of(PhoneOutcome.UNAVAILABLE)
                } finally {
                    _prompt.update { if (it?.requestId == request.id) null else it }
                }
                // Complete before releasing a hand-off, so returning from Clock or a picker does
                // not cancel a request that already finished.
                runCatching {
                    core.call("phonetools.host.complete", buildJsonObject {
                        put("request_id", request.id)
                        put("outcome", completion.outcome)
                        completion.result?.let { put("result", it) }
                    })
                }
            } finally {
                if (handoff) state.update { it.copy(handoffs = it.handoffs - 1) }
            }
        }
        jobs.update { it + (request.id to job) }
        job.invokeOnCompletion { jobs.update { m -> m - request.id } }
        job.start()
    }

    private fun uiFor(requestId: String) = object : PhoneUi {
        override suspend fun paste(maxChars: Int): String? {
            val answer = CompletableDeferred<String?>()
            _prompt.value = PhonePrompt.Paste(requestId, maxChars, answer)
            return answer.await()?.take(maxChars)
        }

        override suspend fun show(title: String, value: String) {
            val answer = CompletableDeferred<Unit>()
            _prompt.value = PhonePrompt.Show(requestId, title, value, answer)
            answer.await()
        }

        override fun effectStarted(effect: PhoneEffect) = _effects.update { l -> l.filter { it.id != effect.id } + effect }
        override fun effectEnded(id: String) = _effects.update { l -> l.filter { it.id != id } }
    }

    /** Answers the open prompt; null declines a paste. */
    fun answerPaste(text: String?) {
        (_prompt.value as? PhonePrompt.Paste)?.answer?.complete(text)
    }

    fun dismissShown() {
        (_prompt.value as? PhonePrompt.Show)?.answer?.complete(Unit)
    }
}

private fun JsonObject.str(key: String): String? = (this[key] as? JsonPrimitive)?.contentOrNull

/** A short user-facing title for each tool. */
fun phoneToolTitle(tool: String): String = when (tool) {
    "phone.battery.get" -> "Read battery state"
    "phone.network.get" -> "Read network state"
    "phone.device.get" -> "Read device facts"
    "phone.notifications.status" -> "Check notification status"
    "phone.sensors.sample" -> "Sample a motion or light sensor"
    "phone.location.current" -> "Get your current location"
    "phone.clipboard.paste_text" -> "Paste text from the clipboard"
    "phone.clipboard.copy_text" -> "Copy text to the clipboard"
    "phone.photo.pick" -> "Pick photos"
    "phone.camera.capture_photo" -> "Take a photo"
    "phone.contacts.pick" -> "Pick a contact"
    "phone.alarm.open_clock" -> "Open Clock"
    "phone.flashlight.set" -> "Turn on the flashlight"
    "phone.tts.speak" -> "Speak text aloud"
    else -> tool
}

/** The approval card's lines describing exactly what the call will do. */
fun phoneApprovalDetails(tool: String, args: JsonObject): List<String> {
    fun s(key: String): String? = (args[key] as? JsonPrimitive)?.contentOrNull
    fun n(key: String): Long? = (args[key] as? JsonPrimitive)?.longOrNull
    return when (tool) {
        "phone.location.current" -> listOf(
            if (s("precision") == "precise") "Precise location" else "Approximate location (about 2 km)",
            "The agent gets the accuracy and age of the fix, not where you are.",
        )
        "phone.clipboard.paste_text" -> listOf("Up to ${n("maxChars") ?: 1024} characters. The agent gets the character count, not the text.")
        "phone.clipboard.copy_text" -> listOf("Text to copy:", s("text").orEmpty())
        "phone.photo.pick" -> listOf("Up to ${n("maxItems") ?: 1} photo(s). The agent gets the count, not the photos.")
        "phone.camera.capture_photo" -> listOf("${if (s("facing") == "front") "Front" else "Back"} camera. The photo stays on this device.")
        "phone.contacts.pick" -> listOf("One contact's ${s("field") ?: "name"}. The agent learns only that you picked one.")
        "phone.alarm.open_clock" -> listOf("You set the alarm or timer in Clock.")
        "phone.flashlight.set" -> listOf("Turns off by itself after 30 seconds or when you leave mux.")
        "phone.tts.speak" -> listOfNotNull("Text to speak:", s("text").orEmpty(), s("locale")?.let { "Voice: $it" })
        else -> emptyList()
    }
}
