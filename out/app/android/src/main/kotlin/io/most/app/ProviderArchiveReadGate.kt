package io.most.app

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock

/** A late verified browser callback waits behind a file picker read for the same browser. */
internal class ProviderArchiveReadGate(val canAdvance: () -> Boolean) {
    private val lease = Mutex()
    var browserReading by mutableStateOf(false)
        private set

    suspend fun <T> browserRead(read: suspend () -> T): T = lease.withLock {
        browserReading = true
        try {
            read()
        } finally {
            browserReading = false
        }
    }

    suspend fun localRead(read: suspend () -> Unit) = lease.withLock { read() }
}
