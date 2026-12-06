package org.memries.sync.sync

import android.content.Context
import android.content.pm.ServiceInfo
import androidx.work.CoroutineWorker
import androidx.work.ForegroundInfo
import androidx.work.WorkerParameters
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.Json
import org.memries.sync.Notifications
import org.memries.sync.R
import org.memries.sync.api.MemriesClient
import org.memries.sync.api.SessionExpired
import org.memries.sync.data.RoomSyncStore
import org.memries.sync.data.Settings
import org.memries.sync.data.SyncDatabase
import java.io.IOException

/** What the last run did, for the settings screen. */
@Serializable
data class LastRun(
    val at: Long,
    val sent: Int = 0,
    val alreadyThere: Int = 0,
    val failed: Int = 0,
    val left: Int = 0,
    val error: String? = null,
) {
    fun encode(): String = Json.encodeToString(this)

    companion object {
        fun decode(s: String): LastRun? = runCatching { Json.decodeFromString<LastRun>(s) }.getOrNull()
    }
}

/**
 * One sync run in the background. Runs never overlap: the periodic run, the
 * MediaStore trigger and Sync now share one lock, so a file is never sent by
 * two at once.
 */
class SyncWorker(context: Context, params: WorkerParameters) : CoroutineWorker(context, params) {
    private val settings = Settings(context)
    private var lastNotified = 0L

    override suspend fun doWork(): Result = lock.withLock {
        try {
            sync()
        } finally {
            if (inputData.getBoolean(Scheduler.KEY_TRIGGER, false) && settings.enabled && settings.signedIn) {
                Scheduler.armTrigger(applicationContext)
            }
        }
    }

    private suspend fun sync(): Result {
        if (!settings.enabled || !settings.signedIn || settings.address.isBlank()) return Result.success()
        val client = MemriesClient(settings.address, { settings.cookie })
        val media = MediaStoreSource(applicationContext)
        val engine = SyncEngine(
            source = media,
            store = RoomSyncStore(SyncDatabase.get(applicationContext).media()),
            hasher = media,
            library = client,
            uploader = Uploader(client, media),
        )
        val history = settings.history
        return try {
            val summary = engine.run(settings.buckets, if (history) null else settings.since) { p ->
                notify(p)
            }
            if (history) settings.history = false
            settings.lastRun = LastRun(System.currentTimeMillis(), summary.sent, summary.alreadyThere, summary.failed, summary.left).encode()
            Result.success()
        } catch (_: SessionExpired) {
            // Nothing is retried with a stale cookie: the reader signs in again.
            settings.cookie = null
            Scheduler.apply(applicationContext)
            Notifications.signInAgain(applicationContext)
            settings.lastRun = LastRun(System.currentTimeMillis(), error = applicationContext.getString(R.string.signed_out_title)).encode()
            Result.success()
        } catch (e: IOException) {
            // The box is restarting, full, or out of reach: the record keeps
            // where this got to, and the next run carries on.
            settings.lastRun = LastRun(System.currentTimeMillis(), error = e.message ?: e.javaClass.simpleName).encode()
            Result.retry()
        }
    }

    /**
     * Long uploads run as a foreground worker, which Android requires for
     * work it would otherwise stop. If Android will not allow it from the
     * background, the run goes on regardless; one cut short resumes.
     */
    private suspend fun notify(p: Progress) {
        val now = System.currentTimeMillis()
        if (now - lastNotified < 1000 && p.sent != p.size) return
        lastNotified = now
        val ctx = applicationContext
        val n = Notifications.progress(
            ctx,
            ctx.getString(R.string.progress_title, p.index, p.total),
            p.name, p.sent, p.size,
        )
        runCatching {
            setForeground(ForegroundInfo(Notifications.PROGRESS_ID, n, ServiceInfo.FOREGROUND_SERVICE_TYPE_DATA_SYNC))
        }
    }

    override suspend fun getForegroundInfo(): ForegroundInfo = ForegroundInfo(
        Notifications.PROGRESS_ID,
        Notifications.progress(applicationContext, applicationContext.getString(R.string.progress_starting), "", 0, 0),
        ServiceInfo.FOREGROUND_SERVICE_TYPE_DATA_SYNC,
    )

    private companion object {
        val lock = Mutex()
    }
}
