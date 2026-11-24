package io.most.app

import android.content.Context
import android.graphics.Bitmap
import android.graphics.Canvas
import android.graphics.Color
import android.graphics.Paint
import android.graphics.Typeface
import androidx.core.content.ContextCompat

/**
 * Network marks for notifications (apps.md "Android notifications"): the small icon is the network's
 * monochrome glyph, and avatars carry the glyph in a chip at the lower right, like the hub's.
 * The drawables are generated from Glyphs.kt by deliverable/scripts/gen-network-icons.py.
 */
object NotificationIcons {
    /** The status-bar and header icon of a network. */
    fun smallIcon(network: String): Int = when (network) {
        "whatsapp" -> R.drawable.ic_net_whatsapp
        "messenger" -> R.drawable.ic_net_messenger
        "telegram" -> R.drawable.ic_net_telegram
        "gmessages" -> R.drawable.ic_net_gmessages
        "linkedin" -> R.drawable.ic_net_linkedin
        "reddit" -> R.drawable.ic_net_reddit
        "instagram" -> R.drawable.ic_net_instagram
        "signal" -> R.drawable.ic_net_signal
        "discord" -> R.drawable.ic_net_discord
        "x" -> R.drawable.ic_net_x
        "bitchat" -> R.drawable.ic_net_bitchat
        "gmail", "email", "imap" -> R.drawable.ic_net_gmail
        "androidcontacts", "maccontacts" -> R.drawable.ic_net_contacts
        "marketplace" -> R.drawable.ic_net_marketplace
        else -> R.drawable.ic_net_generic
    }

    /** A round letter avatar, for a sender without a picture, so it can carry the network chip. */
    fun letterAvatar(name: String, size: Int): Bitmap {
        val out = Bitmap.createBitmap(size, size, Bitmap.Config.ARGB_8888)
        val canvas = Canvas(out)
        val hues = intArrayOf(0xFF5C6BC0.toInt(), 0xFF26A69A.toInt(), 0xFFEF6C00.toInt(), 0xFF8D6E63.toInt(), 0xFF7E57C2.toInt(), 0xFF43A047.toInt())
        canvas.drawCircle(size / 2f, size / 2f, size / 2f, Paint(Paint.ANTI_ALIAS_FLAG).apply { color = hues[(name.hashCode() and 0x7fffffff) % hues.size] })
        val letter = name.firstOrNull { it.isLetterOrDigit() }?.uppercase() ?: "?"
        val text = Paint(Paint.ANTI_ALIAS_FLAG).apply {
            color = Color.WHITE
            textSize = size * 0.45f
            typeface = Typeface.DEFAULT_BOLD
            textAlign = Paint.Align.CENTER
        }
        canvas.drawText(letter, size / 2f, size / 2f - (text.descent() + text.ascent()) / 2f, text)
        return out
    }

    /** A copy of a round avatar with the network glyph in a small light chip at the lower right. */
    fun badged(context: Context, avatar: Bitmap, network: String): Bitmap {
        val size = avatar.width
        val out = avatar.copy(Bitmap.Config.ARGB_8888, true)
        val canvas = Canvas(out)
        val chip = size * 0.40f
        val cx = size - chip / 2f
        val cy = size - chip / 2f
        // A ring in the transparent corner separates the chip from the picture.
        canvas.drawCircle(cx, cy, chip / 2f + size * 0.03f, Paint(Paint.ANTI_ALIAS_FLAG).apply {
            color = Color.TRANSPARENT
            xfermode = android.graphics.PorterDuffXfermode(android.graphics.PorterDuff.Mode.CLEAR)
        })
        canvas.drawCircle(cx, cy, chip / 2f, Paint(Paint.ANTI_ALIAS_FLAG).apply { color = 0xFFE8EAED.toInt() })
        ContextCompat.getDrawable(context, smallIcon(network))?.mutate()?.let { glyph ->
            glyph.setTint(0xFF202124.toInt())
            val g = (chip * 0.62f).toInt()
            val left = (cx - g / 2f).toInt()
            val top = (cy - g / 2f).toInt()
            glyph.setBounds(left, top, left + g, top + g)
            glyph.draw(canvas)
        }
        return out
    }
}
