package org.memries.sync.ui

import android.annotation.SuppressLint
import androidx.core.net.toUri
import android.os.Bundle
import android.webkit.CookieManager
import android.webkit.WebView
import android.webkit.WebViewClient
import androidx.activity.ComponentActivity
import androidx.activity.OnBackPressedCallback
import androidx.lifecycle.lifecycleScope
import kotlinx.coroutines.Job
import kotlinx.coroutines.launch
import org.memries.sync.Notifications
import org.memries.sync.api.MemriesClient
import org.memries.sync.data.Settings
import org.memries.sync.sync.Scheduler

/**
 * Signing in is the proxy's own page (ADR 0034). The Memries address opens
 * here as in a browser; the web server sends it to tinyauth, the reader signs
 * in with whatever tinyauth asks for, and lands back on Memries. Once
 * /api/me answers with the WebView's cookies, those cookies are the app's
 * session. The app never sees a password or a code.
 */
class SignInActivity : ComponentActivity() {
    private lateinit var web: WebView
    private var probe: Job? = null

    @SuppressLint("SetJavaScriptEnabled")
    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        val settings = Settings(this)
        val address = settings.address
        val host = address.toUri().host
        val cookies = CookieManager.getInstance()
        web = WebView(this)
        cookies.setAcceptCookie(true)
        // An OAuth sign-in passes through the provider's own domain.
        cookies.setAcceptThirdPartyCookies(web, true)
        web.settings.javaScriptEnabled = true
        web.settings.domStorageEnabled = true
        web.webViewClient = object : WebViewClient() {
            override fun onPageFinished(view: WebView, url: String) {
                if (url.toUri().host != host) return
                val cookie = cookies.getCookie(address) ?: return
                probe?.cancel()
                probe = lifecycleScope.launch {
                    val ok = runCatching { MemriesClient(address, { cookie }).me() }.getOrDefault(false)
                    if (!ok) return@launch
                    cookies.flush()
                    settings.cookie = cookie
                    Notifications.clearSignIn(this@SignInActivity)
                    Scheduler.apply(this@SignInActivity)
                    setResult(RESULT_OK)
                    finish()
                }
            }
        }
        onBackPressedDispatcher.addCallback(this, object : OnBackPressedCallback(true) {
            override fun handleOnBackPressed() {
                if (web.canGoBack()) web.goBack() else finish()
            }
        })
        setContentView(web)
        if (savedInstanceState == null) web.loadUrl(address) else web.restoreState(savedInstanceState)
    }

    override fun onSaveInstanceState(outState: Bundle) {
        super.onSaveInstanceState(outState)
        web.saveState(outState)
    }

    override fun onDestroy() {
        web.destroy()
        super.onDestroy()
    }
}
