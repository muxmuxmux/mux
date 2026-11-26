package io.most.shared

import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.PathEffect
import androidx.compose.ui.graphics.drawscope.DrawScope
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.text.TextLayoutResult
import androidx.compose.ui.text.TextMeasurer
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.drawText
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.IntOffset
import androidx.compose.ui.unit.IntSize
import androidx.compose.ui.unit.sp
import kotlin.math.roundToInt

/** One drawable group. All members stay in the group, even when only a few faces fit in its preview. */
internal class MapMarkerVisual(val group: MapMarkerGroup, private val close: Boolean, thumb: Float, val density: Float) {
    val people = group.people
    private val peopleLimit = if (close) 3 else 12
    val visiblePeople = people?.people.orEmpty().take(peopleLimit)
    val face = blobFaceDp(visiblePeople.size) * density
    private val pitch = if (visiblePeople.size in 2..3) 0.82f else 1f
    val faceLayout = blobLayout(visiblePeople.size, face * pitch)
    val radius = if (visiblePeople.isEmpty()) 0f else faceLayout.radius + face * (1f - pitch) / 2f
    val pin = people?.isPin() == true
    val tail = if (pin) 7f * density else 0f
    val photoUris = mapPhotoPreviews(group.photos)
    val photoSize = if (people == null) thumb else 0.78f * thumb
    val photoOffset = if (people == null) Offset.Zero else
        Offset(radius * 0.87f + photoSize * 0.15f, radius * 0.81f + photoSize * 0.15f)
    private val photoRadius = photoSize * (0.65f + (photoUris.size - 1).coerceAtLeast(0) * 0.21f)
    val countOffset = Offset(radius * 0.70f, -radius * 0.73f)
    val body = MapMarkerBody(group.key, if (pin) group.anchor - Offset(0f, radius + tail) else group.anchor,
        maxOf(radius, if (group.photoCount > 0) photoOffset.getDistance() + photoRadius else 0f),
        weight = if (people == null) 1f else 1.5f)

    fun faceAt(local: Offset): Int = if (close) blobFaceAt(faceLayout, face, local.x, local.y) else -1

    fun photoHit(local: Offset): Boolean = group.photoCount > 0 &&
        (local - photoOffset).getDistance() <= photoRadius + 6f * density && faceAt(local) < 0

    fun countHit(local: Offset): Boolean = (people?.people?.size ?: 0) > 1 &&
        (local - countOffset).getDistance() <= 12f * density
}

internal fun DrawScope.drawMapAnchor(marker: MapMarkerVisual, at: Offset, color: Color, alpha: Float) {
    if ((at - marker.body.rest).getDistance() <= 4f * marker.density) return
    val start = if (marker.pin) at + Offset(0f, marker.radius) else at
    drawLine(color.copy(alpha = 0.36f * alpha), start, marker.group.anchor, strokeWidth = 1.2f * marker.density)
    drawCircle(color.copy(alpha = 0.5f * alpha), 1.6f * marker.density, marker.group.anchor)
}

