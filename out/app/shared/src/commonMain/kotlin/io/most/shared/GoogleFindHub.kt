package io.most.shared

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.material3.Button
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp

internal const val GoogleFindHubChooserUrl =
    "https://accounts.google.com/AccountChooser?continue=https%3A%2F%2Fwww.google.com%2Fandroid%2Ffind%2F"

internal fun googleFindHubAccountAddresses(
    accounts: List<Account>,
    selfAccounts: List<SelfAccount>,
    profileId: String,
    customProfiles: List<Profile>,
): List<String> {
    val scopedAccounts = when (profileId) {
        EverythingProfileId -> accounts
        GlobalProfileId -> {
            val claimed = customProfiles.flatMap { it.accountIds }.toSet()
            accounts.filterNot { it.id in claimed }
        }
        else -> {
            val assigned = customProfiles.firstOrNull { it.id == profileId }?.accountIds.orEmpty().toSet()
            accounts.filter { it.id in assigned }
        }
    }
    val chatAddresses = selfAccounts.filter { it.network == "googlechat" }.associate { it.accountId to it.email }
    return scopedAccounts.asSequence()
        .filter { !it.isPeerOnly && !it.importedPlaceholder && !it.loggedOutLocally && it.loginId.isNotBlank() }
        .filterNot { it.state in setOf("UNCONFIGURED", "LOGGED_OUT", "BAD_CREDENTIALS") }
        .mapNotNull { account ->
            when (account.network) {
                "gmail" -> account.loginId
                "googlechat" -> chatAddresses[account.id]
                else -> null
            }
        }
        .filter { it.isNotBlank() }
        .distinct()
        .sorted()
        .toList()
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun GoogleFindHubSheet(api: Api, accounts: List<Account>, onDismiss: () -> Unit) {
    val links = rememberLinkPlatform()
    val profiles = LocalProfiles.current
    var selfAccounts by remember(api) { mutableStateOf<List<SelfAccount>>(emptyList()) }
    var launchError by remember { mutableStateOf<String?>(null) }
    LaunchedEffect(api) {
        selfAccounts = try {
            api.connectSelf().accounts
        } catch (e: Exception) {
            e.rethrowCancellation()
            emptyList()
        }
    }
    val addresses = if (profiles?.loaded == true) {
        googleFindHubAccountAddresses(accounts, selfAccounts, profiles.active, profiles.custom)
    } else emptyList()

    ModalBottomSheet(onDismissRequest = onDismiss) {
        LazyColumn(
            modifier = Modifier.heightIn(max = 480.dp),
            contentPadding = PaddingValues(start = 20.dp, end = 20.dp, bottom = 24.dp),
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            item {
                Text("Open Google Find Hub", style = MaterialTheme.typography.titleLarge)
            }
            item {
                Text("Choose an account already signed in to your browser, or sign in with Google there.")
            }
            item {
                Button(
                    modifier = Modifier.fillMaxWidth(),
                    onClick = {
                        launchError = links.open(GoogleFindHubChooserUrl, LinkOpenHow.BrowserApp, inAppBrowser = false)
                        if (launchError == null) onDismiss()
                    },
                ) { Text("Choose account in Google") }
            }
            launchError?.let { message -> item { Text(message, color = MaterialTheme.colorScheme.error) } }
            if (addresses.isNotEmpty()) {
                item { Text("Google accounts in this profile", style = MaterialTheme.typography.titleSmall) }
                items(addresses, key = { it }) { address ->
                    Text(address, color = MaterialTheme.colorScheme.onSurfaceVariant)
                }
            }
        }
    }
}
