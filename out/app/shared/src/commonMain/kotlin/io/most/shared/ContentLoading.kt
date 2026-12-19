package io.most.shared

import androidx.compose.foundation.layout.size
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.runtime.Composable
import androidx.compose.runtime.State
import androidx.compose.runtime.key
import androidx.compose.runtime.produceState
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp

internal sealed interface ContentLoad<out T> {
    data object Loading : ContentLoad<Nothing>
    data object Unavailable : ContentLoad<Nothing>
    data class Ready<T>(val content: T) : ContentLoad<T>
}

internal fun <T> ContentLoad<T>.contentOrNull(): T? = when (this) {
    is ContentLoad.Ready -> content
    else -> null
}

/** Start each lookup with its own state so a recycled frame never flashes the previous result. */
@Composable
internal fun <T : Any> rememberContentLoad(vararg keys: Any?, load: suspend () -> T?): State<ContentLoad<T>> =
    key(keys.toList()) {
        produceState<ContentLoad<T>>(ContentLoad.Loading) {
            value = try {
                load()?.let { ContentLoad.Ready(it) } ?: ContentLoad.Unavailable
            } catch (e: Exception) {
                e.rethrowCancellation()
                ContentLoad.Unavailable
            }
        }
    }

@Composable
internal fun ContentLoadingIndicator(
    label: String,
    modifier: Modifier = Modifier,
    size: Dp = 24.dp,
    color: Color = MaterialTheme.colorScheme.primary,
) {
    val sized = modifier.size(size)
    if (rememberReducedMotion()) {
        Icon(Glyphs.Clock, contentDescription = label, modifier = sized, tint = color)
    } else {
        CircularProgressIndicator(sized.semantics { contentDescription = label }, color = color, strokeWidth = 2.dp)
    }
}
