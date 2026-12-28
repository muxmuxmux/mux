package io.most.shared

import androidx.compose.foundation.ExperimentalFoundationApi
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.combinedClickable
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.RadioButton
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.graphics.lerp
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.input.key.KeyEventType
import androidx.compose.ui.input.key.isShiftPressed
import androidx.compose.ui.input.key.key
import androidx.compose.ui.input.key.onPreviewKeyEvent
import androidx.compose.ui.input.key.type
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import kotlinx.coroutines.launch

// The rail's profile switcher, the swipe indicator, and the Profile… row menu (views.md "Profiles").

/** A profile's colour; Global and All use the theme's text colour. */
@Composable
fun profileColor(p: Profile): Color =
    if (p.color.isBlank()) MaterialTheme.colorScheme.onSurface else labelColor(p.color)

@Composable
fun ProfileGlyph(p: Profile, size: Int = 24, tint: Color = profileColor(p), description: String? = p.name) {
    Icon(ProfileIcons.of(p.icon.ifBlank { p.id }), contentDescription = description, tint = tint, modifier = Modifier.size(size.dp))
}

/**
 * The rail's channels in a profile (views.md "Channel rail"): those with a thread in it, and the
 * accounts that belong to it even before they have a conversation with messages (a new Signal link).
 * The selected one always stays, so the top bar never names a channel the rail lacks.
 */
fun profileRailChannels(all: List<RailChannel>, threads: List<Thread>, profileId: String?, selected: RailChannel?,
    accounts: List<Account> = emptyList(), custom: List<Profile>? = null): List<RailChannel> =
    if (profileId == null) all
    else all.filter { c -> c.key == selected?.key || threads.any { c.matches(it) } || ownsChannel(profileId, c, accounts, custom) }

/** Whether an account behind [c] belongs to the profile: a member of it, or for Global, of no custom profile. */
private fun ownsChannel(profileId: String, c: RailChannel, accounts: List<Account>, custom: List<Profile>?): Boolean {
    if (custom == null || c.labelId != null || c.repo != null || c.filter != null || c.kind != null) return false
    val ids = c.accountId?.let { listOf(it) } ?: accounts.filter { it.network == c.network }.map { it.id }
    if (ids.isEmpty()) return false
    val claimed = custom.flatMap { it.accountIds }.toSet()
    return if (profileId == GlobalProfileId) ids.any { it !in claimed }
    else (custom.firstOrNull { p -> p.id == profileId }?.accountIds ?: emptyList()).let { own -> ids.any { it in own } }
}

/** The switcher list: Global and the custom profiles, then All and Edit profiles…. */
@Composable
private fun ProfileMenu(state: ProfileState, expanded: Boolean, onSelect: (String) -> Unit, onDismiss: () -> Unit) {
    DropdownMenu(expanded = expanded, onDismissRequest = onDismiss) {
        for (p in state.profiles) ProfileMenuEntry(p, p.id == state.active) { onDismiss(); onSelect(p.id) }
        HorizontalDivider()
        ProfileMenuEntry(state.everything, state.active == EverythingProfileId) { onDismiss(); onSelect(EverythingProfileId) }
        DropdownMenuItem(leadingIcon = menuIcon(MenuGlyphs.Edit), text = { Text("Edit profiles…") }, onClick = { onDismiss(); state.onEditProfiles(null) })
    }
}

@Composable
private fun ProfileMenuEntry(p: Profile, selected: Boolean, onClick: () -> Unit) {
    DropdownMenuItem(
        leadingIcon = { ProfileGlyph(p, 20) },
        text = { Text(p.name, fontWeight = if (selected) FontWeight.SemiBold else FontWeight.Normal) },
        trailingIcon = { if (p.unreadThreads > 0) UnreadBadge(p.unreadThreads) },
        onClick = onClick,
    )
}

@Composable
private fun UnreadBadge(n: Int) {
    Box(Modifier.clip(CircleShape).background(MaterialTheme.colorScheme.primary).padding(horizontal = 5.dp, vertical = 1.dp)) {
        Text(if (n > 99) "99+" else "$n", color = MaterialTheme.colorScheme.onPrimary, fontSize = 10.sp)
    }
}

