package io.most.shared

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.WindowInsetsSides
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.only
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawing
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.shadow
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.delay

enum class DeviceConnectivity(internal val notice: String? = null) {
    Unknown,
    Connected,
    NoInternet("No internet connection"),
    AirplaneMode("Airplane mode · No internet"),
    NoNetworkPath("No network connection"),
}

@Composable
fun DeviceConnectivityNotice(connectivity: DeviceConnectivity, content: @Composable () -> Unit) {
    val notice = connectivity.notice
    var visible by remember { mutableStateOf(false) }
    LaunchedEffect(notice != null) {
        if (notice != null) delay(750)
        visible = notice != null
    }
    Box(Modifier.fillMaxSize()) {
        content()
        if (notice != null && visible) {
            MostTheme {
                val shape = RoundedCornerShape(24.dp)
                Text(
                    notice,
                    modifier = Modifier.align(Alignment.TopCenter)
                        .windowInsetsPadding(WindowInsets.safeDrawing.only(WindowInsetsSides.Top + WindowInsetsSides.Horizontal))
                        .padding(horizontal = 12.dp, vertical = 8.dp)
                        .shadow(3.dp, shape)
                        .background(MaterialTheme.colorScheme.inverseSurface, shape)
                        .padding(horizontal = 14.dp, vertical = 8.dp)
                        .semantics { liveRegion = LiveRegionMode.Polite },
                    color = MaterialTheme.colorScheme.inverseOnSurface,
                    style = MaterialTheme.typography.labelLarge,
                )
            }
        }
    }
}
