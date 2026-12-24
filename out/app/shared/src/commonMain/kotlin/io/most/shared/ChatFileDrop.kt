package io.most.shared

import androidx.compose.runtime.Composable
import androidx.compose.runtime.compositionLocalOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier

internal class ChatFileDropReceiver(
    val ready: () -> Boolean,
    val add: (List<PickedFile>) -> Boolean,
    val error: (String) -> Unit,
)

internal class ChatFileDropHost {
    var receiver by mutableStateOf<ChatFileDropReceiver?>(null)

    fun isCurrent(target: ChatFileDropReceiver): Boolean = receiver === target && target.ready()

    fun deliver(target: ChatFileDropReceiver, files: List<PickedFile>): Boolean =
        isCurrent(target) && target.add(files)
}

internal val LocalChatFileDrop = compositionLocalOf<ChatFileDropHost?> { null }

@Composable
internal expect fun chatFileDropModifier(host: ChatFileDropHost): Modifier
