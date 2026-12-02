package io.most.shared

import android.app.Activity
import android.content.Context
import android.content.ContextWrapper
import android.graphics.Bitmap
import android.hardware.Sensor
import android.hardware.SensorEvent
import android.hardware.SensorEventListener
import android.hardware.SensorManager
import android.os.Handler
import android.os.Looper
import android.view.PixelCopy
import android.view.View
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.isImeVisible
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalView
import java.io.ByteArrayOutputStream
import kotlin.math.sqrt

// Shake to send feedback (login-and-health.md "Feedback").

@OptIn(ExperimentalLayoutApi::class)
@Composable
actual fun ShakeToFeedback(enabled: Boolean) {
    val context = LocalContext.current
    val view = LocalView.current
    val imeVisible by rememberUpdatedState(WindowInsets.isImeVisible)
    val allowed by rememberUpdatedState(enabled)
    DisposableEffect(context, enabled) {
        if (!enabled) return@DisposableEffect onDispose {}
        val sensors = context.getSystemService(Context.SENSOR_SERVICE) as? SensorManager
        val accelerometer = sensors?.getDefaultSensor(Sensor.TYPE_ACCELEROMETER)
        if (sensors == null || accelerometer == null) return@DisposableEffect onDispose {}
        val detector = ShakeDetector()
        val listener = object : SensorEventListener {
            override fun onSensorChanged(event: SensorEvent) {
                val (x, y, z) = Triple(event.values[0], event.values[1], event.values[2])
                val g = sqrt(x * x + y * y + z * z) / SensorManager.GRAVITY_EARTH
                if (!detector.sample(g, event.timestamp / 1_000_000)) return
                if (!allowed || imeVisible || VideoPlayback.active || FeedbackHost.isOpen) return
                captureScreen(view) { png -> FeedbackHost.open(png) }
            }
            override fun onAccuracyChanged(sensor: Sensor?, accuracy: Int) {}
        }
        sensors.registerListener(listener, accelerometer, SensorManager.SENSOR_DELAY_UI)
        onDispose { sensors.unregisterListener(listener) }
    }
}

/** The screen as it is now, as PNG bytes, or null when it cannot be read. Calls back on the main thread. */
private fun captureScreen(view: View, done: (ByteArray?) -> Unit) {
    val root = view.rootView
    val width = root.width
    val height = root.height
    if (width <= 0 || height <= 0) return done(null)
    val bitmap = Bitmap.createBitmap(width, height, Bitmap.Config.ARGB_8888)
    val main = Handler(Looper.getMainLooper())
    fun finish(ok: Boolean) {
        val png = if (ok) runCatching {
            ByteArrayOutputStream().also { bitmap.compress(Bitmap.CompressFormat.PNG, 100, it) }.toByteArray()
        }.getOrNull() else null
        bitmap.recycle()
        done(png)
    }
    val window = view.context.findActivity()?.window
    if (window != null) {
        try {
            PixelCopy.request(window, bitmap, { result -> finish(result == PixelCopy.SUCCESS) }, main)
            return
        } catch (e: IllegalArgumentException) {
            // The window has no surface yet; draw the views instead.
        }
    }
    finish(runCatching { root.draw(android.graphics.Canvas(bitmap)) }.isSuccess)
}

private fun Context.findActivity(): Activity? {
    var c: Context? = this
    while (c is ContextWrapper) {
        if (c is Activity) return c
        c = c.baseContext
    }
    return null
}
