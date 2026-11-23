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
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.rememberCoroutineScope
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.debounce
import kotlinx.coroutines.flow.mapLatest
import kotlinx.coroutines.launch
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
    onSchedule: (suspend (text: String, dueTs: Long) -> Unit)? = null,
    translate: TranslateSend? = null,
    onSentInMode: () -> Unit = {},
    api: Api? = null,
) = ReplyComposer(p.channels, p.newChats, selected, sending, onPick, draft, onDraft, onSend, extraEntries, leading,
    emails, subject, onSubject, emailReply, onCancelEmailReply, p.defaultChannel, onMakeDefault, contextBar,
    onSchedule, translate, onSentInMode, api)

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
    /** Schedules [text] for a time (send-later mode); null when the target can't be scheduled. */
    onSchedule: (suspend (text: String, dueTs: Long) -> Unit)? = null,
    /** The conversation's translate-and-send (translate mode); null when not offered. */
    translate: TranslateSend? = null,
    /** After translate mode sent: the caller scrolls to the newest message. */
    onSentInMode: () -> Unit = {},
    /** For translate mode's live preview (the item-text state). */
    api: Api? = null,
) {
    val p = PersonDetail(id = 0, channels = channels, newChats = newChats, defaultChannel = defaultChannel)
    val scope = rememberCoroutineScope()
    var modeError by remember { mutableStateOf<String?>(null) }
    var modeBusy by remember { mutableStateOf(false) }
    // Send later mode (views.md "Composer"): the chosen time, and whether the picker is open.
    var laterAt by remember { mutableStateOf<Long?>(null) }
    var pickingTime by remember { mutableStateOf(false) }
    if (onSchedule == null && laterAt != null) laterAt = null
    if (pickingTime) {
        SendTimePicker(initialMillis = laterAt, onDismiss = { pickingTime = false }, onPicked = { laterAt = it; pickingTime = false })
    }
    // Translate mode: the target language and a live preview of the draft's translation, from G's
    // engine. Only a Ready preview may be sent (views.md "Composer").
    val tr = LanguageTools.translation
    val st = api?.itemTextState
    var translateTo by remember { mutableStateOf<String?>(null) }
    // The source language: an explicit choice is never overridden by detection; null = detect.
    var translateFrom by remember { mutableStateOf<String?>(null) }
    var preview by remember { mutableStateOf<TranslatePreview?>(null) }
    var previewAttempt by remember { mutableStateOf(0) }
    val draftNow = androidx.compose.runtime.rememberUpdatedState(draft)
    LaunchedEffect(translateTo, translateFrom, previewAttempt) {
        val to = translateTo ?: return@LaunchedEffect
        val texts = st ?: return@LaunchedEffect
        preview = null
        @OptIn(kotlinx.coroutines.FlowPreview::class, kotlinx.coroutines.ExperimentalCoroutinesApi::class)
        androidx.compose.runtime.snapshotFlow { draftNow.value.trim() }
            .debounce(300)
            .mapLatest { text -> if (text.isEmpty()) null else texts.translatePreview(text, to, translateFrom) }
            .collect { preview = it }
    }

    // Send, in whichever mode is on.
    fun sendNow() {
        val due = laterAt
        val to = translateTo
        when {
            due != null && onSchedule != null -> {
                val text = draft.trim()
                modeBusy = true
                scope.launch {
                    try { onSchedule(text, due); onDraft(""); laterAt = null; modeError = null }
                    catch (e: Exception) { e.rethrowCancellation(); modeError = e.message ?: "Could not schedule it" }
                    finally { modeBusy = false }
                }
            }
            to != null && translate != null -> {
                val original = draft.trim()
                // Only a Ready preview of exactly this draft is sent; never the original by mistake.
                val ready = preview as? TranslatePreview.Ready ?: return
                modeBusy = true
                scope.launch {
                    try {
                        translate.confirm(ready.text, original, ready.from, ready.to, always = false)
                        onDraft(""); preview = null; modeError = null
                        onSentInMode()
                    } catch (e: Exception) { e.rethrowCancellation(); modeError = e.message ?: "Could not send it" }
                    finally { modeBusy = false }
                }
            }
            else -> onSend()
        }
    }

    val modeEntries = buildList {
        if (onSchedule != null) add(ComposerEntry("Send later…", Glyphs.Clock) { translateTo = null; pickingTime = true })
        if (translate != null && api != null && tr.available) {
            add(ComposerEntry("Translate…", Glyphs.Translate) {
                laterAt = null
                // The conversation's stored pair is the default: Always, then the last pair picked here.
                val (f, t) = translate.startPair()
                translateFrom = f?.ifBlank { null }
                translateTo = t?.ifBlank { null } ?: "en"
            })
            // G's other entries (such as Stop translating); its own "Translate and send…" is this mode now.
            addAll(translate.entries().drop(1))
        }
        addAll(extraEntries)
    }

    Surface(tonalElevation = 2.dp, shadowElevation = 4.dp, color = MaterialTheme.colorScheme.surface) {
        Column(Modifier.fillMaxWidth().padding(horizontal = 6.dp, vertical = 3.dp).animateContentSize()) {
            contextBar()
            emailReply?.let { r ->
                ComposeContextBar("Replying to: ${r.subject.ifBlank { "(no subject)" }}", r.label, onCancelEmailReply)
            }
            laterAt?.let { due ->
                ModeBar(Glyphs.Clock, "Send ${friendlyTime(due, MinuteClock.now)} · ${exactTime(due)}", "Tap to change the time",
                    onClick = { pickingTime = true }, onClose = { laterAt = null })
            }
            translateTo?.let { to ->
                var langMenu by remember { mutableStateOf(false) }
                var askDownload by remember { mutableStateOf<List<String>?>(null) }
                val p0 = preview
                val line = when {
                    st?.translationDownload != null -> "Downloading ${modelsPhrase(st.translationDownload ?: emptyList())}…"
                    draft.isBlank() -> "Type a message to see its translation"
                    p0 == null -> "Translating…"
                    p0 is TranslatePreview.Ready -> p0.text
                    p0 is TranslatePreview.NeedsModels -> "Needs the ${modelsPhrase(p0.langs)}. Tap Download."
                    p0 is TranslatePreview.Failed -> p0.reason
                    else -> ""
                }
                Box {
                    // "Slovak → English", or "Detected English → Slovak" while the source is detected.
                    val from = translateFrom
                    val shownFrom = from ?: (p0 as? TranslatePreview.Ready)?.from ?: (p0 as? TranslatePreview.NeedsModels)?.from
                    // An explicit pair that is the conversation's stored one uses G's label for it.
                    val stored = translate?.takeIf { from != null && it.startPair() == (from to to) }?.pairLabel()
                    val pair = stored ?: ((if (from == null) "Detect" + (shownFrom?.let { " (${languageName(it)})" } ?: "") else languageName(from)) +
                        " → " + languageName(to))
                    ModeBar(Glyphs.Translate, "Translate $pair", line,
                        onClick = { langMenu = true }, onClose = { translateTo = null; preview = null })
                    DropdownMenu(expanded = langMenu, onDismissRequest = { langMenu = false }) {
                        if (p0 is TranslatePreview.NeedsModels) {
                            DropdownMenuItem(text = { Text("Download…") }, onClick = { langMenu = false; askDownload = p0.langs })
                            HorizontalDivider()
                        }
                        val langs = availableTargets().sortedBy { languageName(it) }
                        Text("From", style = MaterialTheme.typography.labelMedium, color = MaterialTheme.colorScheme.onSurfaceVariant,
                            modifier = Modifier.padding(horizontal = 12.dp, vertical = 4.dp))
                        DropdownMenuItem(text = { Text("Detect automatically" + if (from == null) "  ✓" else "") },
                            onClick = { langMenu = false; translateFrom = null })
                        for (l in langs) {
                            DropdownMenuItem(text = { Text(languageName(l) + if (from == l) "  ✓" else "") },
                                onClick = { langMenu = false; translateFrom = l; translate?.picked(l, null) })
                        }
                        HorizontalDivider()
                        Text("To", style = MaterialTheme.typography.labelMedium, color = MaterialTheme.colorScheme.onSurfaceVariant,
                            modifier = Modifier.padding(horizontal = 12.dp, vertical = 4.dp))
                        for (l in langs) {
                            DropdownMenuItem(text = { Text(languageName(l) + if (to == l) "  ✓" else "") },
                                onClick = { langMenu = false; translateTo = l; translate?.picked(null, l) })
                        }
                    }
                }
                // Models download only after the user's tap and a confirmation naming them (views.md).
                val dl = askDownload
                if (dl != null && st != null) {
                    TranslationModelDialog(st, dl, onDismiss = { askDownload = null }, onInstalled = { askDownload = null; previewAttempt++ })
                }
            }
            modeError?.let { Text(it, color = MaterialTheme.colorScheme.error, style = MaterialTheme.typography.bodySmall,
                modifier = Modifier.padding(horizontal = 8.dp)) }
            // The toolbar: attachment, emoji and voice icons above the field, which keeps the full width.
            Row(
                // Bounded width, so the toolbar can tell which icons fit and overflow the rest into "+".
                Modifier.fillMaxWidth().heightIn(min = 32.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) { leading() }
            if (selected is ReplyTarget.Email && emailReply == null) {
                RoundedField(subject, onSubject, "Subject", Modifier.fillMaxWidth().padding(bottom = 4.dp), singleLine = true)
            }
            Row(verticalAlignment = Alignment.Bottom) {
                RoundedField(draft, onDraft, "Message", Modifier.weight(1f))
                Spacer(Modifier.width(6.dp))
                SendButton(p, emails, selected, sending || modeBusy, (if (translateTo != null) preview is TranslatePreview.Ready else draft.isNotBlank()), emailReply != null, ::sendNow, onPick,
                    onMakeDefault, modeEntries, later = laterAt != null)
            }
        }
    }
}

/** A mode's bar above the field (send later, translate): an icon, a title, a line, and ×. */
@Composable
private fun ModeBar(icon: ImageVector, title: String, line: String, onClick: () -> Unit, onClose: () -> Unit) {
    Row(Modifier.fillMaxWidth().padding(horizontal = 4.dp, vertical = 2.dp).clip(RoundedCornerShape(10.dp))
        .background(MaterialTheme.colorScheme.secondaryContainer).clickable(onClick = onClick).padding(start = 10.dp),
        verticalAlignment = Alignment.CenterVertically) {
        Icon(icon, contentDescription = null, modifier = Modifier.size(18.dp), tint = MaterialTheme.colorScheme.onSecondaryContainer)
        Column(Modifier.weight(1f).padding(horizontal = 8.dp, vertical = 4.dp)) {
            Text(title, style = MaterialTheme.typography.labelLarge, color = MaterialTheme.colorScheme.onSecondaryContainer)
            Text(line, style = MaterialTheme.typography.bodySmall, maxLines = 3, overflow = TextOverflow.Ellipsis,
                color = MaterialTheme.colorScheme.onSecondaryContainer)
        }
        IconButton(onClick = onClose, modifier = Modifier.size(36.dp)) {
            Icon(Glyphs.Close, contentDescription = "Cancel", modifier = Modifier.size(16.dp))
        }
    }
}

/** A rounded, borderless text field on a raised container. */
@Composable
private fun RoundedField(value: String, onValue: (String) -> Unit, placeholder: String, modifier: Modifier, singleLine: Boolean = false) {
    // A compact field (views.md "Composer"): 10 dp vertical padding instead of a 56 dp text field.
    val style = MaterialTheme.typography.bodyLarge.copy(color = MaterialTheme.colorScheme.onSurface)
    androidx.compose.foundation.text.BasicTextField(
        value = value, onValueChange = onValue, singleLine = singleLine, maxLines = if (singleLine) 1 else 6,
        textStyle = style, cursorBrush = androidx.compose.ui.graphics.SolidColor(MaterialTheme.colorScheme.primary),
        modifier = modifier.animateContentSize(),
        decorationBox = { inner ->
            Box(Modifier.clip(RoundedCornerShape(20.dp)).background(MaterialTheme.colorScheme.surfaceContainerHigh)
                .padding(horizontal = 14.dp, vertical = 10.dp)) {
                if (value.isEmpty()) Text(placeholder, style = style, color = MaterialTheme.colorScheme.onSurfaceVariant)
                inner()
            }
        },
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
    modeEntries: List<ComposerEntry> = emptyList(),
    later: Boolean = false,
) {
    var menu by remember { mutableStateOf(false) }
    val onPrimary = MaterialTheme.colorScheme.onPrimary
    val choices = p.channels.size + p.newChats.size + emails.size
    Row(Modifier.height(42.dp).clip(RoundedCornerShape(21.dp)).background(MaterialTheme.colorScheme.primary),
        verticalAlignment = Alignment.CenterVertically) {
        val enabled = hasText && !sending
        // In send-later mode the button shows a clock and "Later" (views.md "Composer").
        Row(Modifier.clickable(enabled = enabled, onClick = onSend).padding(start = 16.dp, end = 10.dp, top = 10.dp, bottom = 10.dp),
            verticalAlignment = Alignment.CenterVertically) {
            if (later) {
                Icon(Glyphs.Clock, contentDescription = null, tint = onPrimary, modifier = Modifier.size(16.dp))
                Spacer(Modifier.width(4.dp))
            }
            Text(if (sending) "Sending…" else if (later) "Later" else "Send", color = onPrimary.copy(alpha = if (enabled) 1f else 0.55f),
                style = MaterialTheme.typography.labelLarge)
        }
        if (choices < 2 && onMakeDefault == null && modeEntries.isEmpty()) {
            Spacer(Modifier.width(6.dp))
            return@Row
        }
        Box(Modifier.width(1.dp).height(24.dp).background(onPrimary.copy(alpha = 0.35f)))
        Box {
            Row(Modifier.clickable { menu = true }.padding(start = 8.dp, end = 10.dp, top = 12.dp, bottom = 12.dp),
                verticalAlignment = Alignment.CenterVertically) {
                Box(contentAlignment = Alignment.TopEnd) {
                    NetworkIconChip(if (replyingToEmail) "gmail" else selected.network, 22)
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
                        leadingIcon = { NetworkIcon(target.network, 18) },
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
                // Send later…, Translate… and the other features' entries (views.md "Composer").
                if (modeEntries.isNotEmpty()) HorizontalDivider()
                for (x in modeEntries) {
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
