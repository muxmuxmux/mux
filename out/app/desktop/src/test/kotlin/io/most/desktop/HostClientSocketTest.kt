package io.most.desktop

import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.async
import kotlinx.coroutines.cancelAndJoin
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.launch
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.runInterruptible
import kotlinx.serialization.json.JsonObject
import java.net.StandardProtocolFamily
import java.net.UnixDomainSocketAddress
import java.nio.channels.Channels
import java.nio.channels.ServerSocketChannel
import java.nio.file.Files
import java.nio.file.Path
import kotlin.test.Test
import kotlin.test.assertFailsWith
import kotlin.test.assertIs

class HostClientSocketTest {
    /** A host socket in a short folder: a Unix socket path holds about 100 bytes. */
    private fun withHost(block: suspend (client: HostClient, server: ServerSocketChannel) -> Unit) {
        val folder = Files.createTempDirectory(Path.of("/tmp"), "mux-host-")
        val path = folder.resolve("core.sock")
        try {
            ServerSocketChannel.open(StandardProtocolFamily.UNIX).use { server ->
                server.bind(UnixDomainSocketAddress.of(path))
                runBlocking { block(HostClient(path, synthetic = false), server) }
            }
        } finally {
            Files.deleteIfExists(path)
            Files.deleteIfExists(folder)
        }
    }

    @Test
    fun aSilentHostMissesTheDeadline() = withHost { client, _ ->
        // The connection waits in the server's queue and is never answered.
        assertFailsWith<HostDeadlineError> {
            withinHostDeadline(200) { client.call("conversations.list", JsonObject(emptyMap())) }
        }
    }

    @Test
    fun cancellingACallInFlightIsACancellation() = withHost { client, server ->
        var seen: Throwable? = null
        coroutineScope {
            val accepted = async { runInterruptible(Dispatchers.IO) { server.accept() } }
            val call = launch(Dispatchers.IO) {
                try {
                    client.call("conversations.list", JsonObject(emptyMap()))
                } catch (e: Throwable) {
                    seen = e
                    throw e
                }
            }
            accepted.await().use { connection ->
                // The request has arrived, so the call is waiting for its answer.
                runInterruptible(Dispatchers.IO) { Channels.newInputStream(connection).read() }
                call.cancelAndJoin()
            }
        }
        assertIs<CancellationException>(seen)
    }
}
