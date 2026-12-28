package io.most.app

import kotlin.coroutines.ContinuationInterceptor
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.NonCancellable
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.launch
import kotlinx.coroutines.test.StandardTestDispatcher
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import kotlinx.coroutines.withContext
import org.junit.Assert.assertEquals
import org.junit.Assert.assertSame
import org.junit.Assert.assertTrue
import org.junit.Test

@OptIn(ExperimentalCoroutinesApi::class)
class ServiceCoreStartupTest {
    @Test
    fun blockedCoreAllowsOtherLifecycleWorkAndPreservesStartOrder() = runTest {
        val worker = StandardTestDispatcher(testScheduler)
        val startup = ServiceCoreStartup(worker)
        val release = CompletableDeferred<Unit>()
        val calls = mutableListOf<String>()

        val lifecycle = coroutineContext[ContinuationInterceptor]
        launch {
            startup.run(openCore = {
                assertSame(worker, currentCoroutineContext()[ContinuationInterceptor])
                calls += "first open"
                release.await()
                true
            }) { calls += "first ready=$it" }
            assertSame(lifecycle, coroutineContext[ContinuationInterceptor])
        }
        runCurrent()
        assertEquals(listOf("first open"), calls)

        launch {
            startup.run(openCore = {
                calls += "second open"
                false
            }) { calls += "second ready=$it" }
        }
        launch { calls += "other lifecycle work" }

        runCurrent()
        assertEquals(listOf("first open", "other lifecycle work"), calls)
        release.complete(Unit)
        runCurrent()
        assertEquals(
            listOf("first open", "other lifecycle work", "first ready=true", "second open", "second ready=false"),
            calls,
        )
    }

    @Test
    fun destroyIgnoresALateNativeOpen() = runTest {
        val startup = ServiceCoreStartup(StandardTestDispatcher(testScheduler))
        val release = CompletableDeferred<Unit>()
        val finished = mutableListOf<Boolean>()
        val service = launch {
            startup.run(openCore = {
                withContext(NonCancellable) { release.await() }
                true
            }) { finished += it }
        }
        runCurrent()
        service.cancel()
        release.complete(Unit)
        runCurrent()
        assertTrue(finished.isEmpty())
    }
}
