package io.most.app

import io.most.shared.ArchiveTransferFiles
import io.most.shared.CoreClient
import io.most.shared.MostJson
import java.io.ByteArrayInputStream
import java.io.File
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.runBlocking
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.jsonPrimitive
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertThrows
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.rules.TemporaryFolder

class AndroidArchivePickerTransferTest {
    @get:Rule val temporary = TemporaryFolder()

    @Test
    fun syntheticDocumentBytesAreStagedAndReopenedBeforeVerification() = runBlocking {
        val fixture = "authenticated archive fixture".encodeToByteArray()
        val stage = temporary.root.resolve("staged")
        val picked = temporary.newFile("picked.mux")
        val reopened = temporary.newFile("reopened")
        val calls = mutableListOf<String>()
        val client = object : CoreClient {
            override val events = MutableSharedFlow<JsonObject>()
            override suspend fun call(method: String, params: JsonObject): JsonElement {
                calls += method
                val file = File(params.getValue("path").jsonPrimitive.content)
                if (method == "archive.current.export") file.writeBytes(fixture)
                else assertTrue(file.readBytes().contentEquals(fixture))
                val digest = ArchiveTransferFiles.copy(ByteArrayInputStream(fixture), java.io.OutputStream.nullOutputStream())
                return MostJson.parseToJsonElement("""{"sha256":"${digest.sha256}","bytes":${digest.bytes}}""")
            }
        }
        val receipt = ArchiveTransferFiles.create(client, stage)
        assertEquals(listOf("archive.current.export", "archive.current.verify_export"), calls)
        publishPickedArchive(client, stage, reopened, receipt, picked::outputStream, picked::inputStream)
        assertEquals("archive.current.verify_export", calls.last())
        assertFalse(reopened.exists())

        val imported = stagePickedArchive(temporary.newFile("import-input"), picked::inputStream)
        assertTrue(File(imported.path).readBytes().contentEquals(fixture))
        imported.remove()
        assertFalse(File(imported.path).exists())
    }
    @Test
    fun anEmptyProviderReadBackCannotBeReportedAsVerified() {
        val fixture = "archive fixture".encodeToByteArray()
        val stage = temporary.newFile("staged")
        val picked = temporary.newFile("picked.mux")
        val reopened = temporary.newFile("reopened")
        val unreachable = object : CoreClient {
            override val events = MutableSharedFlow<JsonObject>()
            override suspend fun call(method: String, params: JsonObject): JsonElement =
                error("Invalid read-back must fail before the Core call")
        }
        val receipt = stage.outputStream().use { ArchiveTransferFiles.copy(ByteArrayInputStream(fixture), it) }
        assertThrows(IllegalStateException::class.java) {
            runBlocking {
                publishPickedArchive(unreachable, stage, reopened, receipt, picked::outputStream,
                    reopen = { ByteArrayInputStream(byteArrayOf()) })
            }
        }
        assertFalse(reopened.exists())
        assertTrue(stage.readBytes().contentEquals(fixture))
    }

}
