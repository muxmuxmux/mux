package io.most.shared

import androidx.compose.animation.animateContentSize
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TextField
import androidx.compose.material3.TextFieldDefaults
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp

/** Where the next message goes: an existing 1:1, a network to start one on, or an email address. */
sealed interface ReplyTarget {
    val network: String

    data class Existing(val channel: PersonChannel) : ReplyTarget {
        override val network get() = channel.network
    }

    data class New(val option: NewChatOption) : ReplyTarget {
        override val network get() = option.network
    }

    /** A new email to one of the person's addresses (views.md "Reply channel"). */
    data class Email(val option: EmailAddressOption) : ReplyTarget {
        override val network get() = "gmail"
    }
}

/**
 * Keeps the user's current reply choice while it is still offered; otherwise the default (views.md
 * "Reply channel"): the contact's default channel, then the 1:1 last sent on, else the most recently
 * active one, else the first network a 1:1 can be started on.
 */
fun resolveReply(p: PersonDetail, current: ReplyTarget?, emails: List<EmailAddressOption> = emptyList()): ReplyTarget? {
    when (current) {
        is ReplyTarget.Existing -> p.channels.firstOrNull { it.id == current.channel.id }?.let { return ReplyTarget.Existing(it) }
        is ReplyTarget.New -> {
            // Once the chat exists, it replaces the "new chat" option.
            p.channels.firstOrNull { it.network == current.network }?.let { return ReplyTarget.Existing(it) }
            p.newChats.firstOrNull { it.network == current.network && it.available }?.let { return ReplyTarget.New(it) }
        }
        is ReplyTarget.Email -> emails.firstOrNull { it.address == current.option.address }?.let { return ReplyTarget.Email(it) }
        null -> {}
    }
    defaultTarget(p, emails)?.let { return it }
    p.channels.firstOrNull { it.id == p.replyConversationId }?.let { return ReplyTarget.Existing(it) }
    p.channels.firstOrNull()?.let { return ReplyTarget.Existing(it) }
    emails.firstOrNull()?.let { return ReplyTarget.Email(it) }
    return p.newChats.firstOrNull { it.available }?.let { ReplyTarget.New(it) }
}

/** The contact's default send channel, if it still exists; otherwise null (a silent fallback). */
fun defaultTarget(p: PersonDetail, emails: List<EmailAddressOption>): ReplyTarget? {
    val d = p.defaultChannel ?: return null
    if (d.address.isNotBlank()) return emails.firstOrNull { it.address.equals(d.address, ignoreCase = true) }?.let { ReplyTarget.Email(it) }
    return p.channels.firstOrNull { it.id == d.conversationId }?.let { ReplyTarget.Existing(it) }
}

/** The channel a network filter picks (views.md): that network's 1:1, or for email the first address. */
fun filterTarget(p: PersonDetail, emails: List<EmailAddressOption>, network: String): ReplyTarget? {
    p.channels.firstOrNull { it.network == network && it.kind == "dm" }?.let { return ReplyTarget.Existing(it) }
    if (network in setOf("gmail", "imap", "email")) emails.firstOrNull()?.let { return ReplyTarget.Email(it) }
    return p.channels.firstOrNull { it.network == network }?.let { ReplyTarget.Existing(it) }
}

/**
 * A draft that also keeps an email's subject (views.md "Composer"): the subject is stored as a first
 * line behind an invisible marker, so the thread's one draft slot holds both.
 */
class SubjectDraft(private val stored: androidx.compose.runtime.MutableState<String>) {
    private fun split(): Pair<String, String> {
        val s = stored.value
        if (!s.startsWith(MARK)) return "" to s
        val nl = s.indexOf('\n')
        return if (nl < 0) s.removePrefix(MARK) to "" else s.substring(MARK.length, nl) to s.substring(nl + 1)
    }

    private fun join(subject: String, body: String) = if (subject.isEmpty()) body else MARK + subject.replace('\n', ' ') + "\n" + body

    var body: String
        get() = split().second
        set(v) { stored.value = join(split().first, v) }

    var subject: String
        get() = split().first
        set(v) { stored.value = join(v, split().second) }

    companion object {
        private const val MARK = "⁣Subject: "
    }
}

/** Whether a target is the contact's default send channel. */
fun isDefault(default: DefaultChannel?, t: ReplyTarget): Boolean = when {
    default == null -> false
    t is ReplyTarget.Existing -> default.conversationId != 0L && default.conversationId == t.channel.id
    t is ReplyTarget.Email -> default.address.isNotBlank() && default.address.equals(t.option.address, ignoreCase = true)
    else -> false
}

/**
 * An extra action in the composer, shown in its toolbar above the text field: the extension point for
 * features such as send later or translation, so they need not change the composer itself.
 */
data class ComposerEntry(
    val label: String,
    val icon: ImageVector? = null,
    val enabled: Boolean = true,
    val onClick: () -> Unit,
)

