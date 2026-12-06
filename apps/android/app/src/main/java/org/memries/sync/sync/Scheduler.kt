package org.memries.sync.sync

import android.content.Context
import android.provider.MediaStore
import androidx.work.Constraints
import androidx.work.ExistingPeriodicWorkPolicy
import androidx.work.ExistingWorkPolicy
import androidx.work.NetworkType
import androidx.work.OneTimeWorkRequestBuilder
import androidx.work.PeriodicWorkRequestBuilder
import androidx.work.WorkManager
import androidx.work.workDataOf
import org.memries.sync.data.Settings
import java.time.Duration

/**
 * When sync runs (ADR 0034): every fifteen minutes, Android's floor, and soon
 * after MediaStore reports new media. Wi-Fi only unless the reader says
 * otherwise. WorkManager keeps both across reboots.
 */
object Scheduler {
    private const val PERIODIC = "sync"
    private const val TRIGGER = "sync-trigger"
    private const val NOW = "sync-now"
    const val KEY_TRIGGER = "trigger"

    /** Matches the scheduled work to the settings: on, signed in, with an address. */
    fun apply(context: Context) {
        val s = Settings(context)
        val wm = WorkManager.getInstance(context)
        if (!s.enabled || !s.signedIn || s.address.isBlank()) {
            wm.cancelUniqueWork(PERIODIC)
            wm.cancelUniqueWork(TRIGGER)
            return
        }
        val periodic = PeriodicWorkRequestBuilder<SyncWorker>(Duration.ofMinutes(15))
            .setConstraints(network(s))
            .build()
        wm.enqueueUniquePeriodicWork(PERIODIC, ExistingPeriodicWorkPolicy.UPDATE, periodic)
        armTrigger(context, ExistingWorkPolicy.REPLACE)
    }

    /**
     * A content-URI trigger fires once, so the run it starts arms the next
     * one: appended behind itself, since replacing would cancel it.
     */
    fun armTrigger(context: Context, policy: ExistingWorkPolicy = ExistingWorkPolicy.APPEND_OR_REPLACE) {
        val s = Settings(context)
        val constraints = Constraints.Builder()
            .setRequiredNetworkType(if (s.wifiOnly) NetworkType.UNMETERED else NetworkType.CONNECTED)
            .addContentUriTrigger(MediaStore.Images.Media.EXTERNAL_CONTENT_URI, true)
            .addContentUriTrigger(MediaStore.Video.Media.EXTERNAL_CONTENT_URI, true)
            // A burst of photos is one run, not one each.
            .setTriggerContentUpdateDelay(Duration.ofSeconds(30))
            .setTriggerContentMaxDelay(Duration.ofMinutes(2))
            .build()
        val req = OneTimeWorkRequestBuilder<SyncWorker>()
            .setConstraints(constraints)
            .setInputData(workDataOf(KEY_TRIGGER to true))
            .build()
        WorkManager.getInstance(context).enqueueUniqueWork(TRIGGER, policy, req)
    }

    /** The reader pressed Sync now: any network, since they are looking. */
    fun now(context: Context) {
        val req = OneTimeWorkRequestBuilder<SyncWorker>()
            .setConstraints(Constraints.Builder().setRequiredNetworkType(NetworkType.CONNECTED).build())
            .build()
        WorkManager.getInstance(context).enqueueUniqueWork(NOW, ExistingWorkPolicy.KEEP, req)
    }

    private fun network(s: Settings) = Constraints.Builder()
        .setRequiredNetworkType(if (s.wifiOnly) NetworkType.UNMETERED else NetworkType.CONNECTED)
        .build()
}
