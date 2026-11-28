package io.most.shared

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.material3.Icon
import androidx.compose.material3.LocalContentColor
import androidx.compose.material3.MaterialTheme
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.PathFillType
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.StrokeJoin
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.graphics.vector.path
import androidx.compose.ui.unit.dp

// Small vector glyphs drawn by the app itself (views.md "Network branding"): the marks of networks
// that have no real mark in Simple Icons, and the UI icons the screens need. Real network marks are
// in BrandMarks.kt. All use a 24×24 viewport and are
// tinted by the caller.

internal fun glyph(name: String, block: ImageVector.Builder.() -> Unit): ImageVector =
    ImageVector.Builder(name = name, defaultWidth = 24.dp, defaultHeight = 24.dp, viewportWidth = 24f, viewportHeight = 24f)
        .apply(block).build()

internal val Fill = SolidColor(Color.Black)

internal fun ImageVector.Builder.stroked(width: Float = 2f, block: androidx.compose.ui.graphics.vector.PathBuilder.() -> Unit) =
    path(fill = null, stroke = Fill, strokeLineWidth = width, strokeLineCap = StrokeCap.Round, strokeLineJoin = StrokeJoin.Round, pathBuilder = block)

internal fun ImageVector.Builder.filled(evenOdd: Boolean = false, block: androidx.compose.ui.graphics.vector.PathBuilder.() -> Unit) =
    path(fill = Fill, pathFillType = if (evenOdd) PathFillType.EvenOdd else PathFillType.NonZero, pathBuilder = block)

object Glyphs {




    /**
     * Slack: a hash drawn as a pinwheel of four rounded bars, each bar running from the centre square
     * out past one side.
     */
    val Slack: ImageVector = glyph("slack") {
        stroked(3f) {
            moveTo(9.5f, 3.5f); lineTo(9.5f, 14.5f)
            moveTo(9.5f, 9.5f); lineTo(20.5f, 9.5f)
            moveTo(14.5f, 9.5f); lineTo(14.5f, 20.5f)
            moveTo(3.5f, 14.5f); lineTo(14.5f, 14.5f)
        }
    }




    /**
     * Bitchat: most's own mesh mark, three nodes in a triangle joined by links, with a small
     * radio arc above the top node. It is not Bitchat's logo.
     */
    val Bitchat: ImageVector = glyph("bitchat") {
        filled {
            moveTo(9.9f, 9.5f)
            arcTo(2.1f, 2.1f, 0f, isMoreThanHalf = true, isPositiveArc = true, 14.1f, 9.5f)
            arcTo(2.1f, 2.1f, 0f, isMoreThanHalf = true, isPositiveArc = true, 9.9f, 9.5f)
            close()
            moveTo(3.4f, 18f)
            arcTo(2.1f, 2.1f, 0f, isMoreThanHalf = true, isPositiveArc = true, 7.6f, 18f)
            arcTo(2.1f, 2.1f, 0f, isMoreThanHalf = true, isPositiveArc = true, 3.4f, 18f)
            close()
            moveTo(16.4f, 18f)
            arcTo(2.1f, 2.1f, 0f, isMoreThanHalf = true, isPositiveArc = true, 20.6f, 18f)
            arcTo(2.1f, 2.1f, 0f, isMoreThanHalf = true, isPositiveArc = true, 16.4f, 18f)
            close()
        }
        stroked(1.8f) {
            moveTo(10.9f, 11.4f); lineTo(6.6f, 16.2f)
            moveTo(13.1f, 11.4f); lineTo(17.4f, 16.2f)
            moveTo(8.1f, 18f); lineTo(15.9f, 18f)
            moveTo(8.6f, 5.2f)
            arcTo(4.8f, 4.8f, 0f, isMoreThanHalf = false, isPositiveArc = true, 15.4f, 5.2f)
        }
    }

    /**
     * KDE Connect: most's own mark, a monitor on its stand beside a phone. It is not KDE's logo.
     */
    val KdeConnect: ImageVector = glyph("kdeconnect") {
        stroked(1.8f) {
            // The monitor and its stand.
            moveTo(2.5f, 4.5f); lineTo(14.5f, 4.5f); lineTo(14.5f, 13.5f); lineTo(2.5f, 13.5f); close()
            moveTo(8.5f, 13.5f); lineTo(8.5f, 17.5f)
            moveTo(5.5f, 17.5f); lineTo(11.5f, 17.5f)
            // The phone.
            moveTo(16.5f, 8.5f); lineTo(21.5f, 8.5f); lineTo(21.5f, 19.5f); lineTo(16.5f, 19.5f); close()
        }
        filled {
            moveTo(18.2f, 17.2f)
            arcTo(0.8f, 0.8f, 0f, isMoreThanHalf = true, isPositiveArc = true, 19.8f, 17.2f)
            arcTo(0.8f, 0.8f, 0f, isMoreThanHalf = true, isPositiveArc = true, 18.2f, 17.2f)
            close()
        }
    }


    /**
     * Bonjour chat: most's own mark for chat on the local network, a speech bubble with two radio
     * arcs above its right corner. It is not Apple's Bonjour logo.
     */
    val Bonjour: ImageVector = glyph("bonjour") {
        stroked(1.8f) {
            moveTo(5f, 9f)
            lineTo(12f, 9f)
            arcTo(2f, 2f, 0f, isMoreThanHalf = false, isPositiveArc = true, 14f, 11f)
            lineTo(14f, 16f)
            arcTo(2f, 2f, 0f, isMoreThanHalf = false, isPositiveArc = true, 12f, 18f)
            lineTo(8f, 18f)
            lineTo(5f, 20.5f)
            lineTo(5f, 18f)
            arcTo(2f, 2f, 0f, isMoreThanHalf = false, isPositiveArc = true, 3f, 16f)
            lineTo(3f, 11f)
            arcTo(2f, 2f, 0f, isMoreThanHalf = false, isPositiveArc = true, 5f, 9f)
            close()
            moveTo(16.5f, 4.5f)
            arcTo(3f, 3f, 0f, isMoreThanHalf = false, isPositiveArc = true, 19.5f, 7.5f)
            moveTo(16.5f, 1.8f)
            arcTo(5.7f, 5.7f, 0f, isMoreThanHalf = false, isPositiveArc = true, 22.2f, 7.5f)
        }
    }

