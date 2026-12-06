package org.memries.sync.data

import android.content.Context
import android.content.SharedPreferences
import androidx.core.content.edit
import kotlinx.coroutines.channels.awaitClose
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.callbackFlow

/**
 * What the reader chose, and the session cookie the sign-in WebView received.
 * App-private preferences: the cookie is the reader's Memries session and
 * nothing else on the phone can read it.
 */
class Settings(context: Context) {
    private val prefs: SharedPreferences =
        context.applicationContext.getSharedPreferences("settings", Context.MODE_PRIVATE)

    /** The browser's address for Memries, e.g. http://photos.home. */
    var address: String
        get() = prefs.getString(ADDRESS, "").orEmpty()
        set(v) = prefs.edit { putString(ADDRESS, v.trim().trimEnd('/')) }

    /** The Cookie header for [address]; null when signed out or expired. */
    var cookie: String?
        get() = prefs.getString(COOKIE, null)
        set(v) = prefs.edit { putString(COOKIE, v) }

    val signedIn: Boolean get() = !cookie.isNullOrBlank()

    var enabled: Boolean
        get() = prefs.getBoolean(ENABLED, false)
        set(v) = prefs.edit { putBoolean(ENABLED, v) }

    /**
     * Epoch seconds sync was first switched on: only media MediaStore added
     * from then is sent unless the reader asks for the history (ADR 0034).
     */
    var since: Long
        get() = prefs.getLong(SINCE, 0)
        set(v) = prefs.edit { putLong(SINCE, v) }

    /** MediaStore bucket ids to sync; empty means the Camera folder. */
    var buckets: Set<String>
        get() = prefs.getStringSet(BUCKETS, emptySet()).orEmpty()
        set(v) = prefs.edit { putStringSet(BUCKETS, v) }

    var wifiOnly: Boolean
        get() = prefs.getBoolean(WIFI_ONLY, true)
        set(v) = prefs.edit { putBoolean(WIFI_ONLY, v) }

    /** The reader asked, once, for everything already on the phone. */
    var history: Boolean
        get() = prefs.getBoolean(HISTORY, false)
        set(v) = prefs.edit { putBoolean(HISTORY, v) }

    var lastRun: String
        get() = prefs.getString(LAST_RUN, "").orEmpty()
        set(v) = prefs.edit { putString(LAST_RUN, v) }

    /** Emits on every change, for the settings screen. */
    fun changes(): Flow<Unit> = callbackFlow {
        val l = SharedPreferences.OnSharedPreferenceChangeListener { _, _ -> trySend(Unit) }
        prefs.registerOnSharedPreferenceChangeListener(l)
        trySend(Unit)
        awaitClose { prefs.unregisterOnSharedPreferenceChangeListener(l) }
    }

    private companion object {
        const val ADDRESS = "address"
        const val COOKIE = "cookie"
        const val ENABLED = "enabled"
        const val SINCE = "since"
        const val BUCKETS = "buckets"
        const val WIFI_ONLY = "wifi_only"
        const val HISTORY = "history"
        const val LAST_RUN = "last_run"
    }
}
