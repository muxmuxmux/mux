package io.most.shared

import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import java.awt.FileDialog
import java.awt.Frame
import java.nio.file.Files
import java.nio.file.Path
import java.nio.file.attribute.PosixFilePermissions
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.withContext

@Composable
internal actual fun rememberAnalyzerEvalSaver(): suspend (load: suspend () -> ByteArray) -> AnalyzerEvalSaved? = remember {
    { load ->
        val picked = FileDialog(null as Frame?, "Save Analyzer eval", FileDialog.SAVE).let { dialog ->
            try {
                dialog.file = "mux-analyzer-eval.json"
                dialog.isVisible = true
                val dir = dialog.directory
                val name = dialog.file
                if (dir != null && name != null) Path.of(dir, name) else null
            } finally {
                dialog.dispose()
            }
        }
        if (picked == null) null else withContext(Dispatchers.IO) {
            val bytes = load()
            ensureActive()
            val mode = PosixFilePermissions.asFileAttribute(PosixFilePermissions.fromString("rw-------"))
            val staging = Files.createTempFile(picked.parent, ".mux-eval-", ".tmp", mode)
            try {
                Files.write(staging, bytes)
                check(Files.newInputStream(staging).buffered().use { it.matchesAnalyzerEval(bytes) })
                ensureActive()
                Files.createLink(picked, staging)
                AnalyzerEvalSaved(picked.fileName.toString())
            } finally {
                Files.deleteIfExists(staging)
            }
        }
    }
}