    /**
     * IRC: most's own mark, a speech bubble with a channel hash in it. IRC has no logo of its own.
     */
    val Irc: ImageVector = glyph("irc") {
        stroked(1.8f) {
            moveTo(6f, 4f)
            lineTo(18f, 4f)
            curveTo(19.7f, 4f, 21f, 5.3f, 21f, 7f)
            lineTo(21f, 14f)
            curveTo(21f, 15.7f, 19.7f, 17f, 18f, 17f)
            lineTo(10.5f, 17f)
            lineTo(6.5f, 20.5f)
            lineTo(6.5f, 17f)
            lineTo(6f, 17f)
            curveTo(4.3f, 17f, 3f, 15.7f, 3f, 14f)
            lineTo(3f, 7f)
            curveTo(3f, 5.3f, 4.3f, 4f, 6f, 4f)
            close()
        }
        stroked(1.6f) {
            moveTo(10.6f, 7.2f); lineTo(9.6f, 13.8f)
            moveTo(14.6f, 7.2f); lineTo(13.6f, 13.8f)
            moveTo(8.3f, 9.3f); lineTo(16.1f, 9.3f)
            moveTo(7.9f, 11.7f); lineTo(15.7f, 11.7f)
        }
    }

    /** LinkedIn: a rounded square with a lowercase "in" cut out of it. */
    val LinkedIn: ImageVector = glyph("linkedin") {
        filled(evenOdd = true) {
            // The square.
            moveTo(5.6f, 3f)
            lineTo(18.4f, 3f)
            curveTo(19.9f, 3f, 21f, 4.1f, 21f, 5.6f)
            lineTo(21f, 18.4f)
            curveTo(21f, 19.9f, 19.9f, 21f, 18.4f, 21f)
            lineTo(5.6f, 21f)
            curveTo(4.1f, 21f, 3f, 19.9f, 3f, 18.4f)
            lineTo(3f, 5.6f)
            curveTo(3f, 4.1f, 4.1f, 3f, 5.6f, 3f)
            close()
            // The i: a dot over a bar.
            moveTo(6.6f, 7.4f)
            arcTo(1.4f, 1.4f, 0f, isMoreThanHalf = true, isPositiveArc = true, 9.4f, 7.4f)
            arcTo(1.4f, 1.4f, 0f, isMoreThanHalf = true, isPositiveArc = true, 6.6f, 7.4f)
            close()
            moveTo(6.8f, 10f); lineTo(9.2f, 10f); lineTo(9.2f, 17.4f); lineTo(6.8f, 17.4f); close()
            // The n: a stem and an arch.
            moveTo(11f, 10f)
            lineTo(13.3f, 10f)
            lineTo(13.3f, 11f)
            curveTo(13.9f, 10.2f, 14.8f, 9.8f, 15.8f, 9.8f)
            curveTo(17.6f, 9.8f, 18.4f, 11f, 18.4f, 13f)
            lineTo(18.4f, 17.4f)
            lineTo(16.1f, 17.4f)
            lineTo(16.1f, 13.4f)
            curveTo(16.1f, 12.3f, 15.7f, 11.8f, 14.9f, 11.8f)
            curveTo(14f, 11.8f, 13.3f, 12.5f, 13.3f, 13.6f)
            lineTo(13.3f, 17.4f)
            lineTo(11f, 17.4f)
            close()
        }
    }

    /**
     * Outlook: most's own mark, not Microsoft's logo. An open envelope on the right with a rounded
     * tile overlapping it on the left, an "O" ring cut out of the tile.
     */
    val Outlook: ImageVector = glyph("outlook") {
        filled(evenOdd = true) {
            // The envelope's back, with its flap cut out.
            moveTo(12f, 6f); lineTo(20.2f, 6f)
            curveTo(21.2f, 6f, 22f, 6.8f, 22f, 7.8f)
            lineTo(22f, 16.2f)
            curveTo(22f, 17.2f, 21.2f, 18f, 20.2f, 18f)
            lineTo(12f, 18f); close()
            moveTo(13.5f, 8f); lineTo(20f, 8f); lineTo(16.75f, 11.2f); close()
        }
        filled(evenOdd = true) {
            // The tile.
            moveTo(4.2f, 4f); lineTo(11.8f, 4f)
            curveTo(12.9f, 4f, 13.5f, 4.6f, 13.5f, 5.7f)
            lineTo(13.5f, 18.3f)
            curveTo(13.5f, 19.4f, 12.9f, 20f, 11.8f, 20f)
            lineTo(4.2f, 20f)
            curveTo(3.1f, 20f, 2.5f, 19.4f, 2.5f, 18.3f)
            lineTo(2.5f, 5.7f)
            curveTo(2.5f, 4.6f, 3.1f, 4f, 4.2f, 4f); close()
            // The O: an outer and an inner ellipse.
            moveTo(4.6f, 12f)
            arcTo(3.4f, 4f, 0f, isMoreThanHalf = true, isPositiveArc = true, 11.4f, 12f)
            arcTo(3.4f, 4f, 0f, isMoreThanHalf = true, isPositiveArc = true, 4.6f, 12f)
            close()
            moveTo(6.4f, 12f)
            arcTo(1.6f, 2.2f, 0f, isMoreThanHalf = true, isPositiveArc = false, 9.6f, 12f)
            arcTo(1.6f, 2.2f, 0f, isMoreThanHalf = true, isPositiveArc = false, 6.4f, 12f)
            close()
        }
    }

    /** Generic email (not a brand): an envelope. Gmail itself shows its real mark. */
    val Mail: ImageVector = glyph("mail") {
        stroked(1.9f) {
            moveTo(4.5f, 5.5f); lineTo(19.5f, 5.5f)
            curveTo(20.6f, 5.5f, 21.2f, 6.1f, 21.2f, 7.2f)
            lineTo(21.2f, 16.8f)
            curveTo(21.2f, 17.9f, 20.6f, 18.5f, 19.5f, 18.5f)
            lineTo(4.5f, 18.5f)
            curveTo(3.4f, 18.5f, 2.8f, 17.9f, 2.8f, 16.8f)
            lineTo(2.8f, 7.2f)
            curveTo(2.8f, 6.1f, 3.4f, 5.5f, 4.5f, 5.5f)
            close()
        }
        stroked(2.2f) {
            moveTo(3.4f, 6.6f); lineTo(12f, 13.0f); lineTo(20.6f, 6.6f)
        }
    }


