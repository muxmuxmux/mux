package io.most.shared

import kotlinx.serialization.Serializable
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import kotlin.concurrent.Volatile

// Friends' voices (talk-mode.md "Friends' voices"): a synthetic copy of a person's voice, built on
// the device from voice notes they sent or samples recorded in mux, used only to read that person's
// own messages to the user in Talk mode. The safeguards are in safety.md "Synthetic voices": voices
// stay in the app's private storage and never reach the Core, backups, exports, MCP or phone tools.

/** One voice note the person sent (Core `person.voice_notes`). */
@Serializable
data class VoiceNoteClip(
    val item: Item,
    val network: String = "",
    val chatTitle: String = "",
    val chatKind: String = "",
)

suspend fun Api.personVoiceNotes(personId: Long, limit: Int = 200): List<VoiceNoteClip> =
    client.request<List<VoiceNoteClip>?>("person.voice_notes", buildJsonObject { put("person_id", personId); put("limit", limit) })
        .orEmpty()

/**
 * What the Voice clone page says when something fails: a [VoiceCloneError]'s own words, otherwise
 * [fallback]. The failure's class goes to the content-free log; its message never reaches the screen,
 * since raw errors can quote stored data.
 */
fun voiceCloneProblem(e: Exception, fallback: String): String {
    if (e is VoiceCloneError) return e.message ?: fallback
    voiceLog("voice clone: ${fallback.trimEnd('.')}: ${e::class.simpleName}")
    return fallback
}

/** One file the voice clone model is made of, with its pinned size and hash. */
data class VoiceCloneFile(val name: String, val url: String, val sizeBytes: Long, val sha256: String)

/** The voice clone model (talk-mode.md "The voice clone model"): Pocket TTS and its helpers. */
object VoiceCloneModel {
    private const val POCKET = "https://huggingface.co/csukuangfj2/sherpa-onnx-pocket-tts-int8-2026-01-26/resolve/4145e1e8ec6c81dc73a28641c6ab031ab57ea5b3/"
    private const val RELEASES = "https://github.com/k2-fsa/sherpa-onnx/releases/download/"

    val files = listOf(
        VoiceCloneFile("lm_flow.int8.onnx", POCKET + "lm_flow.int8.onnx", 9_962_530,
            "8d627d235c44a597da908e1085ebe241cbbe358964c502c5a5063d18851a5529"),
        VoiceCloneFile("lm_main.int8.onnx", POCKET + "lm_main.int8.onnx", 76_341_079,
            "bfc0c7e7e3d72864fa3bb2ee499f62f21ddc1474b885f5f3ca570f8be73e787e"),
        VoiceCloneFile("encoder.onnx", POCKET + "encoder.onnx", 72_713_165,
            "e8f2f6d301ffb96e398b138a7dc6d3038622d236044636b73d920bab85890260"),
        VoiceCloneFile("decoder.int8.onnx", POCKET + "decoder.int8.onnx", 22_693_618,
            "12b0857402d31aead94df19d6783b4350d1f740e811f3a3202c70ad89ae11eea"),
        VoiceCloneFile("text_conditioner.onnx", POCKET + "text_conditioner.onnx", 16_388_343,
            "0b84e837d7bfaf2c896627b03e3f080320309f37f4fc7df7698c644f7ba5e6b1"),
        VoiceCloneFile("vocab.json", POCKET + "vocab.json", 69_478,
            "6fb646346cf931016f70c4921aab0900ce7a304b893cb02135c74e294abfea01"),
        VoiceCloneFile("token_scores.json", POCKET + "token_scores.json", 123_616,
            "5be2f278caf9b9800741f0fd82bff677f4943ec764c356f907213434b622d958"),
        VoiceCloneFile("silero_vad.onnx", RELEASES + "asr-models/silero_vad.onnx", 643_854,
            "9e2449e1087496d8d4caba907f23e0bd3f78d91fa552479bb9c23ac09cbb1fd6"),
        VoiceCloneFile("gtcrn_simple.onnx", RELEASES + "speech-enhancement-models/gtcrn_simple.onnx", 535_638,
            "e77603ac0c23dac3227dd2d7135b3a585cbee2679048aecfa886657d3ae1b534"),
        VoiceCloneFile("campplus_en_voxceleb_16k.onnx",
            RELEASES + "speaker-recongition-models/3dspeaker_speech_campplus_sv_en_voxceleb_16k.onnx", 29_596_979,
            "98daf9bcf1c8abf3db374fec4c27a5eda7c58705bb3f180d057b085a72a88bb5"),
    )
    val sizeBytes: Long = files.sumOf { it.sizeBytes }

