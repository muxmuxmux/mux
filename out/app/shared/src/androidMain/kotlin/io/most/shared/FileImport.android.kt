package io.most.shared

import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.runtime.Composable
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.ui.platform.LocalContext
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

@Composable
internal actual fun rememberProviderExportPicker(onPick: suspend (PickedExport) -> Unit, onError: (String) -> Unit): () -> Unit {
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    val pick = rememberUpdatedState(onPick)
    val error = rememberUpdatedState(onError)
    val launcher = rememberLauncherForActivityResult(ActivityResultContracts.OpenDocument()) { uri ->
        if (uri != null) scope.launch {
            try {
                pick.value(object : PickedExport {
                    override suspend fun <T> withDescriptor(read: suspend (Int) -> T): T {
                        val file = withContext(Dispatchers.IO) { context.contentResolver.openFileDescriptor(uri, "r") }
                            ?: throw CoreError("This file couldn't be opened")
                        return file.use { read(it.fd) }
                    }
                })
            } catch (e: CoreError) {
                error.value(e.message ?: "This export couldn't be imported")
            } catch (e: Exception) {
                e.rethrowCancellation()
                error.value("This file couldn't be opened")
            }
        }
    }
    return { launcher.launch(arrayOf("*/*")) }
}