    /** A repository: a book with a bookmark ribbon. */
    val Repo: ImageVector = glyph("repo") {
        stroked(1.9f) {
            moveTo(6.5f, 3.5f); lineTo(19f, 3.5f); lineTo(19f, 17.5f); lineTo(6.5f, 17.5f)
            curveTo(5.4f, 17.5f, 4.5f, 18.4f, 4.5f, 19.5f)
            curveTo(4.5f, 20.6f, 5.4f, 21f, 6.5f, 21f); lineTo(19f, 21f)
            moveTo(4.5f, 19.5f); lineTo(4.5f, 5.5f)
            curveTo(4.5f, 4.4f, 5.4f, 3.5f, 6.5f, 3.5f)
            moveTo(9f, 17.5f); lineTo(9f, 21f)
        }
    }

    /** An organization: a building with a door and two rows of windows. */
    val Org: ImageVector = glyph("org") {
        stroked(1.9f) {
            moveTo(4.5f, 20.5f); lineTo(4.5f, 4.5f); lineTo(14.5f, 4.5f); lineTo(14.5f, 20.5f)
            moveTo(14.5f, 9.5f); lineTo(19.5f, 9.5f); lineTo(19.5f, 20.5f)
            moveTo(2.5f, 20.5f); lineTo(21.5f, 20.5f)
            moveTo(8f, 8f); lineTo(8f, 8.2f); moveTo(11f, 8f); lineTo(11f, 8.2f)
            moveTo(8f, 12f); lineTo(8f, 12.2f); moveTo(11f, 12f); lineTo(11f, 12.2f)
            moveTo(8.5f, 20.5f); lineTo(8.5f, 16.5f); lineTo(10.5f, 16.5f); lineTo(10.5f, 20.5f)
        }
    }

    /** Any other network: a plain speech bubble outline. */
    val Generic: ImageVector = glyph("generic") {
        stroked(1.9f) {
            moveTo(5.5f, 4.5f); lineTo(18.5f, 4.5f)
            curveTo(19.6f, 4.5f, 20.5f, 5.4f, 20.5f, 6.5f)
            lineTo(20.5f, 14.5f)
            curveTo(20.5f, 15.6f, 19.6f, 16.5f, 18.5f, 16.5f)
            lineTo(10f, 16.5f); lineTo(6f, 20f); lineTo(6f, 16.5f); lineTo(5.5f, 16.5f)
            curveTo(4.4f, 16.5f, 3.5f, 15.6f, 3.5f, 14.5f)
            lineTo(3.5f, 6.5f)
            curveTo(3.5f, 5.4f, 4.4f, 4.5f, 5.5f, 4.5f)
            close()
        }
    }

    /** Contacts: a person's head and shoulders. */
    /** Phone calls: a telephone handset. */
    val Phone: ImageVector = glyph("phone") {
        stroked(1.9f) {
            moveTo(6.6f, 3.5f)
            lineTo(9.2f, 3.5f)
            lineTo(10.6f, 7.6f)
            lineTo(8.7f, 9.1f)
            curveTo(9.7f, 11.6f, 12.4f, 14.3f, 14.9f, 15.3f)
            lineTo(16.4f, 13.4f)
            lineTo(20.5f, 14.8f)
            lineTo(20.5f, 17.4f)
            curveTo(20.5f, 19.1f, 19.1f, 20.5f, 17.4f, 20.5f)
            curveTo(10.2f, 20.0f, 4.0f, 13.8f, 3.5f, 6.6f)
            curveTo(3.5f, 4.9f, 4.9f, 3.5f, 6.6f, 3.5f)
            close()
        }
    }

    /** Video calls: a video camera, a body with a lens cone beside it. */
    val Video: ImageVector = glyph("video") {
        stroked(1.9f) {
            moveTo(5f, 6.5f); lineTo(13.5f, 6.5f)
            curveTo(14.6f, 6.5f, 15.5f, 7.4f, 15.5f, 8.5f); lineTo(15.5f, 15.5f)
            curveTo(15.5f, 16.6f, 14.6f, 17.5f, 13.5f, 17.5f); lineTo(5f, 17.5f)
            curveTo(3.9f, 17.5f, 3f, 16.6f, 3f, 15.5f); lineTo(3f, 8.5f)
            curveTo(3f, 7.4f, 3.9f, 6.5f, 5f, 6.5f); close()
            moveTo(15.5f, 10.5f); lineTo(21f, 7.5f); lineTo(21f, 16.5f); lineTo(15.5f, 13.5f)
        }
    }

    val Contact: ImageVector = glyph("contact") {
        stroked(1.9f) {
            moveTo(12f, 4f)
            arcTo(3.6f, 3.6f, 0f, isMoreThanHalf = true, isPositiveArc = true, 12f, 11.2f)
            arcTo(3.6f, 3.6f, 0f, isMoreThanHalf = true, isPositiveArc = true, 12f, 4f)
            close()
            moveTo(4.8f, 20f)
            curveTo(5.4f, 16.4f, 8.3f, 14.2f, 12f, 14.2f)
            curveTo(15.7f, 14.2f, 18.6f, 16.4f, 19.2f, 20f)
        }
    }

    // ---- UI icons ----

    /** Connect: a person with a plus. */
    val PersonAdd: ImageVector = glyph("person-add") {
        stroked(1.9f) {
            moveTo(10f, 4f)
            arcTo(3.6f, 3.6f, 0f, isMoreThanHalf = true, isPositiveArc = true, 10f, 11.2f)
            arcTo(3.6f, 3.6f, 0f, isMoreThanHalf = true, isPositiveArc = true, 10f, 4f)
            close()
            moveTo(2.8f, 20f)
            curveTo(3.4f, 16.4f, 6.3f, 14.2f, 10f, 14.2f)
            curveTo(12.2f, 14.2f, 14.1f, 15f, 15.4f, 16.3f)
            moveTo(19f, 8f); lineTo(19f, 14f)
            moveTo(16f, 11f); lineTo(22f, 11f)
        }
    }

