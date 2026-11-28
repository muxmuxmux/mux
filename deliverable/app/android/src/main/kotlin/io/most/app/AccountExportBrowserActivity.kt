package io.most.app

import android.annotation.SuppressLint
import android.content.Context
import android.content.Intent
import android.net.Uri
import android.os.Bundle
import android.view.ViewGroup
import android.webkit.WebResourceRequest
import android.webkit.WebSettings
import android.webkit.WebView
import android.webkit.WebViewClient
import androidx.activity.ComponentActivity
import androidx.activity.OnBackPressedCallback
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.ime
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawingPadding
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.unit.dp
import androidx.compose.ui.viewinterop.AndroidView
import io.most.shared.AccountExportGuide
import io.most.shared.MostJson
import io.most.shared.MostTheme
import io.most.shared.PageSnapshot
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonPrimitive

/** An account's setup page. Each assisted click follows the user's review of the visible profile. */
class AccountExportBrowserActivity : ComponentActivity() {
    companion object {
        private const val GUIDE = "guide"
        private const val ACCOUNT_NAME = "account_name"

        fun open(context: Context, guide: AccountExportGuide, accountName: String) {
            context.startActivity(Intent(context, AccountExportBrowserActivity::class.java)
                .putExtra(GUIDE, guide.name).putExtra(ACCOUNT_NAME, accountName))
        }
    }

    private lateinit var web: WebView
    private var notice by mutableStateOf<String?>(null)
    private var applying by mutableStateOf(false)

    @SuppressLint("SetJavaScriptEnabled")
    override fun onCreate(savedInstanceState: Bundle?) {
        enableEdgeToEdge()
        super.onCreate(savedInstanceState)
        val guide = AccountExportGuide.entries.firstOrNull { it.name == intent.getStringExtra(GUIDE) }
        if (guide == null) {
            finish()
            return
        }
        val accountName = intent.getStringExtra(ACCOUNT_NAME).orEmpty()
        val policy = exportPolicy(guide)
        web = WebView(this).apply {
            settings.javaScriptEnabled = true
            settings.domStorageEnabled = true
            settings.allowContentAccess = false
            settings.allowFileAccess = false
            settings.mixedContentMode = WebSettings.MIXED_CONTENT_NEVER_ALLOW
            if (guide == AccountExportGuide.LinkedIn) {
                settings.userAgentString = settings.userAgentString.replaceFirst(Regex("\\([^)]*\\)"), "(X11; Linux x86_64)")
                    .replace(" Mobile ", " ").replace(" Version/4.0", "")
                settings.useWideViewPort = true
                settings.loadWithOverviewMode = true
            }
            webViewClient = object : WebViewClient() {
                override fun shouldOverrideUrlLoading(view: WebView, request: WebResourceRequest): Boolean =
                    if (request.isForMainFrame && !policy.allows(request.url.toString())) {
                        notice = "Continue in your browser if the provider needs another page."
                        true
                    } else false

                override fun onPageStarted(view: WebView, url: String, favicon: android.graphics.Bitmap?) {
                    if (!policy.allows(url)) {
                        view.stopLoading()
                        notice = "Continue in your browser if the provider needs another page."
                    }
                }
            }
            setDownloadListener { _, _, _, _, _ ->
                notice = "Open the provider in your browser to download the archive, then choose it in Mux."
            }
            loadUrl(guide.url)
        }
        onBackPressedDispatcher.addCallback(this, object : OnBackPressedCallback(true) {
            override fun handleOnBackPressed() {
                if (web.canGoBack()) web.goBack() else finish()
            }
        })
        setContent {
            MostTheme {
                Surface(Modifier.fillMaxSize()) {
                    Column(Modifier.safeDrawingPadding().imePadding()) {
                        Row(Modifier.fillMaxWidth().padding(start = 16.dp), verticalAlignment = Alignment.CenterVertically) {
                            Text("${guide.provider} export", Modifier.weight(1f), style = MaterialTheme.typography.titleMedium)
                            TextButton(onClick = ::finish) { Text("Close") }
                        }
                        if (WindowInsets.ime.getBottom(LocalDensity.current) == 0) {
                            Text(if (accountName.isBlank()) "Sign in and verify the intended account."
                                else "Sign in and verify $accountName before applying an option.",
                                Modifier.padding(horizontal = 16.dp), style = MaterialTheme.typography.bodyMedium)
                            Text(guide.instructions, Modifier.padding(horizontal = 16.dp, vertical = 4.dp),
                                style = MaterialTheme.typography.bodySmall)
                            FlowRow(Modifier.padding(horizontal = 8.dp)) {
                                TextButton(enabled = !applying, onClick = { applyOption(guide, accountName, policy) }) {
                                    Text("Apply suggested option")
                                }
                                TextButton(onClick = { openInBrowser(guide) }) { Text("Open in browser") }
                            }
                            notice?.let {
                                Text(it, Modifier.padding(start = 16.dp, end = 16.dp, bottom = 4.dp),
                                    style = MaterialTheme.typography.bodySmall)
                            }
                        }
                        AndroidView(factory = { web }, modifier = Modifier.weight(1f).fillMaxWidth())
                    }
                }
            }
        }
    }

    private fun applyOption(guide: AccountExportGuide, accountName: String, policy: ExportBrowserPolicy) {
        if (applying || isFinishing) return
        if (!policy.acceptsSetup(web.url.orEmpty())) {
            notice = "After signing in, open the export form on the provider page."
            return
        }
        notice = null
        applying = true
        web.evaluateJavascript(ExportBrowser.snapshotScript(policy), snapshot@{ raw ->
            if (isFinishing || isDestroyed) return@snapshot
            val page = runCatching {
                val text = (Json.parseToJsonElement(raw) as JsonPrimitive).content
                MostJson.decodeFromString(PageSnapshot.serializer(), text)
            }.getOrNull()
            val option = page?.let { accountExportOption(guide, accountName, it) }
            if (page == null || option == null) {
                notice = "Continue on the provider page. Mux couldn’t verify an option to apply here."
                applying = false
                return@snapshot
            }
            val click = ExportBrowser.clickScript(policy, page, option.control, option.requiredLines, allowSubmit = false)
            web.evaluateJavascript(click) { clicked ->
                if (!isFinishing && !isDestroyed) {
                    notice = if (clicked == "true") "Review the option on the provider page and continue there."
                    else "The page changed. Review the options on the provider page."
                    applying = false
                }
            }
        })
    }

    private fun openInBrowser(guide: AccountExportGuide) {
        runCatching { startActivity(Intent(Intent.ACTION_VIEW, Uri.parse(guide.url))) }
            .onFailure { notice = "Couldn’t open the provider in your browser." }
    }

    override fun onDestroy() {
        if (::web.isInitialized) {
            (web.parent as? ViewGroup)?.removeView(web)
            web.destroy()
        }
        super.onDestroy()
    }
}
