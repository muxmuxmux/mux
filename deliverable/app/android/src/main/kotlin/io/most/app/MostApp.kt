package io.most.app

import android.app.Application

class MostApp : Application() {
    override fun onCreate() {
        super.onCreate()
        Notifications.createChannels(this)
        Calls.createChannels(this)
        // On-device transcription (apps.md "On-device language tools").
        io.most.shared.LanguageTools.speech = io.most.shared.AndroidSpeechEngine(this)
    }
}
