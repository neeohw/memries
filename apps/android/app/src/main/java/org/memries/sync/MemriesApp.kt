package org.memries.sync

import android.app.Application
import org.memries.sync.sync.Scheduler

class MemriesApp : Application() {
    override fun onCreate() {
        super.onCreate()
        Notifications.createChannels(this)
        Scheduler.apply(this)
    }
}
