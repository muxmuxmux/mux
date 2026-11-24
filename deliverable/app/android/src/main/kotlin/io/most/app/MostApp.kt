package io.most.app

import android.app.Application
import kotlinx.coroutines.launch

class MostApp : Application() {
    override fun onCreate() {
        super.onCreate()
        // The last hub list, read now so the hub draws it in its first frame (views.md "Opening the app").
        val snapshotFile = filesDir.resolve("hub-snapshot.json")
        io.most.shared.HubSnapshot.storage = object : io.most.shared.HubSnapshot.Storage {
            override fun read(): String? = snapshotFile.takeIf { it.exists() }?.readText()
            override fun write(text: String) {
                val tmp = filesDir.resolve("hub-snapshot.json.tmp")
                tmp.writeText(text)
                tmp.renameTo(snapshotFile)
            }
        }
        io.most.shared.HubSnapshot.preload()
        // Start-up timing for the log: rows only, never their content.
        io.most.shared.HubTiming.report = { rows, fromSnapshot ->
            val ms = android.os.SystemClock.elapsedRealtime() - android.os.Process.getStartElapsedRealtime()
            android.util.Log.i("most", "Hub first rows: $rows rows ${if (fromSnapshot) "from the snapshot" else "from the core"}, ${ms} ms after process start")
        }
        Notifications.createChannels(this)
        Calls.createChannels(this)
        CodeNotifications.createChannel(this)
        // The in-app banner's Copy marks the clip sensitive too (views.md "One-time codes").
        io.most.shared.OneTimeCodeClipboard.copy = { code, label -> CodeNotifications.copySensitive(this, code, label) }
        io.most.shared.OneTimeCodeNotices.withdraw = { itemId -> CodeNotifications.cancel(this, CodeNotifications.notificationId(itemId)) }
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
