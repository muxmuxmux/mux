package io.most.shared

import android.net.Uri
import android.provider.DocumentsContract
import android.provider.OpenableColumns
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.runtime.*
import androidx.compose.ui.platform.LocalContext
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.withContext
import java.util.UUID

@Composable
internal actual fun rememberAnalyzerEvalSaver(): suspend (load: suspend () -> ByteArray) -> AnalyzerEvalSaved? {
    val resolver = LocalContext.current.applicationContext.contentResolver
    var pending by remember { mutableStateOf<CompletableDeferred<Uri?>?>(null) }
    val chooser = rememberLauncherForActivityResult(ActivityResultContracts.CreateDocument("application/json")) { uri ->
        pending?.complete(uri)
    }
    return { load ->
        check(pending == null)
        val result = CompletableDeferred<Uri?>()
        pending = result
        val uri = try {
            chooser.launch("mux-analyzer-eval-${UUID.randomUUID().toString().take(8)}.json")
            result.await()
        } finally {
            pending = null
        }
        if (uri == null) null else withContext(Dispatchers.IO) {
            var complete = false
            try {
                val bytes = load()
                ensureActive()
                checkNotNull(resolver.openOutputStream(uri, "wt")).use { it.write(bytes) }
                check(checkNotNull(resolver.openInputStream(uri)).buffered().use { it.matchesAnalyzerEval(bytes) })
                ensureActive()
                complete = true
                val name = runCatching {
                    resolver.query(uri, arrayOf(OpenableColumns.DISPLAY_NAME), null, null, null)?.use {
                        if (it.moveToFirst()) it.getString(0) else null
                    }
                }.getOrNull()
                AnalyzerEvalSaved(name?.takeIf { it.isNotBlank() && it.length < 160 && it.none { c -> c.isISOControl() } })
            } finally {
                if (!complete) runCatching { DocumentsContract.deleteDocument(resolver, uri) }
            }
        }
    }
}