    /** The languages the model speaks (talk-mode.md "Languages"). */
    val languages = setOf("en")

    const val CREDIT = "Pocket TTS by Kyutai (CC-BY-4.0), Silero VAD (MIT), GTCRN (MIT) and 3D-Speaker CAM++ " +
        "(Apache-2.0), on sherpa-onnx (Apache-2.0). Kyutai forbids cloning a voice without explicit and lawful consent."
}

/** How noisy a clip is, from its speech-to-background level. */
enum class NoiseLevel(val label: String) { Clean("Clean"), Some("Some noise"), Noisy("Noisy") }

/** What the engine found in one clip. */
@Serializable
data class ClipQuality(
    /** The speech found, in milliseconds, after silence is dropped. */
    val speechMs: Long,
    val noise: NoiseLevel,
    /** False when the clip holds more than one voice; null when it is too short to tell. */
    val oneSpeaker: Boolean?,
)

/** The quality hint a clip row shows: "7 s of speech · Clean · One speaker". */
fun ClipQuality.hint(): String = buildList {
    add("${(speechMs + 500) / 1000} s of speech")
    add(noise.label)
    when (oneSpeaker) {
        true -> add("One speaker")
        false -> add("More than one voice")
        null -> {}
    }
}.joinToString(" · ")

/** The minimum speech of a clip that is checked automatically, and of a voice. */
const val CLONE_MIN_SPEECH_MS = 5_000L

/** The most speech a voice keeps. */
const val CLONE_MAX_SPEECH_MS = 20_000L

/** Whether a clip is good enough to be checked automatically. */
fun ClipQuality.usable(): Boolean = speechMs >= CLONE_MIN_SPEECH_MS && noise != NoiseLevel.Noisy && oneSpeaker != false

/** Orders usable clips best first: clean before noisy, then more speech. */
private fun ClipQuality.score(): Long = (if (noise == NoiseLevel.Clean) 1_000_000L else 0L) + speechMs.coerceAtMost(60_000)

/**
 * The clips checked when the page first opens with no selection (talk-mode.md "The Voice clone
 * page"): the best three to five usable ones, or as many as there are.
 */
fun preselectClips(qualities: Map<String, ClipQuality>): Set<String> =
    qualities.filterValues { it.usable() }.entries
        .sortedByDescending { it.value.score() }
        .take(5).map { it.key }.toSet()

/** A clip on the Voice clone page: a voice note from a chat, or a sample recorded in mux. */
data class CloneClip(
    /** "item:<id>" or "sample:<id>". */
    val key: String,
    val durationMs: Long,
    val ts: Long,
    /** "WhatsApp · Alice" or "Recorded in mux". */
    val source: String,
    /** The chat's voice note, or null for a recorded sample. */
    val item: Item? = null,
    val sample: VoiceSample? = null,
)

fun clipKey(item: Item) = "item:${item.id}"
fun clipKey(sample: VoiceSample) = "sample:${sample.id}"

/** A sample recorded in mux for a person, kept only in the app's private storage. */
@Serializable
data class VoiceSample(val id: String, val path: String, val durationMs: Long, val ts: Long)

/** A person's synthetic voice. */
@Serializable
data class PersonVoice(
    val personId: Long,
    /** The person's identities when it was built; it follows them through merges (people.md). */
    val identityIds: List<Long>,
    val name: String,
    val builtAt: Long,
    /** When the user confirmed they have the person's permission (talk-mode.md "Consent"). */
    val consentAt: Long,
    val clips: Int,
    val speechMs: Long,
    /** False until **Use this voice**; a voice that was never accepted is a draft. */
    val accepted: Boolean = false,
    /** **Turn off** keeps the voice but reads in the normal voice. */
    val enabled: Boolean = true,
) {
    val active: Boolean get() = accepted && enabled
}

/** The voice that reads a message, by the sender identity or person it came from. */
fun voiceFor(voices: List<PersonVoice>, senderIdentityId: Long?, personId: Long? = null): PersonVoice? =
    voices.firstOrNull { it.active && (senderIdentityId != null && senderIdentityId in it.identityIds) }
        ?: personId?.let { id -> voices.firstOrNull { it.active && it.personId == id } }

/** Why a build stopped, in words for the page. */
class VoiceCloneError(message: String) : Exception(message)

