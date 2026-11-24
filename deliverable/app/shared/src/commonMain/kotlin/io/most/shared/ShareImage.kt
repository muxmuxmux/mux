package io.most.shared

import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxScope
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Switch
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.runtime.withFrameNanos
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.drawWithContent
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.layer.GraphicsLayer
import androidx.compose.ui.graphics.layer.drawLayer
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp

// Sharing a picture of the Graph page or the Map (graph.md "Sharing a picture"): the view as it is,
// with the most logo mark and wordmark and a small footer, to the phone's share sheet.

/** Shares a picture: one cache file, overwritten each time, handed over as a content:// link. */
@Composable
expect fun rememberImageSharer(onError: (String) -> Unit): (image: ImageBitmap, title: String) -> Unit

/** Records what a view draws into [layer], so it can be turned into a picture. */
fun Modifier.recordInto(layer: GraphicsLayer): Modifier = drawWithContent {
    layer.record { this@drawWithContent.drawContent() }
    drawLayer(layer)
}

/** Where the branding sits on a shared picture (graph.md "Sharing a picture"). */
object ShareBrand {
    const val Wordmark = "most"
    const val Footer = "Made with most · on-device"
    val WordmarkAlignment = Alignment.TopStart
    val FooterAlignment = Alignment.BottomCenter
}

/** The branding drawn over a view while it is being shared. */
@Composable
fun BoxScope.ShareBranding() {
    Row(Modifier.align(ShareBrand.WordmarkAlignment).padding(12.dp)
        .background(Color.White.copy(alpha = 0.9f), RoundedCornerShape(12.dp)).padding(horizontal = 10.dp, vertical = 6.dp),
        verticalAlignment = Alignment.CenterVertically) {
        Image(MostLogo, contentDescription = null, modifier = Modifier.size(24.dp))
        Text("  " + ShareBrand.Wordmark, color = Color.Black, fontWeight = FontWeight.SemiBold, fontSize = 18.sp)
    }
    Text(ShareBrand.Footer, color = Color.Black.copy(alpha = 0.7f), fontSize = 11.sp,
        modifier = Modifier.align(ShareBrand.FooterAlignment).padding(8.dp)
            .background(Color.White.copy(alpha = 0.8f), RoundedCornerShape(8.dp)).padding(horizontal = 8.dp, vertical = 3.dp))
}

/** The state of sharing a view: whether the branding shows, names are hidden, and the preview. */
class ShareState {
    var open by mutableStateOf(false)
    var branding by mutableStateOf(false)
    var hideNames by mutableStateOf(false)
    var preview by mutableStateOf<ImageBitmap?>(null)
}

/**
 * The share step: a preview of the view as it will be shared, a Hide names switch, a plain warning
 * that the picture shows people's pictures and names, and Share. [layer] records the view.
 */
@Composable
fun ShareStep(state: ShareState, layer: GraphicsLayer, title: String, onError: (String) -> Unit) {
    if (!state.open) return
    val share = rememberImageSharer(onError)
    // A preview with the branding, taken again when Hide names changes.
    LaunchedEffect(state.hideNames) {
        state.branding = true
        withFrameNanos { }
        withFrameNanos { }
        state.preview = runCatching { layer.toImageBitmap() }.getOrNull()
        state.branding = false
    }
    AlertDialog(onDismissRequest = { state.open = false; state.preview = null },
        title = { Text("Share a picture") },
        text = {
            Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                state.preview?.let {
                    Image(it, contentDescription = "Preview", contentScale = ContentScale.Fit,
                        modifier = Modifier.fillMaxWidth().heightIn(max = 280.dp))
                } ?: Text("Preparing…")
                Text("The picture shows people's pictures" + if (state.hideNames) "." else " and names.",
                    style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                Row(verticalAlignment = Alignment.CenterVertically) {
                    Text("Hide names", modifier = Modifier.weight(1f))
                    Switch(checked = state.hideNames, onCheckedChange = { state.hideNames = it })
                }
            }
        },
        confirmButton = {
            TextButton(enabled = state.preview != null, onClick = {
                state.preview?.let { share(it, title) }
                state.open = false
                state.preview = null
            }) { Text("Share") }
        },
        dismissButton = { TextButton(onClick = { state.open = false; state.preview = null }) { Text("Cancel") } })
}

/** Lays a view out with its branding while a share is being prepared. */
@Composable
fun ShareFrame(state: ShareState, layer: GraphicsLayer, modifier: Modifier, content: @Composable BoxScope.() -> Unit) {
    Box(modifier.recordInto(layer)) {
        content()
        if (state.branding) ShareBranding()
    }
}