    val Search: ImageVector = glyph("search") {
        stroked(2.2f) {
            moveTo(10.5f, 4f)
            arcTo(6.5f, 6.5f, 0f, isMoreThanHalf = true, isPositiveArc = true, 10.5f, 17f)
            arcTo(6.5f, 6.5f, 0f, isMoreThanHalf = true, isPositiveArc = true, 10.5f, 4f)
            close()
            moveTo(15.3f, 15.3f); lineTo(20f, 20f)
        }
    }

    val More: ImageVector = glyph("more") {
        filled {
            for (x in listOf(5f, 12f, 19f)) {
                moveTo(x - 1.9f, 12f)
                arcTo(1.9f, 1.9f, 0f, isMoreThanHalf = true, isPositiveArc = true, x + 1.9f, 12f)
                arcTo(1.9f, 1.9f, 0f, isMoreThanHalf = true, isPositiveArc = true, x - 1.9f, 12f)
                close()
            }
        }
    }

    val Pin: ImageVector = glyph("pin") {
        filled {
            moveTo(9f, 3.5f); lineTo(15f, 3.5f); lineTo(14.2f, 5f); lineTo(14.6f, 10.4f)
            lineTo(17.5f, 13.2f); lineTo(17.5f, 14.6f); lineTo(12.8f, 14.6f); lineTo(12.4f, 21f)
            lineTo(11.6f, 21f); lineTo(11.2f, 14.6f); lineTo(6.5f, 14.6f); lineTo(6.5f, 13.2f)
            lineTo(9.4f, 10.4f); lineTo(9.8f, 5f); close()
        }
    }

    val Close: ImageVector = glyph("close") {
        stroked(2.2f) {
            moveTo(6f, 6f); lineTo(18f, 18f)
            moveTo(18f, 6f); lineTo(6f, 18f)
        }
    }

    /** Open in another app: a box with an arrow leaving it (requests.md "Open in app"). */
    val OpenExternal: ImageVector = glyph("open_external") {
        stroked(2f) {
            moveTo(14f, 4f); lineTo(20f, 4f); lineTo(20f, 10f)
            moveTo(20f, 4f); lineTo(11f, 13f)
            moveTo(18f, 14f); lineTo(18f, 19f); lineTo(5f, 19f); lineTo(5f, 6f); lineTo(10f, 6f)
        }
    }

    val Add: ImageVector = glyph("add") {
        stroked(2.4f) {
            moveTo(12f, 5f); lineTo(12f, 19f)
            moveTo(5f, 12f); lineTo(19f, 12f)
        }
    }

    /** New conversation: a pencil over a line. */
    val Compose: ImageVector = glyph("compose") {
        filled {
            moveTo(4f, 17.2f); lineTo(4f, 20f); lineTo(6.8f, 20f); lineTo(16.4f, 10.4f); lineTo(13.6f, 7.6f); close()
            moveTo(18.7f, 8.1f); lineTo(20f, 6.8f)
            curveTo(20.4f, 6.4f, 20.4f, 5.8f, 20f, 5.4f)
            lineTo(18.6f, 4f)
            curveTo(18.2f, 3.6f, 17.6f, 3.6f, 17.2f, 4f)
            lineTo(15.9f, 5.3f); close()
        }
    }

    // ---- composer toolbar: consistent outline icons (views.md "Composer") ----

    val Camera: ImageVector = glyph("camera") {
        stroked(1.8f) {
            moveTo(4f, 8f); lineTo(7.5f, 8f); lineTo(9f, 5.5f); lineTo(15f, 5.5f); lineTo(16.5f, 8f); lineTo(20f, 8f)
            lineTo(20f, 18.5f); lineTo(4f, 18.5f); close()
            moveTo(12f, 9.8f)
            arcTo(3.4f, 3.4f, 0f, isMoreThanHalf = true, isPositiveArc = true, 12f, 16.6f)
            arcTo(3.4f, 3.4f, 0f, isMoreThanHalf = true, isPositiveArc = true, 12f, 9.8f)
            close()
        }
    }

    val Gallery: ImageVector = glyph("gallery") {
        stroked(1.8f) {
            moveTo(4f, 5f); lineTo(20f, 5f); lineTo(20f, 19f); lineTo(4f, 19f); close()
            moveTo(4f, 16f); lineTo(9f, 11f); lineTo(13f, 15f); lineTo(15.5f, 12.5f); lineTo(20f, 17f)
            moveTo(15.5f, 8f)
            arcTo(1.3f, 1.3f, 0f, isMoreThanHalf = true, isPositiveArc = true, 15.5f, 10.6f)
            arcTo(1.3f, 1.3f, 0f, isMoreThanHalf = true, isPositiveArc = true, 15.5f, 8f)
        }
    }

    /** A file: a paper clip. */
    val Attach: ImageVector = glyph("attach") {
        stroked(1.8f) {
            moveTo(16.5f, 7f); lineTo(16.5f, 16f)
            arcTo(4.5f, 4.5f, 0f, isMoreThanHalf = false, isPositiveArc = true, 7.5f, 16f)
            lineTo(7.5f, 6.5f)
            arcTo(3f, 3f, 0f, isMoreThanHalf = false, isPositiveArc = true, 13.5f, 6.5f)
            lineTo(13.5f, 15.5f)
            arcTo(1.5f, 1.5f, 0f, isMoreThanHalf = false, isPositiveArc = true, 10.5f, 15.5f)
            lineTo(10.5f, 8f)
        }
    }

    /** A location: a map pin. */
    val Place: ImageVector = glyph("place") {
        stroked(1.8f) {
            moveTo(12f, 21f)
            curveTo(8f, 16.5f, 5.5f, 13f, 5.5f, 9.5f)
            arcTo(6.5f, 6.5f, 0f, isMoreThanHalf = false, isPositiveArc = true, 18.5f, 9.5f)
            curveTo(18.5f, 13f, 16f, 16.5f, 12f, 21f)
            close()
            moveTo(12f, 7.2f)
            arcTo(2.3f, 2.3f, 0f, isMoreThanHalf = true, isPositiveArc = true, 12f, 11.8f)
            arcTo(2.3f, 2.3f, 0f, isMoreThanHalf = true, isPositiveArc = true, 12f, 7.2f)
        }
    }

