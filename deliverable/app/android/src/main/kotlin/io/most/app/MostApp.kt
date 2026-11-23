package io.most.app

import android.app.Application

class MostApp : Application() {
    override fun onCreate() {
        super.onCreate()
        Notifications.createChannels(this)
        Calls.createChannels(this)
    }
}
