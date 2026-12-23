package io.most.app

import kotlinx.coroutines.CoroutineDispatcher
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.withContext

/** Serializes service starts and returns Core's readiness to the service lifecycle dispatcher. */
internal class ServiceCoreStartup(private val worker: CoroutineDispatcher = Dispatchers.IO) {
    private val starts = Mutex()

    suspend fun run(openCore: suspend () -> Boolean, finish: (Boolean) -> Unit) {
        starts.withLock {
            val ready = withContext(worker) { openCore() }
            finish(ready)
        }
    }
}
