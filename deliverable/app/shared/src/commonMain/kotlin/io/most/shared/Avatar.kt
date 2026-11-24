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

/** A person's decoded picture, from the same cache the round avatars use; null with no picture. */
suspend fun avatarBitmap(api: Api, uri: String, px: Int): ImageBitmap? = if (uri.isBlank()) null else AvatarCache.get(api, uri, px)

/**
 * A round avatar: the picture the network provides when there is one, otherwise the first letter of
 * the title. The badge at its foot shows the network's icon (views.md "Network branding"), or, when
 * the row spans [channels] > 1, the several-channels badge; an empty network shows no badge. A thin
 * ring in the surface colour separates the badge from the picture.
 */
@Composable
fun Avatar(title: String, network: String, avatarUri: String = "", api: Api? = null, size: Int = 44, channels: Int = 1) {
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
        if (channels > 1 || network.isNotBlank()) {
            val badge = (size * 0.42f).coerceAtLeast(14f)
            val ring = (badge * 0.1f).coerceAtLeast(1.5f)
            Box(
                Modifier.offset(x = (badge * 0.18f).dp, y = (badge * 0.12f).dp).size(badge.dp).clip(CircleShape)
                    .background(MaterialTheme.colorScheme.surface)
                    .padding(ring.dp),
                contentAlignment = Alignment.Center,
            ) {
                val inner = (badge - 2 * ring).dp
                when {
                    channels > 1 -> ManyChannelsBadge(channels, inner)
                    NetworkLogos.colour -> NetworkTile(network, inner)
                    else -> Box(Modifier.size(inner).clip(CircleShape).background(MaterialTheme.colorScheme.surfaceVariant),
                        contentAlignment = Alignment.Center) {
                        NetworkIcon(network, (badge * 0.62f).toInt())
                    }
                }
            }
        }
    }
}
