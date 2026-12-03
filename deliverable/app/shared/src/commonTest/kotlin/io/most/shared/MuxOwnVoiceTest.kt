package io.most.shared

import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNull

class MuxOwnVoiceTest {
    private val mine = PersonVoice(personId = 1, identityIds = listOf(10), name = "Me", builtAt = 1, consentAt = 1,
        clips = 3, speechMs = 15_000, accepted = true, self = true)
    private val alice = PersonVoice(personId = 2, identityIds = listOf(20), name = "Alice", builtAt = 1, consentAt = 1,
        clips = 3, speechMs = 15_000, accepted = true)

    @Test
    fun onlyTheUsersOwnVoiceCanBeMuxsVoice() {
        assertEquals(mine, muxVoiceFor(listOf(alice, mine), TalkSettings.MUX_VOICE_SELF))
        // A friend's voice is never mux's voice, whatever is stored.
        assertNull(muxVoiceFor(listOf(alice), TalkSettings.MUX_VOICE_SELF))
        assertNull(muxVoiceFor(listOf(alice.copy(self = false, personId = 1)), TalkSettings.MUX_VOICE_SELF))
        assertNull(muxVoiceFor(listOf(mine.copy(enabled = false)), TalkSettings.MUX_VOICE_SELF))
        assertNull(muxVoiceFor(listOf(mine), ""))
        assertNull(muxVoiceFor(listOf(mine), "mux:kristin"))
        // And the user's own voice never reads a friend's messages.
        assertNull(voiceFor(listOf(mine), senderIdentityId = 10, personId = 1))
        assertEquals(alice, voiceFor(listOf(mine, alice), senderIdentityId = 20))
        assertEquals(TalkSettings.MUX_VOICE_SELF, TalkSettings.from(mapOf(TalkSettings.MUX_VOICE to "self")).muxVoice)
        assertEquals("", TalkSettings.from(null).muxVoice)
    }

    private class Recorder : SpeechOutput {
        val calls = mutableListOf<String>()
        override val available = true
        override fun voices() = emptyList<TalkVoice>()
        override fun speak(text: String, voice: String, rate: Float, pitch: Float, onDone: () -> Unit) { calls += "[$voice] $text"; onDone() }
        override fun speakAs(clone: PersonVoice?, text: String, voice: String, rate: Float, pitch: Float,
            onStart: (PersonVoice?) -> Unit, onDone: () -> Unit) { calls += "<${clone?.name}> $text"; onStart(clone); onDone() }
        override fun stop() {}
    }

    private val conv = 7L
    private val start = 1_000_000_000L

    private fun reply(id: Long, text: String): JsonObject = buildJsonObject {
        put("type", "item.added"); put("conversation_id", conv)
        put("item", MostJson.encodeToJsonElement(Item.serializer(),
            textMessage(id, text, conv).copy(ts = start + 5_000, senderName = "mux")))
    }

    private fun reader(out: Recorder, muxVoice: String, voices: List<PersonVoice>, labels: MutableList<String?>) =
        TalkReader(out, conv, group = false, mux = true, startedAt = start,
            settings = { TalkSettings(voice = "talk-voice", muxVoice = muxVoice, muxSpeech = TalkMuxSpeech.Complete) },
            voices = { voices }, onSynthetic = { labels += it })

    @Test
    fun muxRepliesUseTheChosenVoice() {
        val labels = mutableListOf<String?>()
        val own = Recorder()
        reader(own, TalkSettings.MUX_VOICE_SELF, listOf(alice, mine), labels).onEvent(reply(1, "Done, I booked it."))
        assertEquals(listOf("<Me> Done, I booked it."), own.calls)
        assertEquals(listOf("You", null), labels, "labelled as the user's synthetic voice")

        // Without the user's own voice, My voice falls back to the Talk voice; a friend's voice is never used.
        val friendOnly = Recorder()
        reader(friendOnly, TalkSettings.MUX_VOICE_SELF, listOf(alice), mutableListOf()).onEvent(reply(1, "Done."))
        assertEquals(listOf("[talk-voice] Done."), friendOnly.calls)

        val kristin = Recorder()
        reader(kristin, "mux:kristin", listOf(mine), mutableListOf()).onEvent(reply(1, "Done."))
        assertEquals(listOf("[mux:kristin] Done."), kristin.calls)

        val same = Recorder()
        reader(same, "", listOf(mine), mutableListOf()).onEvent(reply(1, "Done."))
        assertEquals(listOf("[talk-voice] Done."), same.calls)
    }
}
