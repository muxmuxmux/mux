package io.most.shared

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue

internal const val ChangelogTitle = "Changelog"

internal data class ReleaseVersion(val major: Int, val minor: Int, val patch: Int) : Comparable<ReleaseVersion> {
    val label: String get() = "$major.$minor.$patch"

    override fun compareTo(other: ReleaseVersion): Int =
        compareValuesBy(this, other, ReleaseVersion::major, ReleaseVersion::minor, ReleaseVersion::patch)

    companion object {
        private val version = Regex("(0|[1-9][0-9]*)\\.(0|[1-9][0-9]*)\\.(0|[1-9][0-9]*)")

        fun parse(value: String?): ReleaseVersion? {
            val parts = value?.let { version.matchEntire(it)?.groupValues } ?: return null
            return ReleaseVersion(parts[1].toIntOrNull() ?: return null,
                parts[2].toIntOrNull() ?: return null, parts[3].toIntOrNull() ?: return null)
        }
    }
}

internal data class ReleaseNote(
    val version: ReleaseVersion,
    val summaries: List<String>,
    val archived: Boolean,
    val date: String? = null,
)

private val releaseMonths = listOf("Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec")
private val releaseDate = Regex("([0-9]{4})-([0-9]{2})-([0-9]{2})")

internal fun releaseDateLabel(value: String?): String? {
    val (_, year, month, day) = value?.let { releaseDate.matchEntire(it)?.groupValues } ?: return null
    val monthNumber = month.toInt()
    val monthName = releaseMonths.getOrNull(monthNumber - 1) ?: return null
    val dayNumber = day.toInt()
    val yearNumber = year.toInt()
    val maxDay = when (monthNumber) {
        2 -> if (yearNumber % 4 == 0 && (yearNumber % 100 != 0 || yearNumber % 400 == 0)) 29 else 28
        4, 6, 9, 11 -> 30
        else -> 31
    }
    if (yearNumber == 0 || dayNumber !in 1..maxDay) return null
    return "$monthName $dayNumber, $year"
}

internal class ReleaseHistory(notes: List<ReleaseNote>) {
    val entries = notes.sortedByDescending { it.version }
    val latest: ReleaseVersion? get() = entries.firstOrNull()?.version

    fun dividerAfter(label: String?): ReleaseVersion? {
        val last = ReleaseVersion.parse(label) ?: return null
        return entries.lastOrNull { it.version > last }?.version
    }
}

/** One local marker for this app installation, shared by its profiles. */
class ReleaseHistoryProgress(
    private val read: () -> String?,
    private val save: (String) -> Unit,
) {
    companion object {
        const val PreferenceKey = "changelog_read_through"
    }

    var readThrough by mutableStateOf(ReleaseVersion.parse(read())?.label)
        private set

    internal fun recordDisplayed(history: ReleaseHistory) {
        val shown = history.latest ?: return
        val stored = ReleaseVersion.parse(read())
        val current = ReleaseVersion.parse(readThrough)
        val previous = listOfNotNull(stored, current).maxOrNull()
        if (previous == null || shown > previous) {
            save(shown.label)
            readThrough = shown.label
        } else {
            readThrough = previous.label
        }
    }
}
