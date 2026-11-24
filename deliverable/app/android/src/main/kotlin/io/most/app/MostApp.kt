package io.most.app

import android.app.Application
import kotlinx.coroutines.launch

class MostApp : Application() {
    override fun onCreate() {
        super.onCreate()
        Notifications.createChannels(this)
        Calls.createChannels(this)
        CodeNotifications.createChannel(this)
        // The in-app banner's Copy marks the clip sensitive too (views.md "One-time codes").
        io.most.shared.OneTimeCodeClipboard.copy = { code, label -> CodeNotifications.copySensitive(this, code, label) }
        // On-device transcription (apps.md "On-device language tools").
        io.most.shared.LanguageTools.speech = io.most.shared.AndroidSpeechEngine(this)
        // Translation, routed per language pair: Gemini Nano where the phone has it, then ML Kit,
        // then OPUS-MT for Mongolian (apps.md "Translation: three engines").
        val mlkit = io.most.shared.MlKitTranslationEngine()
        val gemini = io.most.shared.GeminiNanoEngine { mlkit.languages }
        io.most.shared.GeminiNano.engine = gemini
        io.most.shared.LanguageTools.translation = io.most.shared.RoutedTranslationEngine(gemini, mlkit, io.most.shared.OpusMtEngine(this))
        io.most.shared.LanguageTools.geminiStatus = { gemini.refresh(); gemini.statusText }
        kotlinx.coroutines.MainScope().launch { gemini.refresh() }
    }
}
