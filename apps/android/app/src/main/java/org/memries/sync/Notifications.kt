package org.memries.sync

import android.Manifest
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.content.Context
import android.content.Intent
import android.content.pm.PackageManager
import androidx.core.app.NotificationCompat
import androidx.core.app.NotificationManagerCompat
import androidx.core.content.ContextCompat
import org.memries.sync.ui.MainActivity

object Notifications {
    const val SYNC_CHANNEL = "sync"
    const val ACCOUNT_CHANNEL = "account"
    const val PROGRESS_ID = 1
    private const val SIGN_IN_ID = 2

    fun createChannels(context: Context) {
        val nm = context.getSystemService(NotificationManager::class.java)
        nm.createNotificationChannel(
            NotificationChannel(SYNC_CHANNEL, context.getString(R.string.channel_sync), NotificationManager.IMPORTANCE_LOW),
        )
        nm.createNotificationChannel(
            NotificationChannel(ACCOUNT_CHANNEL, context.getString(R.string.channel_account), NotificationManager.IMPORTANCE_DEFAULT),
        )
    }

    fun progress(context: Context, title: String, text: String, sent: Long, size: Long) =
        NotificationCompat.Builder(context, SYNC_CHANNEL)
            .setSmallIcon(R.drawable.ic_sync)
            .setContentTitle(title)
            .setContentText(text)
            .setOngoing(true)
            .setOnlyAlertOnce(true)
            .setSilent(true)
            .setContentIntent(openApp(context))
            .apply {
                if (size > 0) {
                    setProgress(1000, (sent * 1000 / size).toInt(), false)
                } else {
                    setProgress(0, 0, true)
                }
            }
            .build()

    /** The session ended: sync has stopped until the reader signs in again (ADR 0034). */
    fun signInAgain(context: Context) {
        if (ContextCompat.checkSelfPermission(context, Manifest.permission.POST_NOTIFICATIONS) != PackageManager.PERMISSION_GRANTED &&
            android.os.Build.VERSION.SDK_INT >= 33
        ) {
            return
        }
        val n = NotificationCompat.Builder(context, ACCOUNT_CHANNEL)
            .setSmallIcon(R.drawable.ic_sync)
            .setContentTitle(context.getString(R.string.signed_out_title))
            .setContentText(context.getString(R.string.signed_out_text))
            .setAutoCancel(true)
            .setContentIntent(openApp(context))
            .build()
        NotificationManagerCompat.from(context).notify(SIGN_IN_ID, n)
    }

    fun clearSignIn(context: Context) = NotificationManagerCompat.from(context).cancel(SIGN_IN_ID)

    private fun openApp(context: Context): PendingIntent = PendingIntent.getActivity(
        context, 0,
        Intent(context, MainActivity::class.java).addFlags(Intent.FLAG_ACTIVITY_SINGLE_TOP),
        PendingIntent.FLAG_IMMUTABLE,
    )
}
