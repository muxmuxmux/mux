package io.most.shared

import android.content.Intent
import android.net.Uri
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.ui.platform.LocalContext

@Composable
actual fun rememberDialer(): ((String) -> Unit)? {
    val context = LocalContext.current
    return remember(context) {
        { number: String ->
            // ACTION_DIAL only fills in the number; the user places the call (phone.md).
            runCatching {
                context.startActivity(Intent(Intent.ACTION_DIAL, Uri.parse("tel:" + Uri.encode(number))).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK))
            }
            Unit
        }
    }
}
