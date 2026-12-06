package org.memries.sync.ui

import android.Manifest
import android.content.Intent
import android.os.Build
import android.os.Bundle
import android.text.format.DateUtils
import android.webkit.CookieManager
import androidx.activity.ComponentActivity
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawingPadding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Button
import androidx.compose.material3.Checkbox
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Surface
import androidx.compose.material3.Switch
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.darkColorScheme
import androidx.compose.material3.lightColorScheme
import androidx.compose.foundation.isSystemInDarkTheme
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import org.memries.sync.R
import org.memries.sync.data.Settings
import org.memries.sync.data.SyncDatabase
import org.memries.sync.sync.Bucket
import org.memries.sync.sync.LastRun
import org.memries.sync.sync.MediaStoreSource
import org.memries.sync.sync.Scheduler
import org.memries.sync.sync.SyncState
import androidx.compose.runtime.rememberCoroutineScope

class MainActivity : ComponentActivity() {
    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        enableEdgeToEdge()
        setContent {
            MaterialTheme(colorScheme = if (isSystemInDarkTheme()) darkColorScheme() else lightColorScheme()) {
                Surface(Modifier.fillMaxSize()) { SettingsScreen() }
            }
        }
    }
}

/** The settings as one read, taken again whenever any of them changes. */
private class Snapshot(s: Settings) {
    val signedIn = s.signedIn
    val enabled = s.enabled
    val buckets = s.buckets
    val wifiOnly = s.wifiOnly
    val history = s.history
    val lastRun = s.lastRun
}

/** The permissions sync needs: the media itself, its location tags, and a notification. */
private fun mediaPermissions(): Array<String> = buildList {
    if (Build.VERSION.SDK_INT >= 33) {
        add(Manifest.permission.READ_MEDIA_IMAGES)
        add(Manifest.permission.READ_MEDIA_VIDEO)
        add(Manifest.permission.POST_NOTIFICATIONS)
        if (Build.VERSION.SDK_INT >= 34) add(Manifest.permission.READ_MEDIA_VISUAL_USER_SELECTED)
    } else {
        add(Manifest.permission.READ_EXTERNAL_STORAGE)
    }
    add(Manifest.permission.ACCESS_MEDIA_LOCATION)
}.toTypedArray()

