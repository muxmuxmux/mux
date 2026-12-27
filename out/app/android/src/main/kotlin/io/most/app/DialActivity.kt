package io.most.app

import android.Manifest
import android.content.Intent
import android.os.Bundle
import android.telephony.PhoneNumberUtils
import androidx.activity.ComponentActivity
import androidx.activity.compose.setContent
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.MaterialTheme
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import io.most.shared.Api
import io.most.shared.StandaloneDialPad
import io.most.shared.ProfileState
import io.most.shared.rethrowCancellation
import io.most.shared.MostTheme
import io.most.shared.SimInfo
import io.most.shared.dialable
import io.most.shared.simLine

/**
 * mux's dial pad (phone.md "Placing a call"): opened by ACTION_DIAL, a tel: link, Call back or Add
 * call. It places a call only when the user taps Call.
 */
open class DialActivity : ComponentActivity() {
    protected open val placeOnEntry = false
    private var number by mutableStateOf("")
    private var profileRevision by mutableStateOf(0)
    private var askSims by mutableStateOf<Pair<String, List<SimInfo>>?>(null)
    private var pending: Pair<String, Boolean>? = null

    private val permissions = registerForActivityResult(ActivityResultContracts.RequestMultiplePermissions()) {
        PhoneRole.refresh(this)
        val (number, pickSim) = pending ?: return@registerForActivityResult
        pending = null
        if (PhoneRole.canPlace(this)) call(number, pickSim)
        else {
            PhoneRole.openSystemDialer(this, number)
            afterPlacing()
        }
    }

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        number = savedInstanceState?.getString(KEY_NUMBER) ?: numberFrom(intent)
        pending = savedInstanceState?.let { saved ->
            saved.getString(KEY_PENDING)?.let { it to saved.getBoolean(KEY_PENDING_PICK_SIM) }
        }
        // Only the private subclass receives calls already confirmed by an in-app tap.
        if (savedInstanceState == null && placeOnEntry && number.isNotEmpty()) {
            call(number, intent.getBooleanExtra(EXTRA_PICK_SIM, false))
        }
        setContent {
            MostTheme {
                Surface(Modifier.fillMaxSize()) {
                    Column(Modifier.fillMaxSize().padding(bottom = 24.dp), verticalArrangement = Arrangement.Bottom,
                        horizontalAlignment = Alignment.CenterHorizontally) {
                        val api = remember { Api(AndroidCore) }
                        val scope = rememberCoroutineScope()
                        val profiles = remember(profileRevision) { ProfileState(api, scope) }
                        LaunchedEffect(profiles) {
                            try { profiles.load() } catch (e: Exception) { e.rethrowCancellation() }
                        }
                        StandaloneDialPad(api, number, profiles, CallHistory.granted(this@DialActivity),
                            PhoneContacts.granted(this@DialActivity), onQuery = { number = it },
                            onCall = ::call, onOpenContact = ::openContact, modifier = Modifier.weight(1f))
                    }
                    askSims?.let { (dialNumber, sims) -> SimSheet(dialNumber, sims) }
                }
            }
        }
    }

    override fun onResume() {
        super.onResume()
        profileRevision++
    }

    /** Opens the existing profile or a temporary profile in mux. */
    private fun openContact(number: String) {
        startActivity(Intent(this, MainActivity::class.java).setAction(MainActivity.ACTION_SAVE_CONTACT)
            .putExtra(MainActivity.EXTRA_SAVE_NUMBER, number).putExtra(MainActivity.EXTRA_OPEN_PROFILE, true)
            .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK or Intent.FLAG_ACTIVITY_SINGLE_TOP))
    }

    @OptIn(ExperimentalMaterial3Api::class)
    @androidx.compose.runtime.Composable
    private fun SimSheet(dialNumber: String, sims: List<SimInfo>) {
        ModalBottomSheet(onDismissRequest = { askSims = null }) {
            Text("Call with", style = MaterialTheme.typography.titleLarge, modifier = Modifier.padding(16.dp))
            for (sim in sims) {
                Text(simLine(sim), style = MaterialTheme.typography.bodyLarge, modifier = Modifier.fillMaxWidth()
                    .clickable {
                        askSims = null
                        PhoneRole.placeWith(this@DialActivity, dialNumber, sim.id, emergency = false)
                        afterPlacing()
                    }.padding(16.dp))
            }
        }
    }

    override fun onNewIntent(intent: Intent) {
        super.onNewIntent(intent)
        numberFrom(intent).takeIf { it.isNotEmpty() }?.let { number = it }
    }

    override fun onSaveInstanceState(outState: Bundle) {
        super.onSaveInstanceState(outState)
        outState.putString(KEY_NUMBER, number)
        pending?.let { (number, pickSim) ->
            outState.putString(KEY_PENDING, number)
            outState.putBoolean(KEY_PENDING_PICK_SIM, pickSim)
        }
    }

    private fun call(n: String, pickSim: Boolean) {
        if (n.isBlank()) return
        // An emergency number goes straight to Android: no permission prompt, no SIM sheet.
        if (!PhoneRole.isEmergency(this, n) && !PhoneRole.canPlace(this)) {
            pending = n to pickSim
            permissions.launch(arrayOf(Manifest.permission.CALL_PHONE, Manifest.permission.READ_PHONE_STATE))
            return
        }
        val ask = PhoneRole.place(this, n, pickSim)
        if (ask != null) askSims = n to ask else afterPlacing()
    }

    private fun afterPlacing() {
        number = ""
        finish()
    }

    private fun numberFrom(intent: Intent?): String {
        val data = intent?.data ?: return ""
        if (data.scheme != "tel") return ""
        return dialable(PhoneNumberUtils.convertKeypadLettersToDigits(data.schemeSpecificPart.orEmpty()))
    }

    companion object {
        const val EXTRA_ADD_CALL = "io.most.app.ADD_CALL"
        const val EXTRA_PICK_SIM = "io.most.app.PICK_SIM"
        private const val KEY_NUMBER = "number"
        private const val KEY_PENDING = "pending_call"
        private const val KEY_PENDING_PICK_SIM = "pending_call_pick_sim"
    }
}

/** Receives a deliberate Call tap from inside mux; the exported dial pad never calls on entry. */
class PlaceCallActivity : DialActivity() {
    override val placeOnEntry = true
}
