package io.most.shared

import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.Modifier
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp

internal sealed interface ProfileSourceIcon {
    data class Network(val name: String) : ProfileSourceIcon
    data object Local : ProfileSourceIcon
    data object Inferred : ProfileSourceIcon
    data object Evidence : ProfileSourceIcon
}

internal data class ProfileSourceExplanation(
    val icon: ProfileSourceIcon,
    val source: String,
    val explanation: String = "",
)

@Composable
internal fun ProfileFieldGroup(type: String, values: @Composable ColumnScope.() -> Unit) {
    Row(Modifier.fillMaxWidth().padding(vertical = 2.dp)) {
        Text(type, Modifier.width(96.dp).padding(end = 8.dp, top = 10.dp),
            style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
        Column(Modifier.weight(1f), content = values)
    }
}

@Composable
internal fun ProfileFieldValue(
    text: String,
    sourceIcons: List<ProfileSourceIcon> = emptyList(),
    onSources: (() -> Unit)? = null,
    actions: @Composable (ColumnScope.() -> Unit)? = null,
) {
    Row(Modifier.fillMaxWidth().heightIn(min = 42.dp), verticalAlignment = Alignment.CenterVertically) {
        Text(text, Modifier.weight(1f).padding(vertical = 6.dp), style = MaterialTheme.typography.bodyMedium)
        if (onSources != null && sourceIcons.isNotEmpty()) {
            val icons = sourceIcons.distinct()
            Row(Modifier.padding(start = 4.dp).widthIn(min = 48.dp).heightIn(min = 44.dp)
                .semantics { contentDescription = "Sources for $text" }
                .clickable(role = Role.Button, onClickLabel = "Show sources", onClick = onSources)
                .padding(horizontal = 4.dp),
                horizontalArrangement = Arrangement.spacedBy(4.dp, Alignment.End),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                for (mark in icons.take(3)) ProfileEvidenceIcon(mark)
                if (icons.size > 3) Text("+${icons.size - 3}", style = MaterialTheme.typography.labelSmall)
            }
        }
    }
    actions?.let { Column(Modifier.fillMaxWidth(), content = it) }
}

@Composable
private fun ProfileEvidenceIcon(mark: ProfileSourceIcon) {
    when (mark) {
        is ProfileSourceIcon.Network -> NetworkIcon(mark.name, 18)
        else -> Icon(when (mark) {
            ProfileSourceIcon.Local -> MenuGlyphs.Edit
            ProfileSourceIcon.Inferred -> Glyphs.Search
            else -> Glyphs.Contact
        }, contentDescription = null, modifier = Modifier.size(18.dp), tint = MaterialTheme.colorScheme.onSurfaceVariant)
    }
}

@Composable
internal fun ProfileEvidenceItem(source: ProfileSourceExplanation) {
    Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(10.dp), verticalAlignment = Alignment.Top) {
        ProfileEvidenceIcon(source.icon)
        Column(Modifier.weight(1f)) {
            Text(source.source, style = MaterialTheme.typography.bodyMedium)
            if (source.explanation.isNotBlank()) Text(source.explanation, style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant)
        }
    }
}

@Composable
internal fun ProfileEvidenceDialog(
    title: String, value: String, sources: List<ProfileSourceExplanation>, onDismiss: () -> Unit,
) {
    AlertDialog(onDismissRequest = onDismiss, title = { Text("$title sources") }, text = {
        Column(Modifier.heightIn(max = 380.dp).verticalScroll(rememberScrollState()),
            verticalArrangement = Arrangement.spacedBy(10.dp)) {
            Text(value, style = MaterialTheme.typography.titleSmall)
            for (source in sources) ProfileEvidenceItem(source)
        }
    }, confirmButton = { TextButton(onClick = onDismiss) { Text("Close") } })
}


@Composable
internal fun ProfileLanguage(chosen: String?, inferred: ContactLanguage?, identifying: Boolean) {
    val code = chosen ?: inferred?.code
    if (code == null && !identifying) return
    val name = code?.let(::languageName) ?: "Checking recent messages…"
    val source = when {
        chosen != null -> ProfileSourceExplanation(ProfileSourceIcon.Local, "From you", "Chosen in translation settings")
        inferred != null -> ProfileSourceExplanation(ProfileSourceIcon.Inferred, "Recent messages",
            "${inferred.confidence} · ${inferred.agreeing} of ${inferred.sampled} samples")
        else -> null
    }
    var showSource by remember(code) { mutableStateOf(false) }
    Column(Modifier.fillMaxWidth().padding(horizontal = 16.dp)) {
        ProfileFieldGroup("Language") {
            ProfileFieldValue(name, listOfNotNull(source?.icon), onSources = if (source == null) null else ({ showSource = true }))
        }
    }
    if (showSource && source != null) ProfileEvidenceDialog("Language", name, listOf(source)) { showSource = false }
}

@Composable
internal fun ProfileValueAction(icon: ImageVector, label: String, onClick: () -> Unit) {
    IconButton(onClick = onClick) { Icon(icon, contentDescription = label, modifier = Modifier.size(18.dp)) }
}

private val profilePhone = Regex("""[+]?[0-9(). -]{2,50}""")

internal fun profileDialNumber(value: String): String? {
    val input = value.trim()
    if (!profilePhone.matches(input)) return null
    val number = input.filter { it == '+' || it in '0'..'9' }
    return number.takeIf { it.count { ch -> ch in '0'..'9' } in 2..15 }
}

private val profileDate = Regex("""(?:(\d{4})-|--)?(\d{2})-(\d{2})""")

internal fun profileCalendarDay(value: String, today: Long): Long? {
    val parts = profileDate.matchEntire(value.trim())?.groupValues ?: return null
    val year = parts[1].toIntOrNull()
    val month = parts[2].toInt()
    val date = parts[3].toInt()
    if (month !in 1..12 || date !in 1..31 || year == 0) return null
    fun dayIn(year: Int): Long? {
        val day = daysFromCivil(year, month, date)
        return day.takeIf { calendarDateParts(day).month == month }
    }
    if (year != null) return dayIn(year)
    val currentYear = calendarDateParts(today).year
    // An annual date can skip several years around a leap-century boundary.
    return (currentYear..currentYear + 8).firstNotNullOfOrNull { dayIn(it)?.takeIf { day -> day >= today } }
}
