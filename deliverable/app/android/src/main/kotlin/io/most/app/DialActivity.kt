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
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import io.most.shared.DialPadPanel
import io.most.shared.MostTheme
import io.most.shared.SimInfo
import io.most.shared.dialable
import io.most.shared.simLine

/**
 * mux's dial pad (phone.md "Placing a call"): opened by ACTION_DIAL, a tel: link, Call back or Add
 * call. It places a call only when the user taps Call.
 */
class DialActivity : ComponentActivity() {
    private var number by mutableStateOf("")
    private var askSims by mutableStateOf<List<SimInfo>?>(null)
    private var pending: Pair<String, Boolean>? = null

    private val permissions = registerForActivityResult(ActivityResultContracts.RequestMultiplePermissions()) {
        PhoneRole.refresh(this)
        pending?.let { (n, pick) -> pending = null; call(n, pick) }
    }

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        number = savedInstanceState?.getString(KEY_NUMBER) ?: numberFrom(intent)
        // The empty search's Call, already tapped by the user: place it (or ask for the SIM) now.
        if (savedInstanceState == null && intent.getBooleanExtra(EXTRA_PLACE, false) && number.isNotEmpty()) {
            call(number, intent.getBooleanExtra(EXTRA_PICK_SIM, false))
        }
        setContent {
            MostTheme {
                Surface(Modifier.fillMaxSize()) {
                    Column(Modifier.fillMaxSize().padding(bottom = 24.dp), verticalArrangement = Arrangement.Bottom,
                        horizontalAlignment = Alignment.CenterHorizontally) {
                        // An unsaved typed number can become a contact in mux (phone.md "Calling and messaging a number").
                        val unsaved = androidx.compose.runtime.remember(number) { number.any(Char::isDigit) && !isSavedNumber(number) }
                        DialPadPanel(number, onNumber = { number = it }, onCall = ::call,
                            saveActions = if (unsaved) ({
                                androidx.compose.foundation.layout.Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                                    androidx.compose.material3.OutlinedButton(onClick = { saveContact(existing = false) }) { Text("Create contact") }
                                    androidx.compose.material3.OutlinedButton(onClick = { saveContact(existing = true) }) { Text("Add to existing contact") }
                                }
                            }) else null)
                    }
                    askSims?.let { sims -> SimSheet(sims) }
                }
            }
        }
    }

    /** Whether a phone contact already holds the number; false when contacts can't be read. */
    private fun isSavedNumber(number: String): Boolean {
        if (checkSelfPermission(Manifest.permission.READ_CONTACTS) != android.content.pm.PackageManager.PERMISSION_GRANTED) return false
        return runCatching {
            contentResolver.query(
                android.net.Uri.withAppendedPath(android.provider.ContactsContract.PhoneLookup.CONTENT_FILTER_URI, android.net.Uri.encode(number)),
                arrayOf(android.provider.ContactsContract.PhoneLookup._ID), null, null, null,
            )?.use { it.moveToFirst() } ?: false
        }.getOrDefault(false)
    }

    /** mux's own new contact form, or Add to existing contact, in the app; nothing is saved until Save. */
    private fun saveContact(existing: Boolean) {
        startActivity(Intent(this, MainActivity::class.java).setAction(MainActivity.ACTION_SAVE_CONTACT)
            .putExtra(MainActivity.EXTRA_SAVE_NUMBER, number).putExtra(MainActivity.EXTRA_SAVE_EXISTING, existing)
            .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK or Intent.FLAG_ACTIVITY_SINGLE_TOP))
    }

    @OptIn(ExperimentalMaterial3Api::class)
    @androidx.compose.runtime.Composable
    private fun SimSheet(sims: List<SimInfo>) {
        ModalBottomSheet(onDismissRequest = { askSims = null }) {
            Text("Call with", style = MaterialTheme.typography.titleLarge, modifier = Modifier.padding(16.dp))
            for (sim in sims) {
                Text(simLine(sim), style = MaterialTheme.typography.bodyLarge, modifier = Modifier.fillMaxWidth()
                    .clickable {
                        askSims = null
                        PhoneRole.placeWith(this@DialActivity, number, sim.id, emergency = false)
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
        if (ask != null) askSims = ask else afterPlacing()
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
        const val EXTRA_PLACE = "io.most.app.PLACE_CALL"
        const val EXTRA_PICK_SIM = "io.most.app.PICK_SIM"
        private const val KEY_NUMBER = "number"
    }
}