    /** An event: a calendar page. */
    val Event: ImageVector = glyph("event") {
        stroked(1.8f) {
            moveTo(4.5f, 6.5f); lineTo(19.5f, 6.5f); lineTo(19.5f, 19.5f); lineTo(4.5f, 19.5f); close()
            moveTo(4.5f, 10.5f); lineTo(19.5f, 10.5f)
            moveTo(8.5f, 4f); lineTo(8.5f, 8f)
            moveTo(15.5f, 4f); lineTo(15.5f, 8f)
        }
    }

    /** Emoji: a smiley outline, never an emoji character. */
    val Smiley: ImageVector = glyph("smiley") {
        stroked(1.8f) {
            moveTo(12f, 3.5f)
            arcTo(8.5f, 8.5f, 0f, isMoreThanHalf = true, isPositiveArc = true, 12f, 20.5f)
            arcTo(8.5f, 8.5f, 0f, isMoreThanHalf = true, isPositiveArc = true, 12f, 3.5f)
            close()
            moveTo(8.3f, 14f)
            curveTo(9.2f, 15.6f, 10.5f, 16.3f, 12f, 16.3f)
            curveTo(13.5f, 16.3f, 14.8f, 15.6f, 15.7f, 14f)
        }
        filled {
            moveTo(9.2f, 8.6f); arcTo(1.1f, 1.1f, 0f, isMoreThanHalf = true, isPositiveArc = true, 9.2f, 10.8f)
            arcTo(1.1f, 1.1f, 0f, isMoreThanHalf = true, isPositiveArc = true, 9.2f, 8.6f); close()
            moveTo(14.8f, 8.6f); arcTo(1.1f, 1.1f, 0f, isMoreThanHalf = true, isPositiveArc = true, 14.8f, 10.8f)
            arcTo(1.1f, 1.1f, 0f, isMoreThanHalf = true, isPositiveArc = true, 14.8f, 8.6f); close()
        }
    }

    val Mic: ImageVector = glyph("mic") {
        stroked(1.8f) {
            moveTo(9.5f, 6f)
            arcTo(2.5f, 2.5f, 0f, isMoreThanHalf = false, isPositiveArc = true, 14.5f, 6f)
            lineTo(14.5f, 11.5f)
            arcTo(2.5f, 2.5f, 0f, isMoreThanHalf = false, isPositiveArc = true, 9.5f, 11.5f)
            close()
            moveTo(6.5f, 11f)
            arcTo(5.5f, 5.5f, 0f, isMoreThanHalf = false, isPositiveArc = false, 17.5f, 11f)
            moveTo(12f, 16.5f); lineTo(12f, 20f)
        }
    }

    /** Quick Share arrivals: an arrow coming down into a tray (nearby-share.md). */
    val Arrival: ImageVector = glyph("arrival") {
        stroked(1.9f) {
            moveTo(12f, 3.5f); lineTo(12f, 13.5f)
            moveTo(7.8f, 9.6f); lineTo(12f, 13.8f); lineTo(16.2f, 9.6f)
            moveTo(4f, 13.5f); lineTo(4f, 18.5f)
            curveTo(4f, 19.6f, 4.9f, 20.5f, 6f, 20.5f)
            lineTo(18f, 20.5f)
            curveTo(19.1f, 20.5f, 20f, 19.6f, 20f, 18.5f)
            lineTo(20f, 13.5f)
        }
    }

    /** Tracking: a parcel, a box seen from the front corner with its lid's seam and tape (tracking.md). */
    val Parcel: ImageVector = glyph("parcel") {
        stroked(1.8f) {
            moveTo(12f, 3f); lineTo(20f, 7.2f); lineTo(20f, 16.8f); lineTo(12f, 21f); lineTo(4f, 16.8f); lineTo(4f, 7.2f); close()
            moveTo(4f, 7.2f); lineTo(12f, 11.4f); lineTo(20f, 7.2f)
            moveTo(12f, 11.4f); lineTo(12f, 21f)
            moveTo(8f, 5.1f); lineTo(16f, 9.3f); lineTo(16f, 12.6f)
        }
    }

    /** The rail's Chats group: a speech bubble with a tail. */
    val Chat: ImageVector = glyph("chat") {
        stroked(1.8f) {
            moveTo(5f, 5f); lineTo(19f, 5f)
            quadTo(20.5f, 5f, 20.5f, 6.5f); lineTo(20.5f, 14.5f)
            quadTo(20.5f, 16f, 19f, 16f); lineTo(10f, 16f); lineTo(6f, 19.5f); lineTo(6f, 16f); lineTo(5f, 16f)
            quadTo(3.5f, 16f, 3.5f, 14.5f); lineTo(3.5f, 6.5f)
            quadTo(3.5f, 5f, 5f, 5f); close()
        }
    }

    /** The rail's Nearby group: a dot sending out two pairs of waves. */
    val Nearby: ImageVector = glyph("nearby") {
        filled {
            moveTo(12f, 10.2f)
            arcTo(1.8f, 1.8f, 0f, isMoreThanHalf = true, isPositiveArc = true, 12f, 13.8f)
            arcTo(1.8f, 1.8f, 0f, isMoreThanHalf = true, isPositiveArc = true, 12f, 10.2f)
            close()
        }
        stroked(1.8f) {
            moveTo(8.5f, 8.5f); curveTo(6.6f, 10.4f, 6.6f, 13.6f, 8.5f, 15.5f)
            moveTo(15.5f, 8.5f); curveTo(17.4f, 10.4f, 17.4f, 13.6f, 15.5f, 15.5f)
            moveTo(5.6f, 5.6f); curveTo(2.1f, 9.1f, 2.1f, 14.9f, 5.6f, 18.4f)
            moveTo(18.4f, 5.6f); curveTo(21.9f, 9.1f, 21.9f, 14.9f, 18.4f, 18.4f)
        }
    }

    /** The rail's Travel group: a plane seen from above, nose up. */
    val Plane: ImageVector = glyph("plane") {
        stroked(1.7f) {
            moveTo(12f, 2.5f); curveTo(13f, 2.5f, 13.3f, 3.6f, 13.3f, 5f); lineTo(13.3f, 9.5f)
            lineTo(21f, 14f); lineTo(21f, 15.8f); lineTo(13.3f, 13.4f); lineTo(13.3f, 18f)
            lineTo(15.6f, 19.8f); lineTo(15.6f, 21.3f); lineTo(12f, 20.2f); lineTo(8.4f, 21.3f); lineTo(8.4f, 19.8f)
            lineTo(10.7f, 18f); lineTo(10.7f, 13.4f); lineTo(3f, 15.8f); lineTo(3f, 14f); lineTo(10.7f, 9.5f)
            lineTo(10.7f, 5f); curveTo(10.7f, 3.6f, 11f, 2.5f, 12f, 2.5f); close()
        }
    }