/** The person view's composer: [ReplyComposer] over the person's channels and email addresses. */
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
    emails: List<EmailAddressOption> = emptyList(),
    subject: String = "",
    onSubject: (String) -> Unit = {},
    emailReply: EmailReplyTarget? = null,
    onCancelEmailReply: () -> Unit = {},
    onMakeDefault: ((ReplyTarget?) -> Unit)? = null,
    contextBar: @Composable () -> Unit = {},
) = ReplyComposer(p.channels, p.newChats, selected, sending, onPick, draft, onDraft, onSend, extraEntries, leading,
    emails, subject, onSubject, emailReply, onCancelEmailReply, p.defaultChannel, onMakeDefault, contextBar)

/**
 * The composer (views.md "Composer"): a context bar, a slim toolbar of extra buttons, an optional
 * Subject field for email, and a rounded text field that grows smoothly, with the Send button and its
 * channel dropdown to the right. Used by the channel, person and merged group views.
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
    /** The toolbar's own buttons: attachments, emoji and voice (views.md "Attachments and emoji"). */
    leading: @Composable () -> Unit = {},
    emails: List<EmailAddressOption> = emptyList(),
    subject: String = "",
    onSubject: (String) -> Unit = {},
    emailReply: EmailReplyTarget? = null,
    onCancelEmailReply: () -> Unit = {},
    defaultChannel: DefaultChannel? = null,
    onMakeDefault: ((ReplyTarget?) -> Unit)? = null,
    /** Bars above the toolbar, such as "Replying to …" or "Editing". */
    contextBar: @Composable () -> Unit = {},
) {
    val p = PersonDetail(id = 0, channels = channels, newChats = newChats, defaultChannel = defaultChannel)
    Surface(tonalElevation = 2.dp, shadowElevation = 4.dp, color = MaterialTheme.colorScheme.surface) {
        Column(Modifier.fillMaxWidth().padding(horizontal = 8.dp, vertical = 6.dp).animateContentSize()) {
            contextBar()
            emailReply?.let { r ->
                ComposeContextBar("Replying to: ${r.subject.ifBlank { "(no subject)" }}", r.label, onCancelEmailReply)
            }
            // The toolbar: extra buttons above the field, so the field keeps the full width.
            Row(
                Modifier.fillMaxWidth().heightIn(min = 36.dp).horizontalScroll(rememberScrollState()),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(2.dp),
            ) {
                leading()
                for (x in extraEntries) {
                    TextButton(enabled = x.enabled, onClick = x.onClick) {
                        x.icon?.let { Icon(it, contentDescription = null, modifier = Modifier.size(16.dp)); Spacer(Modifier.width(4.dp)) }
                        Text(x.label.removeSuffix("…"), style = MaterialTheme.typography.labelLarge)
                    }
                }
            }
            if (selected is ReplyTarget.Email && emailReply == null) {
                RoundedField(subject, onSubject, "Subject", Modifier.fillMaxWidth().padding(bottom = 6.dp), singleLine = true)
            }
            Row(verticalAlignment = Alignment.Bottom) {
                RoundedField(draft, onDraft, "Message", Modifier.weight(1f))
                Spacer(Modifier.width(8.dp))
                SendButton(p, emails, selected, sending, draft.isNotBlank(), emailReply != null, onSend, onPick, onMakeDefault)
            }
        }
    }
}

/** A rounded, borderless text field on a raised container. */
@Composable
private fun RoundedField(value: String, onValue: (String) -> Unit, placeholder: String, modifier: Modifier, singleLine: Boolean = false) {
    TextField(
        value = value, onValueChange = onValue, modifier = modifier.animateContentSize(),
        placeholder = { Text(placeholder) }, singleLine = singleLine, maxLines = if (singleLine) 1 else 6,
        shape = RoundedCornerShape(22.dp),
        colors = TextFieldDefaults.colors(
            focusedIndicatorColor = Color.Transparent, unfocusedIndicatorColor = Color.Transparent,
            disabledIndicatorColor = Color.Transparent,
            focusedContainerColor = MaterialTheme.colorScheme.surfaceContainerHighest,
            unfocusedContainerColor = MaterialTheme.colorScheme.surfaceContainerHigh,
        ),
    )
}