/** The same profile control sits at the bottom of either rail width. */
@OptIn(ExperimentalFoundationApi::class)
@Composable
fun ProfileSwitcher(state: ProfileState, onSelect: (String) -> Unit) {
    var open by remember { mutableStateOf(false) }
    val p = state.activeProfile
    val next = state.nextSidebarProfileId()
    Box {
        Column(
            Modifier.fillMaxWidth()
                .onPreviewKeyEvent { event ->
                    val menuKey = event.key == Key.Menu || event.key == Key.F10 && event.isShiftPressed
                    if (state.loaded && menuKey && event.type == KeyEventType.KeyDown) {
                        open = true
                        true
                    } else false
                }
                .combinedClickable(
                    enabled = state.loaded,
                    role = Role.Button,
                    onClickLabel = next?.let { "Switch to " + (state.profile(it) ?: state.global).name },
                    onClick = { state.nextSidebarProfileId()?.let(onSelect) },
                    onLongClickLabel = "Open profile menu",
                    onLongClick = { open = true },
                ).padding(vertical = 6.dp),
            horizontalAlignment = Alignment.CenterHorizontally,
        ) {
            Box {
                Box(Modifier.size(40.dp).clip(RoundedCornerShape(12.dp)).background(MaterialTheme.colorScheme.surfaceVariant),
                    contentAlignment = Alignment.Center) { ProfileGlyph(p, 22, description = null) }
                // A dot when another profile has unread chats, so they are not missed.
                if (state.profiles.any { it.id != state.active && it.unreadThreads > 0 }) {
                    Box(Modifier.align(Alignment.TopEnd).size(9.dp).clip(CircleShape).background(MaterialTheme.colorScheme.primary))
                }
            }
            Text(p.name, style = MaterialTheme.typography.labelSmall, maxLines = 1, overflow = TextOverflow.Ellipsis,
                textAlign = TextAlign.Center, modifier = Modifier.padding(horizontal = 4.dp, vertical = 2.dp))
        }
        ProfileMenu(state, open, onSelect) { open = false }
    }
}

/** The Profile… entry of a hub row's long-press menu and its dialog (views.md "Profile on a row"). */
class ProfileActions(private val api: Api, private val state: ProfileState?, private val launch: (suspend () -> Unit) -> Unit) {
    var picking by mutableStateOf<String?>(null)
    var current by mutableStateOf<ThreadProfiles?>(null)
    var error by mutableStateOf<String?>(null)

    /** Opens the dialog for [threadId] and reads the profiles it is in. */
    internal fun pick(threadId: String) {
        current = null
        error = null
        picking = threadId
        launch {
            val read = api.profilesOfThread(threadId)
            // The dialog may show another chat by now.
            if (picking == threadId) current = read
        }
    }

    /** Assigns [threadId] to [profileId], or to none when blank; the dialog stays open with the error when it fails. */
    internal fun choose(threadId: String, profileId: String) {
        error = null
        launch {
            api.assignThread(threadId, profileId)
            if (picking == threadId) picking = null
            state?.refresh()
        }
    }

    @Composable
    fun MenuItem(threadId: String, dismiss: () -> Unit) {
        if (state == null || state.custom.isEmpty()) return
        DropdownMenuItem(leadingIcon = menuIcon(Glyphs.Layers), text = { Text("Profile…") }, onClick = {
            dismiss()
            pick(threadId)
        })
    }

    @Composable
    fun Dialogs() {
        val tid = picking ?: return
        val s = state ?: return
        val cur = current
        AlertDialog(
            onDismissRequest = { picking = null },
            title = { Text("Profile") },
            text = {
                Column {
                    if (cur == null) Text("Loading…") else {
                        ProfileChoice("Automatic", ProfileIcons.Everything, null, cur.assigned.isEmpty(),
                            "Members decide: " + cur.profiles.joinToString { id -> s.profile(id)?.name ?: id }) { choose(tid, "") }
                        for (p in s.profiles) {
                            val claim = cur.claims.firstOrNull { it.profileId == p.id }
                            val why = when {
                                claim?.byAccount == true && claim.byPerson -> "account and person"
                                claim?.byAccount == true -> "through an account"
                                claim?.byPerson == true -> "through the person"
                                p.id in cur.excluded -> "excluded"
                                else -> null
                            }
                            ProfileChoice(p.name, ProfileIcons.of(p.icon.ifBlank { p.id }), profileColor(p), cur.assigned == p.id, why) { choose(tid, p.id) }
                        }
                    }
                    error?.let { Text(it, color = MaterialTheme.colorScheme.error) }
                }
            },
            confirmButton = { TextButton(onClick = { picking = null }) { Text("Close") } },
        )
    }
}

@Composable
private fun ProfileChoice(name: String, icon: androidx.compose.ui.graphics.vector.ImageVector, tint: Color?, selected: Boolean,
    note: String?, onClick: () -> Unit) {
    Row(Modifier.fillMaxWidth().clickable(onClick = onClick).padding(vertical = 4.dp), verticalAlignment = Alignment.CenterVertically) {
        RadioButton(selected = selected, onClick = onClick)
        Icon(icon, contentDescription = null, tint = tint ?: MaterialTheme.colorScheme.onSurface, modifier = Modifier.size(20.dp))
        Column(Modifier.padding(start = 8.dp)) {
            Text(name)
            if (note != null) Text(note, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
        }
    }
}

@Composable
fun rememberProfileActions(api: Api): ProfileActions {
    val state = LocalProfiles.current
    val scope = rememberCoroutineScope()
    val actions = remember(api, state) {
        lateinit var a: ProfileActions
        a = ProfileActions(api, state) { block ->
            scope.launch {
                try { block() } catch (e: Exception) { e.rethrowCancellation(); a.error = e.message }
            }
        }
        a
    }
    return actions
}
