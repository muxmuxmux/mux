package io.most.shared

import com.sun.net.httpserver.HttpsConfigurator
import com.sun.net.httpserver.HttpsServer
import java.net.InetSocketAddress
import java.net.Proxy
import java.net.URI
import java.nio.file.Files
import java.nio.file.Path
import java.security.KeyStore
import java.util.concurrent.atomic.AtomicInteger
import javax.net.ssl.HttpsURLConnection
import javax.net.ssl.KeyManagerFactory
import javax.net.ssl.SSLContext
import javax.net.ssl.SSLHandshakeException
import javax.net.ssl.TrustManagerFactory
import kotlinx.coroutines.runBlocking
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.put
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith

class HttpsCoreClientTest {
    @Test
    fun readsAuthorizedInboxThroughSharedCoreClientOverLoopbackTls() = withFixture { fixture ->
        runBlocking {
            val client: CoreClient = fixture.client()
            val api = Api(client)
            val info = api.appServerInfo()
            assertEquals(AppServerProtocolVersion, info.protocolVersion)
            assertEquals(listOf("inbox.read"), info.capabilities)
            assertEquals("fixture-device", info.deviceId)
            assertEquals(listOf(AppServerConversation(41, "dm", "Fixture chat", 1234, 2)), api.appServerInbox(7))
            assertEquals(2, fixture.requests.get())
            assertEquals(7, fixture.lastLimit)
            assertEquals("operation_denied", assertFailsWith<CoreError> {
                client.call("channel.send")
            }.code)
            assertEquals("invalid_params", assertFailsWith<CoreError> {
                client.call(AppServerInboxMethod, buildJsonObject { put("profile_id", "everything") })
            }.code)
            assertEquals(2, fixture.requests.get())
            assertEquals("device_unauthorized", assertFailsWith<CoreError> {
                Api(fixture.client("B".repeat(43))).appServerInfo()
            }.code)
        }
    }

    @Test
    fun usesPlatformCertificateVerificationAndDoesNotFollowRedirects() = withFixture { fixture ->
        runBlocking {
            assertFailsWith<SSLHandshakeException> {
                Api(HttpsCoreClient(fixture.origin, credential)).appServerInfo()
            }
            fixture.redirect = true
            assertEquals("protocol_unavailable", assertFailsWith<CoreError> {
                Api(fixture.client()).appServerInfo()
            }.code)
            assertEquals(0, fixture.redirectRequests.get())
            for (origin in listOf("http://127.0.0.1:8443", "https://192.0.2.1:8443", "https://127.0.0.1:8443?token=fake")) {
                assertFailsWith<IllegalArgumentException> { HttpsCoreClient(URI(origin), credential) }
            }
        }
    }

    private fun withFixture(test: (Fixture) -> Unit) {
        val temporary = Files.createTempDirectory("mux-app-tls-test")
        var fixture: Fixture? = null
        try {
            fixture = Fixture(temporary)
            test(fixture)
        } finally {
            fixture?.server?.stop(0)
            temporary.toFile().deleteRecursively()
        }
    }

    private class Fixture(temporary: Path) {
        private val trust: SSLContext
        val server = HttpsServer.create(InetSocketAddress("127.0.0.1", 0), 0)
        val origin = URI("https://127.0.0.1:${server.address.port}")
        val requests = AtomicInteger()
        val redirectRequests = AtomicInteger()
        @Volatile var lastLimit = 0
        @Volatile var redirect = false

        init {
            val keyStoreFile = temporary.resolve("fixture.p12")
            val keytool = Path.of(System.getProperty("java.home"), "bin", "keytool")
            val password = "fixture-password"
            val process = ProcessBuilder(keytool.toString(), "-genkeypair", "-alias", "fixture", "-keyalg", "RSA",
                "-keysize", "2048", "-dname", "CN=Mux test server", "-ext", "SAN=IP:127.0.0.1", "-validity", "2",
                "-keystore", keyStoreFile.toString(), "-storetype", "PKCS12", "-storepass", password, "-noprompt")
                .redirectErrorStream(true).start()
            val keytoolOutput = process.inputStream.bufferedReader().use { it.readText() }
            check(process.waitFor() == 0) { keytoolOutput }
            val keys = KeyStore.getInstance("PKCS12").apply {
                Files.newInputStream(keyStoreFile).use { load(it, password.toCharArray()) }
            }
            val keyManagers = KeyManagerFactory.getInstance(KeyManagerFactory.getDefaultAlgorithm()).apply {
                init(keys, password.toCharArray())
            }
            val trustStore = KeyStore.getInstance(KeyStore.getDefaultType()).apply {
                load(null)
                setCertificateEntry("fixture", keys.getCertificate("fixture"))
            }
            val trustManagers = TrustManagerFactory.getInstance(TrustManagerFactory.getDefaultAlgorithm()).apply {
                init(trustStore)
            }
            trust = SSLContext.getInstance("TLS").apply { init(null, trustManagers.trustManagers, null) }
            server.httpsConfigurator = HttpsConfigurator(SSLContext.getInstance("TLS").apply {
                init(keyManagers.keyManagers, null, null)
            })
            server.createContext("/elsewhere") { exchange ->
                redirectRequests.incrementAndGet()
                exchange.use { it.sendResponseHeaders(404, -1) }
            }
            server.createContext("/api/v1") { exchange ->
                exchange.use {
                    requests.incrementAndGet()
                    if (redirect) {
                        it.responseHeaders.set("Location", "$origin/elsewhere")
                        it.sendResponseHeaders(307, -1)
                    } else {
                        val request = MostJson.parseToJsonElement(it.requestBody.bufferedReader().readText()).jsonObject
                        val (status, body) = when {
                            it.requestHeaders.getFirst("Authorization") != "Bearer $credential" ->
                                401 to """{"ok":false,"error_code":"device_unauthorized"}"""
                            request["method"] == JsonPrimitive(AppServerInfoMethod) ->
                                200 to """{"ok":true,"result":{"protocol_version":1,"core_version":"0.1.0","capabilities":["inbox.read"],"device_id":"fixture-device"}}"""
                            else -> {
                                lastLimit = request.getValue("params").jsonObject.getValue("limit").toString().toInt()
                                200 to """{"ok":true,"result":[{"id":41,"kind":"dm","title":"Fixture chat","last_activity_ts":1234,"unread_count":2}]}"""
                            }
                        }
                        val bytes = body.encodeToByteArray()
                        it.responseHeaders.set("Content-Type", "application/json")
                        it.sendResponseHeaders(status, bytes.size.toLong())
                        it.responseBody.use { stream -> stream.write(bytes) }
                    }
                }
            }
            server.start()
        }

        fun client(token: String = credential) = HttpsCoreClient(origin, token) { url ->
            (url.openConnection(Proxy.NO_PROXY) as HttpsURLConnection).apply { sslSocketFactory = trust.socketFactory }
        }
    }

    private companion object {
        val credential = "A".repeat(43)
    }
}