    /** Shown: an open eye, for the rail's hide and show toggle. */
    val Eye: ImageVector = glyph("eye") {
        stroked(1.9f) {
            moveTo(2.5f, 12f); curveTo(5f, 7.2f, 8.3f, 5.5f, 12f, 5.5f); curveTo(15.7f, 5.5f, 19f, 7.2f, 21.5f, 12f)
            curveTo(19f, 16.8f, 15.7f, 18.5f, 12f, 18.5f); curveTo(8.3f, 18.5f, 5f, 16.8f, 2.5f, 12f); close()
            moveTo(12f, 9f)
            arcTo(3f, 3f, 0f, isMoreThanHalf = true, isPositiveArc = true, 12f, 15f)
            arcTo(3f, 3f, 0f, isMoreThanHalf = true, isPositiveArc = true, 12f, 9f)
            close()
        }
    }

    /** Hidden: an eye with a slash. */
    val EyeOff: ImageVector = glyph("eye_off") {
        stroked(1.9f) {
            moveTo(2.5f, 12f); curveTo(5f, 7.2f, 8.3f, 5.5f, 12f, 5.5f); curveTo(15.7f, 5.5f, 19f, 7.2f, 21.5f, 12f)
            curveTo(19f, 16.8f, 15.7f, 18.5f, 12f, 18.5f); curveTo(8.3f, 18.5f, 5f, 16.8f, 2.5f, 12f); close()
            moveTo(4f, 4f); lineTo(20f, 20f)
        }
    }

    /** Muted: a bell with a slash. */
    val BellOff: ImageVector = glyph("bell_off") {
        stroked(1.8f) {
            moveTo(6f, 16.5f); lineTo(6f, 11f)
            curveTo(6f, 7.7f, 8.7f, 5f, 12f, 5f)
            curveTo(15.3f, 5f, 18f, 7.7f, 18f, 11f)
            lineTo(18f, 16.5f); lineTo(19.5f, 18f); lineTo(4.5f, 18f); close()
            moveTo(10f, 20.5f); lineTo(14f, 20.5f)
            moveTo(4f, 4f); lineTo(20f, 20f)
        }
    }

    /** Send: a paper plane pointing right. */
    val SendPlane: ImageVector = glyph("send_plane") {
        stroked(1.8f) {
            moveTo(3.5f, 4.5f); lineTo(20.5f, 12f); lineTo(3.5f, 19.5f); lineTo(6f, 12f); close()
            moveTo(6f, 12f); lineTo(13f, 12f)
        }
    }

    val Clock: ImageVector = glyph("clock") {
        stroked(1.9f) {
            moveTo(12f, 3.5f)
            arcTo(8.5f, 8.5f, 0f, isMoreThanHalf = true, isPositiveArc = true, 12f, 20.5f)
            arcTo(8.5f, 8.5f, 0f, isMoreThanHalf = true, isPositiveArc = true, 12f, 3.5f)
            close()
            moveTo(12f, 7.5f); lineTo(12f, 12f); lineTo(15f, 14f)
        }
    }

    /** Snoozed: an alarm clock, a clock with two bells on top. */
    val Snooze: ImageVector = glyph("snooze") {
        stroked(1.9f) {
            moveTo(12f, 6f)
            arcTo(7.25f, 7.25f, 0f, isMoreThanHalf = true, isPositiveArc = true, 12f, 20.5f)
            arcTo(7.25f, 7.25f, 0f, isMoreThanHalf = true, isPositiveArc = true, 12f, 6f)
            close()
            moveTo(12f, 9.5f); lineTo(12f, 13.25f); lineTo(14.5f, 15f)
            moveTo(3.5f, 6.5f); lineTo(6.5f, 3.5f)
            moveTo(20.5f, 6.5f); lineTo(17.5f, 3.5f)
        }
    }

    /** A broadcast: a megaphone. */
    val Megaphone: ImageVector = glyph("megaphone") {
        stroked(1.8f) {
            moveTo(3.5f, 9.5f); lineTo(3.5f, 14.5f); lineTo(7.5f, 14.5f); lineTo(15.5f, 19f)
            lineTo(15.5f, 5f); lineTo(7.5f, 9.5f); close()
            moveTo(7.5f, 9.5f); lineTo(7.5f, 14.5f)
            moveTo(7.5f, 14.5f); lineTo(9f, 20f)
            moveTo(18.5f, 9f); curveTo(19.8f, 10.6f, 19.8f, 13.4f, 18.5f, 15f)
        }
    }

    val Translate: ImageVector = glyph("translate") {
        stroked(1.7f) {
            moveTo(3.5f, 6f); lineTo(12.5f, 6f)
            moveTo(8f, 4f); lineTo(8f, 6f)
            moveTo(10.5f, 6f); curveTo(9.8f, 9.5f, 7.5f, 12.5f, 4f, 14.5f)
            moveTo(5.5f, 9f); curveTo(6.8f, 11.2f, 8.6f, 12.8f, 11f, 14f)
            moveTo(12f, 20f); lineTo(16f, 10.5f); lineTo(20f, 20f)
            moveTo(13.4f, 16.8f); lineTo(18.6f, 16.8f)
        }
    }

    /** A group: two people. */
    val Group: ImageVector = glyph("group") {
        filled {
            moveTo(9f, 4.5f)
            arcTo(3.2f, 3.2f, 0f, isMoreThanHalf = true, isPositiveArc = true, 9f, 10.9f)
            arcTo(3.2f, 3.2f, 0f, isMoreThanHalf = true, isPositiveArc = true, 9f, 4.5f)
            close()
            moveTo(2.5f, 19.5f)
            curveTo(2.8f, 15.6f, 5.5f, 13.2f, 9f, 13.2f)
            curveTo(12.5f, 13.2f, 15.2f, 15.6f, 15.5f, 19.5f)
            close()
            moveTo(16.2f, 6f)
            arcTo(2.7f, 2.7f, 0f, isMoreThanHalf = true, isPositiveArc = true, 16.2f, 11.4f)
            arcTo(2.7f, 2.7f, 0f, isMoreThanHalf = true, isPositiveArc = true, 16.2f, 6f)
            close()
            moveTo(17.2f, 19.5f)
            curveTo(17.1f, 16.9f, 16.2f, 14.9f, 14.7f, 13.6f)
            curveTo(15.2f, 13.5f, 15.7f, 13.4f, 16.2f, 13.4f)
            curveTo(19.2f, 13.4f, 21.3f, 15.6f, 21.5f, 19.5f)
            close()
        }
    }

