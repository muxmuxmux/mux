package io.most.shared

import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.test.StandardTestDispatcher
import kotlinx.coroutines.test.advanceUntilIdle
import kotlinx.coroutines.test.runTest
import kotlin.test.AfterTest
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNull
import kotlin.test.assertTrue

@OptIn(ExperimentalCoroutinesApi::class)
class MongolianLatinTest {
    @AfterTest
    fun reset() { LanguageTools.translation = NoTranslationEngine }

    @Test
    fun transliteratesChatRomanisation() {
        val cases = mapOf(
            // Matus's example: "how expensive is it elsewhere".
            "oor gazar ymar unetei bga bol" to "өөр газар ямар үнэтэй байгаа бол",
            "sn bn uu" to "сайн байна уу",
            "Chi haana bn?" to "Чи хаана байна?",
            "bi chamd hairtai" to "би чамд хайртай",
            "margaash uulzah uu" to "маргааш уулзах уу",
            "tegeed yaj bh ve" to "тэгээд яаж байх вэ",
            "bolohgui" to "болохгүй",
            "khuuhed" to "хүүхэд",
            "öglöö" to "өглөө",
            "2 tsag, ok?" to "2 цаг, ок?",
            "Sn uu, ямар байна" to "Сайн уу, ямар байна",
        )
        for ((latin, cyrillic) in cases) assertEquals(cyrillic, MongolianLatin.toCyrillic(latin), latin)
        assertTrue(MongolianLatin.isMostlyLatin("oor gazar ymar unetei bga bol"))
        assertFalse(MongolianLatin.isMostlyLatin("Сайн байна уу"))
        assertEquals("Mongolian (Latin)", languageName(MongolianLatin.CODE))
    }

    private fun setup(scope: kotlinx.coroutines.test.TestScope): Triple<FakeCore, ItemTextState, TagEngine> {
        val mlkit = TagEngine("mlkit", listOf("en", "sk")).also { it.installed += listOf("en", "sk") }
        val opus = FakeOpus().also { it.installed += OpusModels.all.map { m -> m.id } }
        LanguageTools.translation = RoutedTranslationEngine(null, mlkit, opus)
        val core = FakeCore()
        return Triple(core, ItemTextState(Api(core), CoroutineScope(StandardTestDispatcher(scope.testScheduler))), opus)
    }

    @Test
    fun aLatinMongolianMessageIsReadAsCyrillicThenTranslated() = runTest {
        val (core, st, opus) = setup(this)
        core.prefs[0] = mutableMapOf(TranslatePrefs.TARGET to "en")
        core.prefs[7] = mutableMapOf(TranslatePrefs.INCOMING_FROM to MongolianLatin.CODE)
        st.loadGlobal(); st.loadConversation(7); advanceUntilIdle()
        val item = textMessage(1, "oor gazar ymar unetei bga bol")
        st.translateItem(item); advanceUntilIdle()
        assertEquals(listOf("mn>en"), opus.calls, "OPUS-MT gets Cyrillic Mongolian")
        assertEquals("өөр газар ямар үнэтэй байгаа бол", core.texts[1L to "transliteration"]?.text, "the Cyrillic is kept for Info")
        val tl = core.texts[1L to "translation"]!!
        assertEquals("opus-mt[mn>en](өөр газар ямар үнэтэй байгаа бол)", tl.text)
        assertEquals(MongolianLatin.CODE, tl.sourceLang)
        assertTrue(st.shownText(item, item.summary).note!!.startsWith(LOW_QUALITY_LABEL))
    }

    @Test
    fun anUnrecognizedMessageOffersMongolianLatinInsteadOfAnError() = runTest {
        val (core, st, opus) = setup(this)
        core.prefs[0] = mutableMapOf(TranslatePrefs.TARGET to "en")
        st.loadGlobal(); advanceUntilIdle()
        val item = textMessage(2, "sn bn uu")
        st.translateItem(item); advanceUntilIdle()
        assertEquals(true, st.undetected[2], "no dead end: the bubble offers a choice")
        assertNull(st.translateErrors[2])
        st.translateItem(item, MongolianLatin.CODE); advanceUntilIdle()
        assertNull(st.undetected[2])
        assertEquals("opus-mt[mn>en](сайн байна уу)", core.texts[2L to "translation"]?.text)
        assertEquals(listOf("mn>en"), opus.calls)
    }

    @Test
    fun aMongolianSetChatTransliteratesLatinButNotCyrillic() = runTest {
        val (core, st, opus) = setup(this)
        core.prefs[7] = mutableMapOf(TranslatePrefs.INCOMING_FROM to "mn", TranslatePrefs.INCOMING_TO to "sk")
        st.loadGlobal(); st.loadConversation(7); advanceUntilIdle()
        st.translateItem(textMessage(3, "bi chamd hairtai")); advanceUntilIdle()
        assertEquals("mlkit[en>sk](opus-mt[mn>en](би чамд хайртай))", core.texts[3L to "translation"]?.text, "the chat's target (Slovak) is used, through English")
        st.translateItem(textMessage(4, "Сайн байна уу")); advanceUntilIdle()
        assertNull(core.texts[4L to "transliteration"], "Cyrillic is not transliterated")
        assertEquals(2, opus.calls.size)
    }

    @Test
    fun theDraftPreviewTransliteratesToo() = runTest {
        val (_, st, _) = setup(this)
        st.loadGlobal(); advanceUntilIdle()
        val r = st.translatePreview("sn bn uu", "en", source = MongolianLatin.CODE)
        assertTrue(r is TranslatePreview.Ready, "$r")
        assertEquals("сайн байна уу", r.cyrillic)
        assertEquals("opus-mt[mn>en](сайн байна уу)", r.text)
        assertTrue(r.lowQuality)
    }
}
