package io.most.shared

import kotlin.concurrent.Volatile

// On-device language tools (apps.md "On-device language tools"): the engines run on the device
// and never send message text or audio anywhere. Platform code installs the real engines at start;
// tests and platforms without them use the "unavailable" defaults.

/** A multilingual Whisper model the user can download on a tap, with its pinned size and hash. */
data class SpeechModel(
    val id: String,
    val label: String,
    val sizeBytes: Long,
    val url: String,
    val sha256: String,
    val note: String,
)

object SpeechModels {
    private const val BASE_URL = "https://huggingface.co/ggerganov/whisper.cpp/resolve/main/"

    val Base = SpeechModel(
        "ggml-base-q5_1", "Base", 59_707_625, BASE_URL + "ggml-base-q5_1.bin",
        "422f1ae452ade6f30a004d7e5c6a43195e4433bc370bf23fac9cc591f01a8898",
        "Faster; good for English",
    )
    val Small = SpeechModel(
        "ggml-small-q5_1", "Small", 190_085_487, BASE_URL + "ggml-small-q5_1.bin",
        "ae85e4a935d7a567bd102fe55afc16bb595bdb618e11b2fc7591bc08120411bb",
        "Slower; noticeably better for Slovak and Mongolian",
    )
    val all = listOf(Base, Small)

    fun byId(id: String?): SpeechModel? = all.firstOrNull { it.id == id }
}

/** The languages a transcription can be forced to ("Transcribe again as"); "auto" detects it. */
val transcriptionLanguages = listOf("auto", "en", "sk", "mn")

class Transcript(val lang: String, val text: String)

/** On-device speech-to-text for voice notes. */
interface SpeechEngine {
    val available: Boolean

    /** IDs of the speech models that are downloaded and verified. */
    fun installedModels(): List<String>

    /** Downloads and verifies a model; [onProgress] gets the bytes received so far. */
    suspend fun download(model: SpeechModel, onProgress: (Long) -> Unit)

    fun delete(modelId: String)

    /** Transcribes a stored audio file. [language] is a Whisper code or "auto". */
    suspend fun transcribe(audioPath: String, modelId: String, language: String): Transcript
}

object NoSpeechEngine : SpeechEngine {
    override val available = false
    override fun installedModels() = emptyList<String>()
    override suspend fun download(model: SpeechModel, onProgress: (Long) -> Unit) = throw UnsupportedOperationException("Transcription is not available on this device")
    override fun delete(modelId: String) {}
    override suspend fun transcribe(audioPath: String, modelId: String, language: String): Transcript =
        throw UnsupportedOperationException("Transcription is not available on this device")
}

/** The engines in use. Platform code sets them once at start. */
object LanguageTools {
    @Volatile
    var speech: SpeechEngine = NoSpeechEngine
}

/** "60 MB", "190 MB". */
fun formatSize(bytes: Long): String = when {
    bytes >= 1_000_000 -> "${(bytes + 500_000) / 1_000_000} MB"
    bytes >= 1_000 -> "${(bytes + 500) / 1_000} kB"
    else -> "$bytes B"
}

private val languageNames = mapOf(
    "en" to "English", "sk" to "Slovak", "mn" to "Mongolian", "cs" to "Czech", "de" to "German",
    "fr" to "French", "es" to "Spanish", "it" to "Italian", "pl" to "Polish", "hu" to "Hungarian",
    "ru" to "Russian", "uk" to "Ukrainian", "zh" to "Chinese", "ja" to "Japanese", "ko" to "Korean",
)

/** The English name of a language code, "Auto" for "auto". */
fun languageName(code: String): String = when (code) {
    "auto" -> "Auto"
    "" -> "an unknown language"
    else -> languageNames[code.substringBefore('-').lowercase()] ?: platformLanguageName(code)
}

/** The platform's English name for a language code, or the code itself. */
expect fun platformLanguageName(code: String): String

/** True for a voice note: an audio message the network marks as a voice message (views.md). */
fun isVoiceNote(item: Item): Boolean {
    val p = item.payload as? kotlinx.serialization.json.JsonObject ?: return false
    val msgtype = (p["msgtype"] as? kotlinx.serialization.json.JsonPrimitive)?.content
    return item.kind == "message" && msgtype == "m.audio" && p.containsKey("org.matrix.msc3245.voice")
}