    /** Marketplace: a price tag. */
    val Tag: ImageVector = glyph("tag") {
        stroked(2f) {
            moveTo(3.5f, 12.5f); lineTo(3.5f, 4.5f); lineTo(11.5f, 4.5f); lineTo(20f, 13f); lineTo(12f, 21f); close()
        }
        filled {
            moveTo(7.5f, 6.8f)
            arcTo(1.4f, 1.4f, 0f, isMoreThanHalf = true, isPositiveArc = true, 7.5f, 9.6f)
            arcTo(1.4f, 1.4f, 0f, isMoreThanHalf = true, isPositiveArc = true, 7.5f, 6.8f)
            close()
        }
    }

    /** Inbox: a tray. */
    val Inbox: ImageVector = glyph("inbox") {
        stroked(2f) {
            moveTo(4f, 13f); lineTo(6.5f, 5f); lineTo(17.5f, 5f); lineTo(20f, 13f)
            lineTo(20f, 19f); lineTo(4f, 19f); close()
            moveTo(4f, 13f); lineTo(9f, 13f); lineTo(10f, 15.5f); lineTo(14f, 15.5f); lineTo(15f, 13f); lineTo(20f, 13f)
        }
    }

    /** Several channels: a stack of layers, the avatar badge of a row on more than one channel. */
    val Layers: ImageVector = glyph("layers") {
        filled {
            moveTo(12f, 2.5f); lineTo(22f, 8f); lineTo(12f, 13.5f); lineTo(2f, 8f); close()
        }
        stroked(2.2f) {
            moveTo(3f, 12.5f); lineTo(12f, 17.5f); lineTo(21f, 12.5f)
            moveTo(3f, 16.5f); lineTo(12f, 21.5f); lineTo(21f, 16.5f)
        }
    }

    val ArrowDown: ImageVector = glyph("arrow_down") {
        filled {
            moveTo(7f, 9.5f); lineTo(17f, 9.5f); lineTo(12f, 15f); close()
        }
    }

    /** A check mark, for a selected row's picture (views.md "Multi-select"). */
    val Check: ImageVector = glyph("check") {
        stroked(2.6f) {
            moveTo(5.5f, 12.5f); lineTo(10f, 17f); lineTo(18.5f, 7.5f)
        }
    }

    /** Select all: a ticked box over a second box. */
    val SelectAll: ImageVector = glyph("select_all") {
        stroked(1.8f) {
            moveTo(8f, 4f); lineTo(20f, 4f); lineTo(20f, 16f); lineTo(8f, 16f); close()
            moveTo(4f, 8f); lineTo(4f, 20f); lineTo(16f, 20f)
            moveTo(11f, 10f); lineTo(13.2f, 12.3f); lineTo(17f, 8f)
        }
    }

    /** Archive: a box with a lid and a slot. */
    val Archive: ImageVector = glyph("archive") {
        stroked(1.8f) {
            moveTo(3.5f, 4.5f); lineTo(20.5f, 4.5f); lineTo(20.5f, 8.5f); lineTo(3.5f, 8.5f); close()
            moveTo(5f, 8.5f); lineTo(5f, 19.5f); lineTo(19f, 19.5f); lineTo(19f, 8.5f)
            moveTo(10f, 12.5f); lineTo(14f, 12.5f)
        }
    }

    /** Mark read: an opened envelope. */
    val MarkRead: ImageVector = glyph("mark_read") {
        stroked(1.8f) {
            moveTo(3.5f, 10f); lineTo(12f, 4f); lineTo(20.5f, 10f); lineTo(20.5f, 19.5f); lineTo(3.5f, 19.5f); close()
            moveTo(3.5f, 10f); lineTo(12f, 15f); lineTo(20.5f, 10f)
        }
    }

    /** Mark unread: a closed envelope with a dot. */
    val MarkUnread: ImageVector = glyph("mark_unread") {
        stroked(1.8f) {
            moveTo(3.5f, 6.5f); lineTo(14f, 6.5f)
            moveTo(20.5f, 11f); lineTo(20.5f, 18.5f); lineTo(3.5f, 18.5f); lineTo(3.5f, 6.5f)
            moveTo(3.5f, 6.5f); lineTo(12f, 12.5f); lineTo(15f, 10.4f)
        }
        filled {
            moveTo(19f, 3.5f)
            arcTo(2.6f, 2.6f, 0f, isMoreThanHalf = true, isPositiveArc = true, 19f, 8.7f)
            arcTo(2.6f, 2.6f, 0f, isMoreThanHalf = true, isPositiveArc = true, 19f, 3.5f)
            close()
        }
    }

    val Back: ImageVector = glyph("back") {
        stroked(2.2f) {
            moveTo(20f, 12f); lineTo(5f, 12f)
            moveTo(11f, 6f); lineTo(5f, 12f); lineTo(11f, 18f)
        }
    }
}