/** The prompt shown while recording a sample: public-domain Harvard sentences. */
const val CLONE_SAMPLE_PROMPT = "The birch canoe slid on the smooth planks. Glue the sheet to the dark blue background. " +
    "It's easy to tell the depth of a well. These days a chicken leg is a rare dish. Rice is often served in round bowls. " +
    "The juice of lemons makes fine punch. The box was thrown beside the parked truck."

/** The sentence **Preview** reads. */
const val CLONE_PREVIEW_TEXT = "Hey, it's me. I just wanted to say I'll be there in about ten minutes."

/**
 * On-device voice cloning. Android with the standard edition has it; elsewhere it is unavailable.
 * Callers keep one build or analysis at a time; synthesis calls are serialized by the engine.
 */
interface VoiceCloneEngine {
    val available: Boolean

    fun modelInstalled(): Boolean

    /** Downloads and verifies the model; [onProgress] gets the bytes received so far. Only after a tap. */
    suspend fun download(onProgress: (Long) -> Unit)

    fun deleteModel()

    /** Decodes a stored audio file and measures its speech, noise and speakers. */
    suspend fun analyze(path: String): ClipQuality

    /**
     * Builds a draft voice from [paths]: finds the speech, reduces noise, keeps the person's dominant
     * voice and up to [CLONE_MAX_SPEECH_MS] of the best speech. Throws [VoiceCloneError].
     */
    suspend fun build(personId: Long, identityIds: List<Long>, name: String, consentAt: Long, paths: List<String>): PersonVoice

    /** Every stored voice, drafts included. */
    fun voices(): List<PersonVoice>

    fun save(voice: PersonVoice)

    /** Deletes the person's voice and its processed audio, and their recorded samples unless [withSamples] is false. */
    fun deleteVoice(personId: Long, withSamples: Boolean = true)

    fun deleteAllVoices()

    fun samples(personId: Long): List<VoiceSample>

    /** Moves a recording into the person's private samples. */
    fun addSample(personId: Long, file: PickedFile): VoiceSample

    fun deleteSample(personId: Long, id: String)

    /** The checked clips, or null when the page never saved a selection. */
    fun selection(personId: Long): Set<String>?

    fun setSelection(personId: Long, keys: Set<String>)

    /** Speaks [text] in [voice]; [onDone] runs when it has been spoken, stopped or failed (false). */
    fun speak(voice: PersonVoice, text: String, rate: Float, onDone: (Boolean) -> Unit)

    fun stop()

    /** Frees the loaded synthesis model; it loads again on the next speak. */
    fun release()
}

object NoVoiceCloneEngine : VoiceCloneEngine {
    override val available = false
    override fun modelInstalled() = false
    override suspend fun download(onProgress: (Long) -> Unit) = throw UnsupportedOperationException("Voice cloning is not available on this device")
    override fun deleteModel() {}
    override suspend fun analyze(path: String): ClipQuality = throw UnsupportedOperationException("Voice cloning is not available on this device")
    override suspend fun build(personId: Long, identityIds: List<Long>, name: String, consentAt: Long, paths: List<String>): PersonVoice =
        throw VoiceCloneError("Voice cloning is not available on this device")
    override fun voices() = emptyList<PersonVoice>()
    override fun save(voice: PersonVoice) {}
    override fun deleteVoice(personId: Long, withSamples: Boolean) {}
    override fun deleteAllVoices() {}
    override fun samples(personId: Long) = emptyList<VoiceSample>()
    override fun addSample(personId: Long, file: PickedFile): VoiceSample = throw UnsupportedOperationException("Voice cloning is not available on this device")
    override fun deleteSample(personId: Long, id: String) {}
    override fun selection(personId: Long): Set<String>? = null
    override fun setSelection(personId: Long, keys: Set<String>) {}
    override fun speak(voice: PersonVoice, text: String, rate: Float, onDone: (Boolean) -> Unit) = onDone(false)
    override fun stop() {}
    override fun release() {}
}

/** The engine in use; platform code sets it once at start. */
object VoiceCloning {
    @Volatile
    var engine: VoiceCloneEngine = NoVoiceCloneEngine
}

/**
 * The language the person mostly writes in, from the languages of their recent texts; null when
 * there are too few to tell. The page says "Not available for <language> yet" when it is one the
 * model does not speak.
 */
fun dominantLanguage(langs: List<String?>): String? {
    val known = langs.filterNotNull().map { it.substringBefore('-').lowercase() }
    if (known.size < 3) return null
    val (lang, n) = known.groupingBy { it }.eachCount().maxByOrNull { it.value } ?: return null
    return lang.takeIf { n * 2 > known.size }
}
