package io.most.app

import android.app.Activity
import android.app.KeyguardManager
import android.app.role.RoleManager
import android.content.Context
import android.content.Intent
import android.os.Bundle
import io.most.shared.NavRequest
import java.util.UUID

/** Android supplies the gesture. Only this protected entry can hand off an automatic capture. */
class SystemVoiceAssistantActivity : Activity() {
    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        if (savedInstanceState == null && intent.action == Intent.ACTION_ASSIST &&
            SystemVoiceAssistant.isAvailable(this) && AndroidCore.hasStore(this)) {
            SystemVoiceAssistant.open(this)
        }
        finish()
    }
}

internal object SystemVoiceAssistant {
    const val ACTION_OPEN = "io.most.app.action.SYSTEM_VOICE_ASSISTANT"
    private const val EXTRA_TICKET = "assistant_ticket"
    private var pending: Pair<String, NavRequest.SystemVoice>? = null

    fun holdsRole(context: Context): Boolean =
        context.getSystemService(RoleManager::class.java)?.isRoleHeld(RoleManager.ROLE_ASSISTANT) == true

    fun isAvailable(context: Context): Boolean = holdsRole(context) &&
        context.getSystemService(KeyguardManager::class.java)?.isKeyguardLocked == false

    fun open(activity: Activity) {
        val ticket = UUID.randomUUID().toString()
        pending = ticket to NavRequest.SystemVoice()
        // Build a fresh intent. Android's assist extras (including the other app's data) stay out
        // of the active profile and are never included in the Mux AI request.
        activity.startActivity(Intent(activity, MainActivity::class.java).setAction(ACTION_OPEN)
            .putExtra(EXTRA_TICKET, ticket))
    }

    fun consume(context: Context, intent: Intent): NavRequest.SystemVoice? {
        val (ticket, request) = pending ?: return null
        if (intent.getStringExtra(EXTRA_TICKET) != ticket) return null
        pending = null
        return request.takeIf { it.isFresh && isAvailable(context) }
    }
}