/** Send, with the channel chip and its dropdown; a dot on the chip marks the contact's default. */
@Composable
private fun SendButton(
    p: PersonDetail,
    emails: List<EmailAddressOption>,
    selected: ReplyTarget,
    sending: Boolean,
    hasText: Boolean,
    replyingToEmail: Boolean,
    onSend: () -> Unit,
    onPick: (ReplyTarget) -> Unit,
    onMakeDefault: ((ReplyTarget?) -> Unit)?,
) {
    var menu by remember { mutableStateOf(false) }
    val onPrimary = MaterialTheme.colorScheme.onPrimary
    val choices = p.channels.size + p.newChats.size + emails.size
    Row(Modifier.height(48.dp).clip(RoundedCornerShape(24.dp)).background(MaterialTheme.colorScheme.primary),
        verticalAlignment = Alignment.CenterVertically) {
        val enabled = hasText && !sending
        Text(if (sending) "Sending…" else "Send", color = onPrimary.copy(alpha = if (enabled) 1f else 0.55f),
            style = MaterialTheme.typography.labelLarge,
            modifier = Modifier.clickable(enabled = enabled, onClick = onSend).padding(start = 18.dp, end = 12.dp, top = 14.dp, bottom = 14.dp))
        if (choices < 2 && onMakeDefault == null) {
            Spacer(Modifier.width(6.dp))
            return@Row
        }
        Box(Modifier.width(1.dp).height(24.dp).background(onPrimary.copy(alpha = 0.35f)))
        Box {
            Row(Modifier.clickable { menu = true }.padding(start = 8.dp, end = 10.dp, top = 12.dp, bottom = 12.dp),
                verticalAlignment = Alignment.CenterVertically) {
                Box(contentAlignment = Alignment.TopEnd) {
                    NetworkGlyph(if (replyingToEmail) "gmail" else selected.network, 18, onPrimary)
                    if (isDefault(p.defaultChannel, selected)) {
                        Box(Modifier.size(6.dp).clip(CircleShape).background(onPrimary))
                    }
                }
                Icon(Glyphs.ArrowDown, contentDescription = "Choose channel", tint = onPrimary, modifier = Modifier.size(16.dp))
            }
            DropdownMenu(expanded = menu, onDismissRequest = { menu = false }) {
                Text("Send on", style = MaterialTheme.typography.labelMedium, color = MaterialTheme.colorScheme.onSurfaceVariant,
                    modifier = Modifier.padding(horizontal = 12.dp, vertical = 4.dp))
                @Composable
                fun Entry(target: ReplyTarget, label: String, detail: String?, enabled: Boolean = true) {
                    val chosen = when {
                        target is ReplyTarget.Existing && selected is ReplyTarget.Existing -> target.channel.id == selected.channel.id
                        target is ReplyTarget.Email && selected is ReplyTarget.Email -> target.option.address == selected.option.address
                        target is ReplyTarget.New && selected is ReplyTarget.New -> target.network == selected.network
                        else -> false
                    }
                    val isDef = isDefault(p.defaultChannel, target)
                    DropdownMenuItem(
                        enabled = enabled,
                        leadingIcon = { NetworkGlyph(target.network, 18) },
                        text = {
                            Column {
                                Text(label + if (chosen) "  ✓" else "", maxLines = 1, overflow = TextOverflow.Ellipsis)
                                if (!detail.isNullOrBlank()) Text(detail, style = MaterialTheme.typography.bodySmall,
                                    color = MaterialTheme.colorScheme.onSurfaceVariant, maxLines = 1, overflow = TextOverflow.Ellipsis)
                            }
                        },
                        // Make default (views.md "Reply channel"): a pin on 1:1 and email entries.
                        trailingIcon = if (onMakeDefault != null && target !is ReplyTarget.New) {
                            {
                                IconButton(onClick = { menu = false; onMakeDefault(if (isDef) null else target) }) {
                                    Icon(Glyphs.Pin, contentDescription = if (isDef) "Default (tap to clear)" else "Make default",
                                        tint = if (isDef) MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.onSurfaceVariant.copy(alpha = 0.5f),
                                        modifier = Modifier.size(18.dp))
                                }
                            }
                        } else null,
                        onClick = { menu = false; onPick(target) },
                    )
                }
                // Email goes by address, not by thread (views.md "Reply channel").
                for (c in p.channels.filter { emails.isEmpty() || it.kind != "email_thread" }) Entry(ReplyTarget.Existing(c), replyLabel(p, ReplyTarget.Existing(c)), null)
                for (e in emails) {
                    val t = ReplyTarget.Email(e)
                    Entry(t, replyLabel(p, t), e.defaultAccount.takeIf { it.isNotBlank() }?.let { "from $it" })
                }
                for (o in p.newChats) {
                    Entry(ReplyTarget.New(o), replyLabel(p, ReplyTarget.New(o)), if (o.available) o.handle else o.reason, enabled = o.available)
                }
                if (onMakeDefault != null && p.defaultChannel != null) {
                    HorizontalDivider()
                    DropdownMenuItem(text = { Text("Clear default") }, onClick = { menu = false; onMakeDefault(null) })
                }
            }
        }
    }
}

/** "WhatsApp", "WhatsApp · Nadja" when the person has several 1:1s on one network, "Telegram · new chat", "Email · nadja@…". */
@Composable
private fun replyLabel(p: PersonDetail, t: ReplyTarget): String {
    val accounts = LocalAccounts.current
    return when (t) {
        is ReplyTarget.New -> networkWithAccount(accounts, t.network, t.option.accountId) + " · new chat"
        is ReplyTarget.Email -> "Email · ${t.option.address}"
        is ReplyTarget.Existing -> {
            val c = p.channels.firstOrNull { it.id == t.channel.id } ?: t.channel
            // With several accounts on a network, the account names the channel (views.md).
            val several = p.channels.count { it.network == c.network && it.accountId == c.accountId } > 1
            networkWithAccount(accounts, c.network, c.accountId) + if (several && c.title.isNotBlank()) " · ${c.title}" else ""
        }
    }
}