internal fun DrawScope.drawMapPeople(marker: MapMarkerVisual, at: Offset, data: GraphMapData, faces: Map<Long, ImageBitmap>,
    initials: MutableMap<String, TextLayoutResult>, density: Density, measurer: TextMeasurer, accent: Color,
    surface: Color, onSurface: Color, alpha: Float) {
    val people = marker.people ?: return
    if (marker.pin) {
        val base = at.y + marker.radius - 1.5f * marker.density
        val tip = if ((at - marker.body.rest).getDistance() <= 4f * marker.density) marker.group.anchor
            else Offset(at.x, base + marker.tail)
        drawPath(Path().apply {
            moveTo(at.x - marker.face * 0.22f, base)
            lineTo(at.x + marker.face * 0.22f, base)
            lineTo(tip.x, tip.y)
            close()
        }, Color.White.copy(alpha = alpha))
    }
    val face = marker.face
    for ((i, id) in marker.visiblePeople.withIndex()) {
        val p = at + Offset(marker.faceLayout.x[i], marker.faceLayout.y[i])
        val person = data.people[id.toString()]
        val style = faceStyle(person?.tier)
        val faceAlpha = alpha * style.alpha
        if (style.halo) {
            val halo = face * 1.1f
            drawCircle(Brush.radialGradient(listOf(accent.copy(alpha = 0.35f * alpha), accent.copy(alpha = 0f)), p, halo), halo, p)
        }
        drawCircle(Color.Black.copy(alpha = 0.15f * faceAlpha), face / 2 + 2f * marker.density, p + Offset(0f, marker.density))
        drawCircle(Color.White.copy(alpha = faceAlpha), face / 2 + 1.3f * marker.density, p)
        if (style.dashed) drawCircle(accent.copy(alpha = alpha), face / 2 + 3f * marker.density, p,
            style = Stroke(width = 1.4f * marker.density,
                pathEffect = PathEffect.dashPathEffect(floatArrayOf(3.5f * marker.density, 3f * marker.density))))
        val img = faces[id]
        if (img != null) {
            drawMapMarkerImage(img, p - Offset(face / 2, face / 2), face, faceAlpha)
        } else {
            drawCircle(forceGroupColour(id).copy(alpha = faceAlpha), face / 2, p)
            val letter = avatarLetter(person?.name.orEmpty())
            val text = initials.getOrPut("$letter/${face.roundToInt()}") {
                val em = if (letter.length > 1) 0.26f else 0.45f
                measurer.measure(letter, TextStyle(color = Color.White,
                    fontSize = (face * em / density.density / density.fontScale).sp, fontWeight = FontWeight.Bold))
            }
            drawText(text, topLeft = Offset(p.x - text.size.width / 2f, p.y - text.size.height / 2f), alpha = faceAlpha)
        }
    }
    if (people.people.size > 1) drawMapMarkerCount(at + marker.countOffset, people.people.size,
        marker.density, measurer, surface, onSurface, alpha)
}

internal fun DrawScope.drawMapPhotos(marker: MapMarkerVisual, at: Offset, thumbs: Map<String, ImageBitmap>,
    surface: Color, onSurface: Color, placeholder: Color, measurer: TextMeasurer, alpha: Float) {
    if (marker.group.photoCount == 0) return
    val size = marker.photoSize
    val corner = CornerRadius(size * 0.22f)
    val cards = marker.photoUris.size.coerceAtLeast(1)
    val step = Offset(size * 0.32f, -size * 0.19f)
    val centre = at + marker.photoOffset
    val start = centre - Offset(size / 2, size / 2) - step * ((cards - 1) / 2f)
    for (i in cards - 1 downTo 0) {
        val top = start + step * i.toFloat()
        val img = marker.photoUris.getOrNull(i)?.let { thumbs[it] }
        drawRoundRect(Color.Black.copy(alpha = 0.12f * alpha), top + Offset(0f, marker.density), Size(size, size), corner)
        if (img == null) drawRoundRect(placeholder.copy(alpha = alpha), top, Size(size, size), corner)
        else drawMapMarkerImage(img, top, size, alpha)
        drawRoundRect(surface.copy(alpha = 0.7f * alpha), top, Size(size, size), corner, style = Stroke(width = 1f))
    }
    if (marker.group.photoCount > 1) {
        val badge = centre + Offset(size * 0.36f, size * 0.49f)
        drawMapMarkerCount(badge, marker.group.photoCount, marker.density, measurer, surface, onSurface, alpha)
    }
}

private fun DrawScope.drawMapMarkerCount(at: Offset, count: Int, density: Float, measurer: TextMeasurer,
    surface: Color, onSurface: Color, alpha: Float) {
    val text = measurer.measure(count.toString(), TextStyle(color = onSurface, fontSize = 9.sp, fontWeight = FontWeight.Bold))
    val padding = 3.5f * density
    val width = text.size.width + padding * 2f
    val height = text.size.height.toFloat()
    val top = at - Offset(width / 2f, height / 2f)
    drawRoundRect(surface.copy(alpha = 0.94f * alpha), top, Size(width, height), CornerRadius(height / 2f))
    drawText(text, topLeft = top + Offset(padding, 0f), alpha = alpha)
}

private fun DrawScope.drawMapMarkerImage(img: ImageBitmap, top: Offset, size: Float, alpha: Float) {
    val px = size.roundToInt().coerceAtLeast(1)
    drawImage(img, srcOffset = IntOffset.Zero, srcSize = IntSize(img.width, img.height),
        dstOffset = IntOffset(top.x.roundToInt(), top.y.roundToInt()), dstSize = IntSize(px, px), alpha = alpha)
}
