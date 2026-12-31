package io.most.shared

import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable

@Serializable
enum class PinLayout(val label: String) {
    @SerialName("avatar_strip") AvatarStrip("Avatar strip"),
    @SerialName("pinned_rows") PinnedRows("Pinned rows"),
}

@Serializable
enum class PinAvatarSize(val label: String) {
    @SerialName("standard") Standard("Standard"),
    @SerialName("compact") Compact("Compact"),
}

@Serializable
enum class PinShortcutCategory(val label: String) {
    @SerialName("nearby") Nearby("Nearby"),
    @SerialName("online") Online("Online and live location"),
    @SerialName("stories") Stories("Stories and statuses"),
    @SerialName("activity") Activity("Activity"),
}

@Serializable
data class PinPreferences(
    val layout: PinLayout = PinLayout.AvatarStrip,
    val avatarSize: PinAvatarSize = PinAvatarSize.Standard,
    val categories: List<PinShortcutCategory> = PinShortcutCategory.entries.toList(),
    val hiddenCategories: Set<PinShortcutCategory> = emptySet(),
) {
    fun moved(category: PinShortcutCategory, delta: Int): PinPreferences {
        val from = categories.indexOf(category)
        val to = from + delta
        if (from < 0 || to !in categories.indices || from == to) return this
        return copy(categories = categories.toMutableList().apply { add(to, removeAt(from)) })
    }

    fun encode(): String = MostJson.encodeToString(serializer(), this)

    companion object {
        fun decode(value: String?): PinPreferences {
            if (value.isNullOrBlank()) return PinPreferences()
            val saved = try {
                MostJson.decodeFromString(serializer(), value)
            } catch (_: IllegalArgumentException) {
                return PinPreferences()
            }
            return saved.copy(categories = (saved.categories + PinShortcutCategory.entries).distinct())
        }
    }
}

/** Separates loaded strip pins, with support for an older snapshot that still stores pins inline. */
internal fun inboxPinRows(
    rows: List<Thread>, separatePins: List<Thread>, pinsInActivityOrder: Boolean,
): Pair<List<Thread>, List<Thread>> {
    if (pinsInActivityOrder) return separatePins to rows
    val (inlinePins, chatRows) = rows.partition { it.pinned }
    return (separatePins + inlinePins).distinctBy { it.id } to chatRows
}