@Composable
private fun SettingsScreen() {
    val context = LocalContext.current
    val settings = remember { Settings(context) }
    val dao = remember { SyncDatabase.get(context).media() }
    val media = remember { MediaStoreSource(context) }
    val scope = rememberCoroutineScope()

    // Re-read the preferences whenever one changes, worker included.
    var version by remember { mutableIntStateOf(0) }
    LaunchedEffect(Unit) { settings.changes().collect { version++ } }
    val counts by dao.counts().collectAsState(initial = emptyList())
    val failures by dao.failures().collectAsState(initial = emptyList())
    var buckets by remember { mutableStateOf<List<Bucket>>(emptyList()) }
    var address by remember { mutableStateOf(settings.address) }

    fun loadBuckets() = scope.launch { buckets = withContext(Dispatchers.IO) { runCatching { media.buckets() }.getOrDefault(emptyList()) } }
    LaunchedEffect(Unit) { loadBuckets() }

    val permissions = rememberLauncherForActivityResult(ActivityResultContracts.RequestMultiplePermissions()) { granted ->
        if (granted.filterKeys { it != Manifest.permission.POST_NOTIFICATIONS }.values.any { it }) {
            if (settings.since == 0L) settings.since = System.currentTimeMillis() / 1000
            settings.enabled = true
            Scheduler.apply(context)
            loadBuckets()
        }
    }
    val signIn = rememberLauncherForActivityResult(ActivityResultContracts.StartActivityForResult()) { version++ }

    val now = remember(version) { Snapshot(settings) }
    val signedIn = now.signedIn
    val enabled = now.enabled
    val chosen = now.buckets

    Column(
        Modifier.safeDrawingPadding().padding(16.dp).verticalScroll(rememberScrollState()),
        verticalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        Text(stringResource(R.string.app_name), style = MaterialTheme.typography.headlineSmall)

        // The server
        OutlinedTextField(
            value = address,
            onValueChange = { address = it },
            label = { Text(stringResource(R.string.address)) },
            placeholder = { Text("http://photos.home") },
            singleLine = true,
            enabled = !signedIn,
            keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Uri),
            modifier = Modifier.fillMaxWidth(),
        )
        if (address.trim().startsWith("http://")) {
            Text(stringResource(R.string.cleartext_warning), color = MaterialTheme.colorScheme.error, style = MaterialTheme.typography.bodySmall)
        }
        if (signedIn) {
            Row(verticalAlignment = Alignment.CenterVertically) {
                Text(stringResource(R.string.signed_in), Modifier.weight(1f))
                TextButton(onClick = {
                    settings.cookie = null
                    CookieManager.getInstance().removeAllCookies(null)
                    Scheduler.apply(context)
                }) { Text(stringResource(R.string.sign_out)) }
            }
        } else {
            Button(
                enabled = address.trim().matches(Regex("^https?://.+")),
                onClick = {
                    settings.address = address
                    address = settings.address
                    signIn.launch(Intent(context, SignInActivity::class.java))
                },
            ) { Text(stringResource(R.string.sign_in)) }
        }

        HorizontalDivider()

        // Sync
        Row(verticalAlignment = Alignment.CenterVertically) {
            Column(Modifier.weight(1f)) {
                Text(stringResource(R.string.sync), style = MaterialTheme.typography.titleMedium)
                Text(stringResource(R.string.sync_explain), style = MaterialTheme.typography.bodySmall)
            }
            Switch(
                checked = enabled,
                enabled = signedIn,
                onCheckedChange = { on ->
                    if (on) {
                        permissions.launch(mediaPermissions())
                    } else {
                        settings.enabled = false
                        Scheduler.apply(context)
                    }
                },
            )
        }
        Row(verticalAlignment = Alignment.CenterVertically) {
            Text(stringResource(R.string.wifi_only), Modifier.weight(1f))
            Switch(checked = now.wifiOnly, onCheckedChange = {
                settings.wifiOnly = it
                Scheduler.apply(context)
            })
        }

        Text(stringResource(R.string.folders), style = MaterialTheme.typography.titleMedium)
        if (buckets.isEmpty()) {
            Text(stringResource(R.string.folders_none), style = MaterialTheme.typography.bodySmall)
        }
        for (b in buckets) {
            // Nothing chosen means the Camera folder (ADR 0034).
            val on = if (chosen.isEmpty()) b.path == MediaStoreSource.CAMERA_PATH else b.id in chosen
            Row(verticalAlignment = Alignment.CenterVertically) {
                Checkbox(checked = on, onCheckedChange = { checked ->
                    val current = if (chosen.isEmpty()) {
                        buckets.filter { it.path == MediaStoreSource.CAMERA_PATH }.map { it.id }.toSet()
                    } else {
                        chosen
                    }
                    settings.buckets = if (checked) current + b.id else current - b.id
                })
                Text("${b.name} (${b.count})")
            }
        }

        HorizontalDivider()

        // Status
        val n = counts.associate { it.state to it.n }
        Text(
            stringResource(
                R.string.status_counts,
                n[SyncState.DONE.name] ?: 0, n[SyncState.NEW.name] ?: 0, n[SyncState.FAILED.name] ?: 0,
            ),
        )
        LastRun.decode(now.lastRun)?.let { run ->
            val ago = DateUtils.getRelativeTimeSpanString(run.at).toString()
            Text(
                if (run.error != null) {
                    stringResource(R.string.last_run_error, ago, run.error)
                } else {
                    stringResource(R.string.last_run, ago, run.sent, run.alreadyThere)
                },
                style = MaterialTheme.typography.bodySmall,
            )
        }
        Row {
            Button(enabled = enabled && signedIn, onClick = { Scheduler.now(context) }) { Text(stringResource(R.string.sync_now)) }
            Spacer(Modifier.width(8.dp))
            if ((n[SyncState.FAILED.name] ?: 0) > 0) {
                OutlinedButton(onClick = {
                    scope.launch { dao.retryFailed(); Scheduler.now(context) }
                }) { Text(stringResource(R.string.retry_failed)) }
            }
        }
        for (f in failures.take(10)) {
            Text("${f.name}: ${f.error.orEmpty()}", style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.error)
        }

        HorizontalDivider()

        // History, once
        Text(stringResource(R.string.history), style = MaterialTheme.typography.titleMedium)
        Text(stringResource(R.string.history_explain), style = MaterialTheme.typography.bodySmall)
        OutlinedButton(
            enabled = enabled && signedIn && !now.history,
            onClick = {
                settings.history = true
                Scheduler.now(context)
            },
        ) { Text(stringResource(if (now.history) R.string.history_queued else R.string.history_send)) }
    }
}
