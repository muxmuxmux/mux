package io.most.app

import android.app.KeyguardManager
import android.app.role.RoleManager
import android.content.Context
import android.content.Intent
import android.os.Bundle
import android.service.voice.VoiceInteractionService
import android.service.voice.VoiceInteractionSession
import android.service.voice.VoiceInteractionSessionService
import android.speech.RecognitionService
import android.speech.SpeechRecognizer
import io.most.shared.SystemVoiceRequest
import java.lang.ref.WeakReference
import java.util.UUID

private val PrivateAssistContext = VoiceInteractionSession.SHOW_WITH_ASSIST or VoiceInteractionSession.SHOW_WITH_SCREENSHOT

/** This lightweight system-bound process does not open Mux, its providers, or the microphone. */
class MuxVoiceInteractionService : VoiceInteractionService() {
    override fun onReady() {
        super.onReady()
        setDisabledShowContext(PrivateAssistContext)
    }
}

/** Sessions run with the existing app-side Core. */
class MuxVoiceSessionService : VoiceInteractionSessionService() {
    override fun onNewSession(args: Bundle?): VoiceInteractionSession = MuxVoiceSession(this)
}

internal class MuxVoiceSession(context: Context) : VoiceInteractionSession(context) {
    private var surface: SystemVoiceOverlayActivity? = null
    private var launched = false

    override fun onPrepareShow(args: Bundle?, showFlags: Int) {
        setDisabledShowContext(PrivateAssistContext)
        setUiEnabled(false)
    }

    override fun onShow(args: Bundle?, showFlags: Int) {
        super.onShow(args, showFlags)
        if (launched) return
        if (!SystemVoiceAssistant.isAvailable(context)) {
            finish()
            return
        }
        launched = true
        try {
            // Android puts this translucent activity in its assistant layer above the source app.
            // It owns the standard Android lifecycle and activity results used by Floating Mux AI.
            startAssistantActivity(SystemVoiceAssistant.issue(context, this))
        } catch (_: RuntimeException) {
            SystemVoiceAssistant.revoke(this)
            finish()
        }
    }

    fun attach(activity: SystemVoiceOverlayActivity) {
        surface = activity
    }

    fun closed(activity: SystemVoiceOverlayActivity) {
        if (surface !== activity) return
        surface = null
        launched = false
        SystemVoiceAssistant.revoke(this)
        finish()
    }

    override fun onHide() {
        closeSurface()
        super.onHide()
    }

    override fun onDestroy() {
        closeSurface()
        super.onDestroy()
    }

    private fun closeSurface() {
        SystemVoiceAssistant.revoke(this)
        val activity = surface
        surface = null
        launched = false
        activity?.finish()
    }
}

/** Kept private for Android's recognition-service metadata. Mux Talk records in the session UI. */
class MuxAssistRecognitionService : RecognitionService() {
    override fun onStartListening(recognizerIntent: Intent?, listener: Callback) {
        listener.error(SpeechRecognizer.ERROR_CLIENT)
    }
    override fun onStopListening(listener: Callback) = Unit
    override fun onCancel(listener: Callback) = Unit
}

internal object SystemVoiceAssistant {
    private const val EXTRA_TICKET = "assistant_ticket"
    private data class Pending(val ticket: String, val request: SystemVoiceRequest, val owner: MuxVoiceSession)
    private var pending: Pending? = null
    private var topMuxActivity: WeakReference<MainActivity>? = null

    fun muxTopActivityChanged(activity: MainActivity, top: Boolean) {
        if (top) topMuxActivity = WeakReference(activity)
        else if (topMuxActivity?.get() === activity) topMuxActivity = null
    }

    fun holdsRole(context: Context): Boolean =
        context.getSystemService(RoleManager::class.java)?.isRoleHeld(RoleManager.ROLE_ASSISTANT) == true

    fun isAvailable(context: Context): Boolean = holdsRole(context) &&
        context.getSystemService(KeyguardManager::class.java)?.isKeyguardLocked == false

    fun issue(context: Context, owner: MuxVoiceSession): Intent {
        val ticket = UUID.randomUUID().toString()
        val request = if (topMuxActivity?.get() != null) SystemVoiceRequest.fromVisibleMuxChat() else SystemVoiceRequest()
        pending = Pending(ticket, request, owner)
        return Intent(context, SystemVoiceOverlayActivity::class.java).putExtra(EXTRA_TICKET, ticket)
    }

    fun claim(activity: SystemVoiceOverlayActivity, intent: Intent): Pair<SystemVoiceRequest, MuxVoiceSession>? {
        val offer = pending ?: return null
        if (offer.ticket != intent.getStringExtra(EXTRA_TICKET)) return null
        pending = null
        if (!offer.request.isFresh || !isAvailable(activity)) return null
        offer.owner.attach(activity)
        return offer.request to offer.owner
    }

    fun revoke(owner: MuxVoiceSession) {
        if (pending?.owner === owner) pending = null
    }
}
