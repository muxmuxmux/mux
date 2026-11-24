package io.most.shared

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.requiredSize
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Shape
import androidx.compose.ui.graphics.lerp
import androidx.compose.ui.graphics.luminance
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp

/**
 * The one switch between the colour network icons and the one-colour ones (views.md "Network
 * branding"). [DEFAULT] is the look a fresh install has; Settings → Appearance changes [colour] and
 * stores the choice in the core's prefs.
 */
object NetworkLogos {
    const val DEFAULT = true
    const val PREF = "appearance.network_icons"
    var colour by mutableStateOf(DEFAULT)

    /** Reads the stored choice ("colour" or "mono"); an unset pref keeps [DEFAULT]. */
    suspend fun load(api: Api) {
        try { colour = colourFromPref(api.prefs()[PREF]) } catch (e: Exception) { e.rethrowCancellation() }
    }

    suspend fun set(api: Api, on: Boolean) {
        colour = on
        try { api.setPref(0, PREF, if (on) "colour" else "mono") } catch (e: Exception) { e.rethrowCancellation() }
    }

    fun colourFromPref(value: String?): Boolean = when (value) {
        "colour" -> true
        "mono" -> false
        else -> DEFAULT
    }
}

/**
 * How a network's icon is coloured while the colour icons are on: the mark in [mark] on [background]
 * (or on [gradient] when it has one). An [encircled] mark is itself a filled disc with the symbol cut
 * out (Telegram, Google Messages, GitHub): in a circle it is drawn whole in the brand colour on white,
 * which is the brand's own logo.
 */
data class NetworkColours(
    val background: Color,
    val mark: Color = Color.White,
    val gradient: List<Color> = emptyList(),
    val encircled: Boolean = false,
)

/** The Simple Icons slug of a network that has a real mark, or null. */
fun simpleIconsSlug(network: String): String? = when (network) {
    "gmessages" -> "googlemessages"
    "whatsapp", "telegram", "messenger", "instagram", "signal", "discord", "reddit", "x", "github", "gmail" -> network
    else -> null
}

private val InstagramGradient = listOf(Color(0xFFFFDC80), Color(0xFFF77737), Color(0xFFE1306C), Color(0xFFC13584), Color(0xFF833AB4))

/**
 * A network's colours (views.md "Network branding"): the brand colour from Simple Icons where the mark
 * comes from there, a chosen colour for the app's own glyphs, and null for the generic glyph, which
 * stays neutral.
 */
fun networkColours(network: String): NetworkColours? {
    simpleIconsSlug(network)?.let { slug ->
        val hex = BrandMarks.hex[slug] ?: return null
        return when (slug) {
            "instagram" -> NetworkColours(hex, gradient = InstagramGradient)
            "telegram", "googlemessages", "github" -> NetworkColours(hex, encircled = true)
            else -> NetworkColours(hex)
        }
    }
    return when (network) {
        "linkedin" -> NetworkColours(Color(0xFF0A66C2))
        "slack" -> NetworkColours(Color(0xFF4A154B))
        // Bitchat's own look: terminal green on black.
        "bitchat" -> NetworkColours(Color(0xFF0B0B0B), mark = Color(0xFF39D353))
        "email", "imap" -> NetworkColours(Color(0xFFEA4335))
        "androidcalllog" -> NetworkColours(Color(0xFF34A853))
        "androidcalendar", "maccalendar", "gcal" -> NetworkColours(Color(0xFF4285F4))
        "androidcontacts", "maccontacts", "qrcontacts" -> NetworkColours(Color(0xFF546E7A))
        "marketplace" -> NetworkColours(Color(0xFF0866FF))
        else -> null
    }
}

/**
 * The background a brand colour gets on the current theme: near-black brands (X, GitHub, Slack,
 * Bitchat) are lifted a little on a dark theme, so the tile does not vanish into the surface.
 */
