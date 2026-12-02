package io.most.desktop

import io.most.shared.PhoneCompletion
import io.most.shared.PhoneEffect
import io.most.shared.PhoneOutcome
import io.most.shared.PhonePlatform
import io.most.shared.PhoneToolRequest
import io.most.shared.PhoneUi
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.NonCancellable
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.contentOrNull
import kotlinx.serialization.json.longOrNull
import kotlinx.serialization.json.put
import java.awt.FileDialog
import java.awt.Frame

/**
 * The Mac's phone tools (phone-tools.md "Mac"). The Swift host serves device facts, copy, Clock and
 * speech; this app serves paste and photo selection, which need its window.
 */
internal class MacPhonePlatform(
    private val client: HostClient,
    private val window: Frame,
    private val scope: CoroutineScope,
    hostTools: Collection<String>,
) : PhonePlatform {
    override val tools: Set<String> = hostTools.filter { it in HOST_TOOLS }.toSet() + LOCAL_TOOLS

    override fun handsOff(tool: String) = tool == "phone.photo.pick" || tool == "phone.alarm.open_clock"

    override fun releaseAll() {
        scope.launch { runCatching { client.call("desktop.phone.stop") } }
    }

    override suspend fun run(request: PhoneToolRequest, ui: PhoneUi): PhoneCompletion = when (request.tool) {
        "phone.clipboard.paste_text" -> {
            val max = (request.args["maxChars"] as? JsonPrimitive)?.longOrNull?.toInt() ?: 1024
            val text = ui.paste(max)
            if (text == null) PhoneCompletion.of(PhoneOutcome.DENIED)
            else PhoneCompletion.ok(buildJsonObject { put("chars", text.length) })
        }
        "phone.photo.pick" -> pickPhotos((request.args["maxItems"] as? JsonPrimitive)?.longOrNull?.toInt() ?: 1)
        in HOST_TOOLS -> host(request, ui)
        else -> PhoneCompletion.of(PhoneOutcome.UNAVAILABLE)
    }

    private suspend fun host(request: PhoneToolRequest, ui: PhoneUi): PhoneCompletion {
        val speech = request.tool == "phone.tts.speak"
        if (speech) ui.effectStarted(PhoneEffect(SPEECH, "Speaking") { releaseAll() })
        try {
            val answer = client.call("desktop.phone.run", buildJsonObject {
                put("tool", request.tool)
                put("args", request.args)
            }) as? JsonObject ?: return PhoneCompletion.of(PhoneOutcome.UNAVAILABLE)
            val outcome = (answer["outcome"] as? JsonPrimitive)?.contentOrNull ?: PhoneOutcome.UNAVAILABLE
            return PhoneCompletion(outcome, answer["result"] as? JsonObject)
        } catch (e: CancellationException) {
            if (speech) withContext(NonCancellable) { runCatching { client.call("desktop.phone.stop") } }
            throw e
        } finally {
            if (speech) ui.effectEnded(SPEECH)
        }
    }

    /** A system file dialog limited to images. Only the count leaves this function. */
    private suspend fun pickPhotos(maxItems: Int): PhoneCompletion = withContext(Dispatchers.Main) {
        val dialog = FileDialog(window, "Choose photos", FileDialog.LOAD)
        try {
            dialog.isMultipleMode = maxItems > 1
            dialog.setFilenameFilter { _, name -> name.substringAfterLast('.', "").lowercase() in IMAGE_TYPES }
            dialog.isVisible = true
            val files = dialog.files.orEmpty().filter { it.extension.lowercase() in IMAGE_TYPES }.take(maxItems)
            if (files.isEmpty()) PhoneCompletion.of(PhoneOutcome.CANCELLED)
            else PhoneCompletion.ok(buildJsonObject { put("count", files.size) })
        } finally {
            dialog.dispose()
        }
    }

    companion object {
        private const val SPEECH = "speech"
        private val IMAGE_TYPES = setOf("jpg", "jpeg", "png", "heic", "heif", "gif", "webp", "tif", "tiff")
        val HOST_TOOLS = setOf(
            "phone.battery.get", "phone.network.get", "phone.device.get", "phone.notifications.status",
            "phone.clipboard.copy_text", "phone.alarm.open_clock", "phone.tts.speak",
        )
        val LOCAL_TOOLS = setOf("phone.clipboard.paste_text", "phone.photo.pick")

        /** The host tools the Swift host reports. */
        suspend fun hostTools(client: HostClient): List<String> =
            (runCatching { client.call("desktop.phone.tools") }.getOrNull() as? JsonArray)
                ?.mapNotNull { (it as? JsonPrimitive)?.contentOrNull }.orEmpty()
    }
}
