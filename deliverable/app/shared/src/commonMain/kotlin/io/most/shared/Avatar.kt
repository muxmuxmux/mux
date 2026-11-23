package io.most.shared

import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.lerp
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.produceState
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock

/** Decoded avatars by mxc URI, so scrolling the hub does not decode the same picture again. */
private object AvatarCache {
    private const val MAX = 300
    private val mutex = Mutex()
    private val images = LinkedHashMap<String, ImageBitmap?>(64, 0.75f, true)

    suspend fun get(api: Api, uri: String, px: Int): ImageBitmap? {
        mutex.withLock { if (images.containsKey(uri)) return images[uri] }
        val image = api.mediaPath(uri)?.let { loadImageFile(it, px) }
        mutex.withLock {
            images[uri] = image
            if (images.size > MAX) images.remove(images.keys.first())
        }
        return image
    }
}

/**
 * A round avatar: the picture the network provides when there is one, otherwise the first letter of
 * the title. The badge shows the network's glyph in a small neutral circle (views.md "Network
 * branding"); an empty network shows no badge.
 */
@Composable
fun Avatar(title: String, network: String, avatarUri: String = "", api: Api? = null, size: Int = 44) {
    val image by produceState<ImageBitmap?>(null, avatarUri) {
        value = if (api != null && avatarUri.isNotBlank()) AvatarCache.get(api, avatarUri, size * 3) else null
    }
    Box(contentAlignment = Alignment.BottomEnd) {
        Box(
            Modifier.size(size.dp).clip(CircleShape).background(MaterialTheme.colorScheme.secondaryContainer),
            contentAlignment = Alignment.Center,
        ) {
            val img = image
            if (img != null) {
                Image(img, contentDescription = title, contentScale = ContentScale.Crop, modifier = Modifier.size(size.dp))
            } else {
                Text(title.firstOrNull { it.isLetterOrDigit() }?.uppercase() ?: "?", fontSize = (size / 2.4).sp, fontWeight = FontWeight.Bold)
            }
        }
        if (network.isNotBlank()) {
            val badge = (size * 0.42f).coerceAtLeast(14f)
            Box(
                Modifier.offset(x = (badge * 0.18f).dp, y = (badge * 0.12f).dp).size(badge.dp).clip(CircleShape)
                    .background(MaterialTheme.colorScheme.surface)
                    .padding((badge * 0.1f).dp).clip(CircleShape)
                    .background(MaterialTheme.colorScheme.surfaceVariant),
                contentAlignment = Alignment.Center,
            ) {
                Icon(networkGlyph(network), contentDescription = networkLabel(network),
                    tint = glyphTint(network), modifier = Modifier.size((badge * 0.62f).dp))
            }
        }
    }
}

/** The badge glyph's tint: the network's colour, muted toward the neutral text colour. */
@Composable
private fun glyphTint(network: String): Color {
    val neutral = MaterialTheme.colorScheme.onSurfaceVariant
    val brand = networkColor(network)
    return if (brand == networkColor("")) neutral else lerp(neutral, brand, 0.7f)
}