/** most's logo (plan/logo/most-icon.svg): the bridge mark, white on the teal-to-blue tile. Draw it untinted. */
val MostLogo: ImageVector = ImageVector.Builder(name = "most", defaultWidth = 24.dp, defaultHeight = 24.dp, viewportWidth = 1024f, viewportHeight = 1024f)
    .apply {
        path(fill = Brush.linearGradient(listOf(Color(0xFF17C3B2), Color(0xFF3A4FD8)), start = Offset(0f, 0f), end = Offset(1024f, 1024f))) {
            moveTo(228f, 0f); lineTo(796f, 0f)
            arcTo(228f, 228f, 0f, isMoreThanHalf = false, isPositiveArc = true, 1024f, 228f)
            lineTo(1024f, 796f)
            arcTo(228f, 228f, 0f, isMoreThanHalf = false, isPositiveArc = true, 796f, 1024f)
            lineTo(228f, 1024f)
            arcTo(228f, 228f, 0f, isMoreThanHalf = false, isPositiveArc = true, 0f, 796f)
            lineTo(0f, 228f)
            arcTo(228f, 228f, 0f, isMoreThanHalf = false, isPositiveArc = true, 228f, 0f)
            close()
        }
        val white = SolidColor(Color.White)
        fun line(width: Float, alpha: Float = 1f, block: androidx.compose.ui.graphics.vector.PathBuilder.() -> Unit) =
            path(stroke = white, strokeAlpha = alpha, strokeLineWidth = width, strokeLineCap = StrokeCap.Round, strokeLineJoin = StrokeJoin.Round, pathBuilder = block)
        line(56f) { moveTo(176f, 300f); horizontalLineTo(848f) }
        line(64f) {
            moveTo(256f, 680f); verticalLineTo(328f)
            moveTo(256f, 500f); arcTo(128f, 128f, 0f, isMoreThanHalf = false, isPositiveArc = true, 512f, 500f); verticalLineTo(680f)
            moveTo(512f, 500f); arcTo(128f, 128f, 0f, isMoreThanHalf = false, isPositiveArc = true, 768f, 500f); verticalLineTo(680f)
        }
        line(28f) {
            for (x in listOf(448f, 576f, 704f)) { moveTo(x, 328f); verticalLineTo(392f) }
        }
        for ((start, alpha) in listOf(Offset(134f, 772f) to 0.8f, Offset(218f, 860f) to 0.5f)) {
            line(40f, alpha) {
                moveTo(start.x, start.y)
                quadToRelative(42f, -40f, 84f, 0f)
                repeat(7) { reflectiveQuadToRelative(84f, 0f) }
            }
        }
    }.build()

private val HubMark = glyph("most_m") {
    stroked(2.5f) {
        moveTo(5.5f, 18.5f)
        lineTo(5.5f, 5.5f)
        lineTo(12f, 13f)
        lineTo(18.5f, 5.5f)
        lineTo(18.5f, 18.5f)
    }
}

/** The hub's top-bar wordmark. */
@Composable
fun Wordmark() {
    Row(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalAlignment = Alignment.CenterVertically) {
        Box(Modifier.size(26.dp).background(Color.Black, RoundedCornerShape(6.dp)), contentAlignment = Alignment.Center) {
            Icon(HubMark, contentDescription = null, tint = Color.White, modifier = Modifier.size(21.dp))
        }
        androidx.compose.material3.Text("most", style = MaterialTheme.typography.titleLarge,
            fontWeight = androidx.compose.ui.text.font.FontWeight.SemiBold)
    }
}

/** The glyph of a network, or the generic one. */
fun networkGlyph(network: String): ImageVector = when (network) {
    // Real marks from Simple Icons (apps.md "Network marks").
    "whatsapp" -> BrandMarks.WhatsApp
    "messenger" -> BrandMarks.Messenger
    "telegram" -> BrandMarks.Telegram
    "gmessages" -> BrandMarks.GoogleMessages
    "reddit" -> BrandMarks.Reddit
    "instagram" -> BrandMarks.Instagram
    "signal" -> BrandMarks.Signal
    "discord" -> BrandMarks.Discord
    "x" -> BrandMarks.X
    "line" -> BrandMarks.Line
    "googlechat" -> BrandMarks.GoogleChat
    "github" -> BrandMarks.GitHub
    "gmail" -> BrandMarks.Gmail
    "matrix" -> BrandMarks.Matrix
    "xmpp" -> BrandMarks.XMPP
    "localsend" -> BrandMarks.LocalSend
    // Removed from Simple Icons at their owners' request, or not there: the app's own glyph.
    "linkedin" -> Glyphs.LinkedIn
    "slack" -> Glyphs.Slack
    "outlook" -> Glyphs.Outlook
    "bitchat" -> Glyphs.Bitchat
    "kdeconnect" -> Glyphs.KdeConnect
    "irc" -> Glyphs.Irc
    "bonjour" -> Glyphs.Bonjour
    // Not brands.
    "email", "imap", "pop3", "emailsig" -> Glyphs.Mail
    "androidcontacts", "maccontacts", "qrcontacts" -> Glyphs.Contact
    "androidcalllog" -> Glyphs.Phone
    "androidsms", "steam" -> Glyphs.Chat
    "quickshare" -> Glyphs.Arrival
    "gphotos" -> Glyphs.Gallery
    TrackingNetwork -> Glyphs.Parcel
    "androidcalendar", "maccalendar", "gcal" -> Glyphs.Event
    "marketplace" -> Glyphs.Tag
    else -> Glyphs.Generic
}

/**
 * A network's icon, the one style used everywhere (views.md "Network branding"). With the colour
 * icons on ([NetworkLogos]) it is the brand's own logo in a circle ([NetworkTile]); otherwise the
 * one-colour mark alone in the theme's main text colour, as it was in the channel rail.
 */
@Composable
fun NetworkIcon(network: String, size: Int = 14) {
    if (NetworkLogos.colour) {
        NetworkTile(network, size.dp)
    } else {
        Icon(networkGlyph(network), contentDescription = networkLabel(network), tint = MaterialTheme.colorScheme.onSurface,
            modifier = Modifier.size(size.dp))
    }
}

/** [NetworkIcon] as a small circle, for icons on coloured surfaces such as the Send button. */
@Composable
fun NetworkIconChip(network: String, size: Int) {
    if (NetworkLogos.colour) {
        NetworkTile(network, size.dp)
    } else {
        Box(Modifier.size(size.dp).clip(CircleShape).background(MaterialTheme.colorScheme.surfaceVariant), contentAlignment = Alignment.Center) {
            NetworkIcon(network, (size * 0.62f).toInt().coerceAtLeast(8))
        }
    }
}

/** The networks a row spans, as a quiet row of glyphs (views.md "Network branding"). */
@Composable
fun NetworkBadges(networks: List<String>, size: Int = 13) {
    Row(horizontalArrangement = Arrangement.spacedBy(5.dp), verticalAlignment = Alignment.CenterVertically) {
        for (n in networks) NetworkIcon(n, size)
    }
}
