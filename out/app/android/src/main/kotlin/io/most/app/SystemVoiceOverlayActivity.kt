package io.most.app

import android.Manifest
import android.content.Intent
import android.content.pm.PackageManager
import android.os.Bundle
import androidx.activity.ComponentActivity
import androidx.activity.addCallback
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.lifecycle.lifecycleScope
import io.most.shared.AppNavigation
import io.most.shared.NavRequest
import io.most.shared.SystemFloatingMuxAI
import io.most.shared.SystemVoiceRequest
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

/** Compatibility for Android installations still dispatching to the previous assistant component. */
class SystemVoiceAssistantActivity : SystemVoiceOverlayActivity() {
    override fun acceptShortcut(intent: Intent): SystemVoiceRequest? =
        if (intent.action == Intent.ACTION_ASSIST && SystemVoiceAssistant.isAvailable(this)) SystemVoiceRequest() else null
}

/** This task has only the translucent assistant surface. Routine gestures never open MainActivity. */
open class SystemVoiceOverlayActivity : ComponentActivity() {
    private val foreground = MutableStateFlow(false)
    private var owner: MuxVoiceSession? = null
    private var coreReady by mutableStateOf(false)
    private var startupError by mutableStateOf<String?>(null)
    private var pendingMicrophone: CompletableDeferred<Boolean>? = null
    private val microphone = registerForActivityResult(ActivityResultContracts.RequestPermission()) { granted ->
        val waiting = pendingMicrophone
        pendingMicrophone = null
        waiting?.complete(granted && SystemVoiceAssistant.isAvailable(this))
    }

    protected open fun acceptShortcut(intent: Intent): SystemVoiceRequest? {
        val accepted = SystemVoiceAssistant.claim(this, intent) ?: return null
        owner = accepted.second
        return accepted.first
    }

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        val request = if (savedInstanceState == null) acceptShortcut(intent) else null
        // The protected legacy dispatcher can supply context. Never inspect or retain its extras.
        setIntent(Intent())
        if (request == null) {
            finish()
            return
        }
        onBackPressedDispatcher.addCallback(this) { dismiss() }
        enableEdgeToEdge()
        setContent {
            SystemFloatingMuxAI(AndroidCore, coreReady, startupError, request, foreground,
                requestMicrophone = ::requestMicrophone,
                onDismiss = { window.decorView.post { dismiss() } },
                onNavigate = ::openMuxPage)
        }
        lifecycleScope.launch {
            try {
                withContext(Dispatchers.IO) { AndroidCore.ensureStarted(applicationContext) }
                coreReady = true
            } catch (error: CancellationException) {
                throw error
            } catch (_: Exception) {
                startupError = "Open Mux to finish setup before using the assistant."
            }
        }
    }

    override fun onNewIntent(intent: Intent) {
        super.onNewIntent(intent)
        setIntent(Intent())
    }

    override fun onResume() {
        super.onResume()
        if (SystemVoiceAssistant.isAvailable(this)) foreground.value = true else dismiss()
    }

    override fun onPause() {
        foreground.value = false
        super.onPause()
    }

    override fun onDestroy() {
        foreground.value = false
        pendingMicrophone?.cancel()
        pendingMicrophone = null
        closeSession()
        super.onDestroy()
    }

    private fun dismiss() {
        foreground.value = false
        closeSession()
        finish()
    }

    private fun closeSession() {
        // Release the Android session before the window's exit transition completes.
        val session = owner
        owner = null
        session?.closed(this)
    }

    private suspend fun requestMicrophone(): Boolean {
        if (!foreground.value || !SystemVoiceAssistant.isAvailable(this)) return false
        if (checkSelfPermission(Manifest.permission.RECORD_AUDIO) == PackageManager.PERMISSION_GRANTED) return true
        if (pendingMicrophone != null) return false
        val waiting = CompletableDeferred<Boolean>()
        pendingMicrophone = waiting
        try {
            microphone.launch(Manifest.permission.RECORD_AUDIO)
            return waiting.await()
        } catch (_: IllegalStateException) {
            pendingMicrophone = null
            return false
        }
    }

    /** Called only by explicit actions in the assistant, such as Choose a Mux AI provider. */
    private fun openMuxPage(destination: NavRequest) {
        AppNavigation.request(destination)
        startActivity(Intent(this, MainActivity::class.java).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK))
        dismiss()
    }
}
