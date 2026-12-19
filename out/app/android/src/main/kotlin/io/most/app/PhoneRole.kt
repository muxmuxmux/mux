package io.most.app

import android.Manifest
import android.app.role.RoleManager
import android.content.Context
import android.content.Intent
import android.content.pm.PackageManager
import android.net.Uri
import android.os.Bundle
import android.provider.Settings
import android.telecom.PhoneAccountHandle
import android.telecom.TelecomManager
import android.telephony.TelephonyManager
import android.util.Log
import androidx.core.content.ContextCompat
import io.most.shared.PhoneAppHook
import io.most.shared.PhoneRoleState
import io.most.shared.SimChoice
import io.most.shared.SimInfo
import io.most.shared.simChoice
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Job
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.launch

internal data class PhoneRoleSnapshot(val role: PhoneRoleState, val sims: List<SimInfo>)

/** Only the latest foreground read may publish to the shared phone settings. */
internal class PhoneRoleRefresh(
    private val scope: CoroutineScope,
    private val read: suspend () -> PhoneRoleSnapshot,
    private val publish: (PhoneRoleSnapshot) -> Unit,
) {
    private var job: Job? = null

    fun refresh() {
        cancel()
        job = scope.launch {
            val snapshot = read()
            ensureActive()
            publish(snapshot)
        }
    }

    fun cancel() {
        job?.cancel()
        job = null
    }
}

/** mux as the phone app on Android (phone.md "Default phone app"). */
object PhoneRole {
    private const val TAG = "most"

    fun roleManager(context: Context): RoleManager? = context.getSystemService(RoleManager::class.java)

    fun available(context: Context): Boolean =
        context.packageManager.hasSystemFeature(PackageManager.FEATURE_TELEPHONY) &&
            roleManager(context)?.isRoleAvailable(RoleManager.ROLE_DIALER) == true

    fun held(context: Context): Boolean = roleManager(context)?.isRoleHeld(RoleManager.ROLE_DIALER) == true

    /** Android's own confirmation for the role; started only from the user's tap. */
    fun requestIntent(context: Context): Intent? = roleManager(context)?.createRequestRoleIntent(RoleManager.ROLE_DIALER)

    fun defaultAppsIntent(): Intent = Intent(Settings.ACTION_MANAGE_DEFAULT_APPS_SETTINGS)

    fun hasPhonePermission(context: Context) =
        ContextCompat.checkSelfPermission(context, Manifest.permission.READ_PHONE_STATE) == PackageManager.PERMISSION_GRANTED

    fun canPlace(context: Context) =
        ContextCompat.checkSelfPermission(context, Manifest.permission.CALL_PHONE) == PackageManager.PERMISSION_GRANTED

    private fun readRole(context: Context): PhoneRoleState = when {
        !available(context) -> PhoneRoleState.Unavailable
        held(context) -> PhoneRoleState.Held
        else -> PhoneRoleState.NotHeld
    }

    internal fun readSnapshot(context: Context): PhoneRoleSnapshot =
        PhoneRoleSnapshot(readRole(context), readSimAccounts(context).map { it.second })

    internal fun publishSnapshot(snapshot: PhoneRoleSnapshot) {
        PhoneAppHook.role.value = snapshot.role
        PhoneAppHook.sims.value = snapshot.sims
    }

    /** The standalone dialer's synchronous initialization. */
    fun refresh(context: Context) = publishSnapshot(PhoneRoleSnapshot(readRole(context), sims(context)))

    private val handles = mutableMapOf<String, PhoneAccountHandle>()

    /** The call-capable SIMs; empty without the phone permission. */
    fun sims(context: Context): List<SimInfo> =
        readSimAccounts(context).map { (handle, info) ->
            synchronized(handles) { handles[info.id] = handle }
            info
        }

    private fun readSimAccounts(context: Context): List<Pair<PhoneAccountHandle, SimInfo>> {
        if (!hasPhonePermission(context)) return emptyList()
        return runCatching {
            val tm = context.getSystemService(TelecomManager::class.java)
            tm.callCapablePhoneAccounts.mapIndexed { i, h ->
                val acc = tm.getPhoneAccount(h)
                val id = h.id
                h to SimInfo(id, acc?.label?.toString()?.ifBlank { null } ?: "SIM ${i + 1}", acc?.address?.schemeSpecificPart.orEmpty())
            }
        }.getOrElse { emptyList() }
    }

    private fun defaultSim(context: Context): String? = runCatching {
        context.getSystemService(TelecomManager::class.java).getDefaultOutgoingPhoneAccount("tel")?.id
    }.getOrNull()

    /**
     * Whether Android reports [number] as an emergency number. When the check itself fails, the
     * number is treated as one, so nothing of mux's own stands in its way.
     */
    fun isEmergency(context: Context, number: String): Boolean = runCatching {
        context.getSystemService(TelephonyManager::class.java).isEmergencyNumber(number)
    }.getOrDefault(true)

    /**
     * What tapping Call does. Returns the SIMs to ask about when the user must pick; null when the
     * call was handed to Android. An emergency number is placed at once (safety.md "Rules").
     */
    fun place(context: Context, number: String, pickSim: Boolean): List<SimInfo>? {
        val emergency = isEmergency(context, number)
        if (emergency) {
            placeWith(context, number, null, emergency = true)
            return null
        }
        return when (val choice = simChoice(false, sims(context), defaultSim(context), pickSim)) {
            is SimChoice.Ask -> choice.sims
            is SimChoice.Use -> { placeWith(context, number, choice.id, emergency = false); null }
            SimChoice.Android -> { placeWith(context, number, null, emergency = false); null }
        }
    }

    fun placeWith(context: Context, number: String, simId: String?, emergency: Boolean) {
        val uri = Uri.fromParts("tel", number, null)
        if (!canPlace(context)) {
            // Without the call permission the number goes to the phone's built-in dialer, filled in,
            // so an emergency call is never held up by a permission prompt of mux's.
            openSystemDialer(context, number)
            return
        }
        val extras = Bundle()
        if (!emergency && simId != null) synchronized(handles) { handles[simId] }?.let {
            extras.putParcelable(TelecomManager.EXTRA_PHONE_ACCOUNT_HANDLE, it)
        }
        try {
            context.getSystemService(TelecomManager::class.java).placeCall(uri, extras)
        } catch (e: SecurityException) {
            Log.w(TAG, "placeCall refused: ${e.javaClass.simpleName}")
            openSystemDialer(context, number)
        }
    }

    /** The phone's built-in dialer with the number filled in. */
    fun openSystemDialer(context: Context, number: String) {
        val pkg = runCatching { context.getSystemService(TelecomManager::class.java).systemDialerPackage }.getOrNull()
        val intent = Intent(Intent.ACTION_DIAL, Uri.fromParts("tel", number, null)).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
        if (pkg != null && pkg != context.packageName) intent.setPackage(pkg)
        runCatching { context.startActivity(intent) }
    }
}
