package io.most.shared

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.unit.dp

/** Where the person view's next message goes: an existing 1:1, or a network to start one on. */
sealed interface ReplyTarget {
    val network: String

    data class Existing(val channel: PersonChannel) : ReplyTarget {
        override val network get() = channel.network
    }

    data class New(val option: NewChatOption) : ReplyTarget {
        override val network get() = option.network
    }
}

/**
 * Keeps the user's current reply choice while it is still offered; otherwise the default (views.md
 * "Reply channel"): the 1:1 last sent on, else the most recently active one, else the first network a
 * 1:1 can be started on.
 */
fun resolveReply(p: PersonDetail, current: ReplyTarget?): ReplyTarget? {
    when (current) {
        is ReplyTarget.Existing -> p.channels.firstOrNull { it.id == current.channel.id }?.let { return ReplyTarget.Existing(it) }
        is ReplyTarget.New -> {
            // Once the chat exists, it replaces the "new chat" option.
            p.channels.firstOrNull { it.network == current.network }?.let { return ReplyTarget.Existing(it) }
            p.newChats.firstOrNull { it.network == current.network && it.available }?.let { return ReplyTarget.New(it) }
        }
        null -> {}
    }
    p.channels.firstOrNull { it.id == p.replyConversationId }?.let { return ReplyTarget.Existing(it) }
    p.channels.firstOrNull()?.let { return ReplyTarget.Existing(it) }
    return p.newChats.firstOrNull { it.available }?.let { ReplyTarget.New(it) }
}

/**
 * An extra action in the Send dropdown, listed under the channels: the extension point for features
 * such as send later or translation, so they need not change the composer itself.
 */
data class ComposerEntry(
    val label: String,
    val icon: ImageVector? = null,
    val enabled: Boolean = true,
    val onClick: () -> Unit,
)

/** The person view's composer: a text field and a Send button that carries the reply-channel dropdown. */
@Composable
fun ReplyComposer(
    p: PersonDetail,
    selected: ReplyTarget,
    sending: Boolean,
    onPick: (ReplyTarget) -> Unit,
    draft: String,
    onDraft: (String) -> Unit,
    onSend: () -> Unit,
    extraEntries: List<ComposerEntry> = emptyList(),
    leading: @Composable () -> Unit = {},
) = ReplyComposer(p.channels, p.newChats, selected, sending, onPick, draft, onDraft, onSend, extraEntries, leading)

/**
 * The composer over any set of channels: a person's 1:1s plus networks to start one on, or a merged
 * group's member conversations (views.md "Reply channel", "Merged groups").
 */
@Composable
fun ReplyComposer(
    channels: List<PersonChannel>,
    newChats: List<NewChatOption>,
    selected: ReplyTarget,
    sending: Boolean,
    onPick: (ReplyTarget) -> Unit,
    draft: String,
    onDraft: (String) -> Unit,
    onSend: () -> Unit,
    extraEntries: List<ComposerEntry> = emptyList(),
    /** Buttons before the text field: attachments, emoji and voice (views.md "Attachments and emoji"). */
    leading: @Composable () -> Unit = {},
) {
    val p = PersonDetail(id = 0, channels = channels, newChats = newChats)
    var menu by remember { mutableStateOf(false) }
    Row(Modifier.fillMaxWidth().padding(horizontal = 8.dp, vertical = 6.dp), verticalAlignment = Alignment.CenterVertically) {
        leading()
        OutlinedTextField(value = draft, onValueChange = onDraft, modifier = Modifier.weight(1f),
            placeholder = { Text("Message on ${replyLabel(p, selected)}") }, maxLines = 5)
        Spacer(Modifier.width(8.dp))
        val onPrimary = MaterialTheme.colorScheme.onPrimary
        Row(Modifier.clip(RoundedCornerShape(20.dp)).background(MaterialTheme.colorScheme.primary), verticalAlignment = Alignment.CenterVertically) {
            val enabled = draft.isNotBlank() && !sending
            Text(if (sending) "Sending…" else "Send", color = onPrimary.copy(alpha = if (enabled) 1f else 0.55f),
                style = MaterialTheme.typography.labelLarge,
                modifier = Modifier.clickable(enabled = enabled, onClick = onSend).padding(start = 16.dp, end = 10.dp, top = 11.dp, bottom = 11.dp))
            Box(Modifier.width(1.dp).height(22.dp).background(onPrimary.copy(alpha = 0.35f)))
            Box {
                Row(Modifier.clickable { menu = true }.padding(start = 8.dp, end = 8.dp, top = 10.dp, bottom = 10.dp),
                    verticalAlignment = Alignment.CenterVertically) {
                    NetworkGlyph(selected.network, 16, onPrimary)
                    Icon(Glyphs.ArrowDown, contentDescription = "Choose channel", tint = onPrimary, modifier = Modifier.size(16.dp))
                }
                DropdownMenu(expanded = menu, onDismissRequest = { menu = false }) {
                    Text("Send on", style = MaterialTheme.typography.labelMedium, color = MaterialTheme.colorScheme.onSurfaceVariant,
                        modifier = Modifier.padding(horizontal = 12.dp, vertical = 4.dp))
                    for (c in p.channels) {
                        val target = ReplyTarget.Existing(c)
                        DropdownMenuItem(
                            leadingIcon = { NetworkGlyph(c.network, 18) },
                            text = { Text(replyLabel(p, target)) },
                            trailingIcon = { if (selected is ReplyTarget.Existing && selected.channel.id == c.id) Text("✓") },
                            onClick = { menu = false; onPick(target) },
                        )
                    }
                    for (o in p.newChats) {
                        val target = ReplyTarget.New(o)
                        DropdownMenuItem(
                            enabled = o.available,
                            leadingIcon = { NetworkGlyph(o.network, 18) },
                            text = {
                                Column {
                                    Text(replyLabel(p, target))
                                    Text(if (o.available) o.handle else o.reason, style = MaterialTheme.typography.bodySmall,
                                        color = MaterialTheme.colorScheme.onSurfaceVariant)
                                }
                            },
                            trailingIcon = { if (selected is ReplyTarget.New && selected.network == o.network) Text("✓") },
                            onClick = { menu = false; onPick(target) },
                        )
                    }
                    if (extraEntries.isNotEmpty()) HorizontalDivider()
                    for (x in extraEntries) {
                        DropdownMenuItem(
                            enabled = x.enabled,
                            leadingIcon = x.icon?.let { icon -> { Icon(icon, contentDescription = null, modifier = Modifier.size(18.dp)) } },
                            text = { Text(x.label) },
                            onClick = { menu = false; x.onClick() },
                        )
                    }
                }
            }
        }
    }
}

/** "WhatsApp", "WhatsApp · Nadja" when the person has several 1:1s on one network, "Telegram · new chat". */
@Composable
private fun replyLabel(p: PersonDetail, t: ReplyTarget): String {
    val accounts = LocalAccounts.current
    return when (t) {
        is ReplyTarget.New -> networkWithAccount(accounts, t.network, t.option.accountId) + " · new chat"
        is ReplyTarget.Existing -> {
            val c = p.channels.firstOrNull { it.id == t.channel.id } ?: t.channel
            // With several accounts on a network, the account names the channel (views.md).
            val several = p.channels.count { it.network == c.network && it.accountId == c.accountId } > 1
            networkWithAccount(accounts, c.network, c.accountId) + if (several && c.title.isNotBlank()) " · ${c.title}" else ""
        }
    }
}
