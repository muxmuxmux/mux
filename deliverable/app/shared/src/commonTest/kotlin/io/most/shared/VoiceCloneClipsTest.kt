package io.most.shared

import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.flow.SharedFlow
import kotlinx.coroutines.test.runTest
import kotlinx.serialization.SerializationException
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonArray
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import kotlinx.serialization.json.putJsonObject
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertTrue

class VoiceCloneClipsTest {
    private class Answer(val result: JsonElement) : CoreClient {
        override val events: SharedFlow<JsonObject> = MutableSharedFlow()
        override suspend fun call(method: String, params: JsonObject): JsonElement = result
    }

    @Test
    fun anEmptyAnswerIsNoClipsNotAnError() = runTest {
        assertEquals(emptyList(), Api(Answer(JsonNull)).personVoiceNotes(1))
        assertEquals(emptyList(), Api(Answer(buildJsonArray {})).personVoiceNotes(1))
    }

    @Test
    fun clipsFromTwoNetworksDecode() = runTest {
        fun note(id: Long, network: String, kind: String) = buildJsonObject {
            putJsonObject("item") {
                put("id", id); put("kind", "message"); put("blob_ref", "b$id"); put("sender_identity_id", 11)
                putJsonObject("payload") { put("msgtype", "m.audio"); putJsonObject("org.matrix.msc3245.voice") {} }
            }
            put("network", network); put("chat_title", "Fixture"); put("chat_kind", kind)
        }
        val clips = Api(Answer(buildJsonArray { add(note(2, "telegram", "group")); add(note(1, "whatsapp", "dm")) })).personVoiceNotes(1)
        assertEquals(listOf("telegram", "whatsapp"), clips.map { it.network })
        assertTrue(clips.all { isVoiceNote(it.item) })
    }

    @Test
    fun rawErrorsNeverReachTheScreen() {
        val raw = SerializationException("Expected JsonArray, but had JsonNull. JSON input: null")
        assertEquals("Couldn't load voice clips.", voiceCloneProblem(raw, "Couldn't load voice clips."))
        assertEquals("Only 3 seconds of clear speech were found.",
            voiceCloneProblem(VoiceCloneError("Only 3 seconds of clear speech were found."), "Couldn't build the voice."))
    }
}