fun brandBackgroundOn(brand: Color, darkTheme: Boolean): Color =
    if (darkTheme && brand.luminance() < 0.03f) lerp(brand, Color.White, 0.2f) else brand

/**
 * A network's icon as a filled [shape] of [size]: the brand colour with the mark in white. The generic
 * glyph has no brand and sits in the neutral surface colour.
 */
@Composable
fun NetworkTile(network: String, size: Dp, shape: Shape = CircleShape, markFraction: Float = 0.6f,
    selected: Boolean = false, contentDescription: String? = networkLabel(network)) {
    val colours = networkColours(network)
    val dark = MaterialTheme.colorScheme.surface.luminance() < 0.5f
    var mod = Modifier.size(size).clip(shape)
    mod = when {
        colours == null -> mod.background(MaterialTheme.colorScheme.surfaceVariant)
        colours.encircled && shape == CircleShape -> mod.background(Color.White)
        colours.gradient.isNotEmpty() -> mod.background(Brush.linearGradient(colours.gradient,
            start = Offset(0f, Float.POSITIVE_INFINITY), end = Offset(Float.POSITIVE_INFINITY, 0f)))
        else -> mod.background(brandBackgroundOn(colours.background, dark))
    }
    // Selected: an accent ring with a thin surface gap inside it, visible on any brand colour.
    if (selected) mod = mod.border(2.dp, MaterialTheme.colorScheme.primary, shape).padding(2.dp)
        .border(1.5.dp, MaterialTheme.colorScheme.surface, shape)
    if (contentDescription != null) mod = mod.semantics { this.contentDescription = contentDescription }
    Box(mod, contentAlignment = Alignment.Center) {
        when {
            colours == null -> Icon(networkGlyph(network), contentDescription = null, tint = MaterialTheme.colorScheme.onSurface,
                modifier = Modifier.size(size * markFraction))
            // The whole disc in the brand colour, a hair larger than the clip so no white edge shows.
            colours.encircled && shape == CircleShape -> Icon(networkGlyph(network), contentDescription = null,
                tint = brandBackgroundOn(colours.background, dark), modifier = Modifier.requiredSize(size * 1.06f))
            else -> Icon(networkGlyph(network), contentDescription = null, tint = colours.mark, modifier = Modifier.size(size * markFraction))
        }
    }
}

/** What an avatar's badge shows: one network's icon, or the several-channels badge when [channels] > 1. */
data class AvatarBadge(val network: String, val channels: Int = 1) {
    val many: Boolean get() = channels > 1
}

/**
 * A hub row's avatar badge (views.md "Hub list"): a row on more than one channel or network shows the
 * several-channels badge; otherwise the network of its latest item.
 */
fun avatarBadgeOf(thread: Thread): AvatarBadge {
    val networks = thread.networks.filter { it.isNotBlank() }.distinct()
    val channels = maxOf(thread.conversationIds.distinct().size, networks.size)
    return AvatarBadge(thread.previewNetwork.ifBlank { networks.firstOrNull().orEmpty() }, channels.coerceAtLeast(1))
}

/** The several-channels badge's description, "3 channels". */
fun channelsLabel(channels: Int): String = if (channels == 1) "1 channel" else "$channels channels"

/** The several-channels badge: the layers glyph in a neutral circle, described as "N channels". */
@Composable
fun ManyChannelsBadge(channels: Int, size: Dp) {
    val label = channelsLabel(channels)
    val bg = if (NetworkLogos.colour) MaterialTheme.colorScheme.inverseSurface else MaterialTheme.colorScheme.surfaceVariant
    val fg = if (NetworkLogos.colour) MaterialTheme.colorScheme.inverseOnSurface else MaterialTheme.colorScheme.onSurface
    Box(Modifier.size(size).clip(CircleShape).background(bg).semantics { contentDescription = label }, contentAlignment = Alignment.Center) {
        Icon(Glyphs.Layers, contentDescription = null, tint = fg, modifier = Modifier.size(size * 0.62f))
    }
}
