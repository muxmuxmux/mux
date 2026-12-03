package io.most.shared

import java.io.ByteArrayInputStream
import java.io.ByteArrayOutputStream
import java.io.File
import java.io.IOException
import java.io.InputStream
import java.nio.file.Files
import java.security.MessageDigest
import java.util.zip.ZipEntry
import java.util.zip.ZipOutputStream
import kotlin.test.AfterTest
import kotlin.test.Test
import kotlin.test.assertContentEquals
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith
import kotlin.test.assertFalse
import kotlin.test.assertTrue

private fun resource(name: String): ByteArray =
    MuxVoicesInstallTest::class.java.getResourceAsStream("/muxvoices/$name")!!.use { it.readBytes() }

private fun sha(b: ByteArray) = MessageDigest.getInstance("SHA-256").digest(b).joinToString("") { "%02x".format(it) }

/** Remote files served from memory, with ranges; [failAfter] cuts a transfer after that many bytes. */
private class FakeSource(val files: Map<String, ByteArray>) : RangeSource {
    val requests = mutableListOf<Pair<Long, Long?>>()
    var failAfter: Long? = null

    override fun length(url: String) = files.getValue(url).size.toLong()

    override fun open(url: String, from: Long, to: Long?): InputStream {
        requests += from to to
        val data = files.getValue(url)
        val end = (to ?: (data.size - 1L)).coerceAtMost(data.size - 1L)
        val slice = data.copyOfRange(from.toInt(), (end + 1).toInt())
        val limit = failAfter
        if (limit == null || limit >= slice.size) return ByteArrayInputStream(slice)
        return object : InputStream() {
            var pos = 0
            override fun read(): Int = if (pos >= limit) throw IOException("connection reset") else slice[pos++].toInt() and 0xff
            override fun read(b: ByteArray, off: Int, len: Int): Int {
                if (pos >= limit) throw IOException("connection reset")
                val n = minOf(len.toLong(), limit - pos).toInt()
                System.arraycopy(slice, pos, b, off, n)
                pos += n
                return n
            }
        }
    }
}

class MuxVoicesInstallTest {
    private val roots = mutableListOf<File>()
    private fun root() = Files.createTempDirectory("muxvoices").toFile().also { roots += it }

    @AfterTest
    fun cleanup() = roots.forEach { it.deleteRecursively() }

    // ---- bzip2 and tar ----

    private fun untar(bytes: ByteArray): Map<String, ByteArray> {
        val out = LinkedHashMap<String, ByteArray>()
        readTar(Bzip2InputStream(ByteArrayInputStream(bytes))) { name, size, data ->
            out[name] = data.readBytes().also { assertEquals(size, it.size.toLong(), name) }
        }
        return out
    }

    @Test
    fun bzip2AndTarDecodeEveryFileExactly() {
        val files = untar(resource("sample.tar.bz2"))
        val expected = mapOf(
            "pkg/a.txt" to "5891b5b522d5df086d0ff0b110fbd9d21bb4fc7163af34d08286a2e846f6be03",
            "pkg/runs.bin" to "35c0c0952d8807954845bf7efff5d3c0d6ee13080331994f3518974f7a113499",
            "pkg/all.bin" to "785b0751fc2c53dc14a4ce3d800e69ef9ce1009eb327ccf458afe09c242c26c9",
            // About 330 KB at block size 100k: four blocks.
            "pkg/text.txt" to "42794f06c9c2efc54eb13a3adac18286698a5eed81e1b77aec5147f329a1b385",
            "pkg/" + "long-directory-name/".repeat(6) + "file-with-a-long-name.txt" to
                "1272a49868c41260330ce643f91dffd1114abc24bf149dfb4ebfb8833bbe5670",
            "pkg/empty.bin" to "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855",
        )
        assertEquals(expected.keys, files.keys)
        for ((name, hash) in expected) assertEquals(hash, sha(files.getValue(name)), name)
    }

    @Test
    fun concatenatedStreamsAreReadOneAfterAnother() {
        val out = Bzip2InputStream(ByteArrayInputStream(resource("multistream.bz2"))).readBytes()
        assertEquals("a3712c2c34c6119f2331d983b9b4c688d6eb14cccee79ea480e75da24302c6d3", sha(out))
    }

    @Test
    fun corruptBzip2IsRefused() {
        val bad = resource("sample.tar.bz2").copyOf().also { it[2000] = (it[2000].toInt() xor 0x40).toByte() }
        assertFailsWith<IOException> { Bzip2InputStream(ByteArrayInputStream(bad)).readBytes() }
        assertFailsWith<IOException> { Bzip2InputStream(ByteArrayInputStream("not bzip".toByteArray())) }
        val truncated = resource("sample.tar.bz2").copyOf(10_000)
        assertFailsWith<IOException> { Bzip2InputStream(ByteArrayInputStream(truncated)).readBytes() }
    }

    // ---- installing ----

    private fun zipOf(vararg entries: Pair<String, ByteArray>): ByteArray {
        val bytes = ByteArrayOutputStream()
        ZipOutputStream(bytes).use { z ->
            for ((name, data) in entries) {
                z.putNextEntry(ZipEntry(name))
                z.write(data)
                z.closeEntry()
            }
        }
        return bytes.toByteArray()
    }

    // Incompressible, so the engine entry is about as large in the archive as on disk.
    private val engine = ByteArray(300_000).also { java.util.Random(1).nextBytes(it) }
    private val aar = zipOf("classes.jar" to ByteArray(5000) { 1 }, "jni/arm64-v8a/libsherpa-onnx-jni.so" to engine,
        "jni/x86_64/libsherpa-onnx-jni.so" to ByteArray(200_000) { 2 })
    private val voice = resource("sample.tar.bz2")

    private fun compressedSize(zip: ByteArray, name: String): Long {
        val tailStart = maxOf(0, zip.size - 65_557)
        return findZipEntry(zip.copyOfRange(tailStart, zip.size), tailStart.toLong()) { a, b -> zip.copyOfRange(a.toInt(), b.toInt() + 1) }
            .first { it.name == name }.compressedSize
    }

    private fun assets(voiceSha: String = sha(voice)) = listOf(
        VoiceAsset.ZipEntry("engine", "https://example.com/engine.aar", "jni/arm64-v8a/libsherpa-onnx-jni.so", sha(engine),
            engine.size.toLong(), compressedSize(aar, "jni/arm64-v8a/libsherpa-onnx-jni.so"), "engine/libsherpa-onnx-jni.so"),
        VoiceAsset.Archive("kristin", "https://example.com/kristin.tar.bz2", voiceSha, voice.size.toLong(), VoiceAsset.Format.TarBz2) { entry ->
            when (entry) {
                "pkg/a.txt" -> "kristin/tokens.txt"
                "pkg/text.txt" -> "kristin/model.onnx"
                else -> null
            }
        },
    )

    private val source get() = FakeSource(mapOf("https://example.com/engine.aar" to aar, "https://example.com/kristin.tar.bz2" to voice))

    @Test
    fun installsOnlyWhatIsKeptAndChecked() {
        val r = root()
        val inst = MuxVoicesInstaller(r, assets(), source)
        assertFalse(inst.isInstalled())
        val seen = mutableListOf<Long>()
        inst.install { done, _ -> seen += done }
        assertTrue(inst.isInstalled())
        assertContentEquals(engine, File(r, "installed/engine/libsherpa-onnx-jni.so").readBytes())
        assertEquals("hello\n", File(r, "installed/kristin/tokens.txt").readText())
        assertFalse(File(r, "installed/pkg").exists(), "entries that aren't kept are skipped")
        assertFalse(File(r, "download").exists(), "partial files are gone after the install")
        assertEquals(inst.totalDownloadBytes, seen.last())
        assertTrue(seen.zipWithNext().all { (a, b) -> b >= a }, "progress only moves forward")
    }

    @Test
    fun onlyTheEngineEntryIsTransferredFromTheArchive() {
        val r = root()
        val src = source
        MuxVoicesInstaller(r, assets(), src).install { _, _ -> }
        val transferred = src.requests.sumOf { (from, to) -> to!! - from + 1 }
        assertTrue(transferred < aar.size + voice.size, "not the whole archive: $transferred")
    }

    @Test
    fun anInterruptedDownloadResumesFromTheSavedBytes() {
        val r = root()
        var progress = 0L
        // Stops once the engine is saved, before the voice.
        val first = MuxVoicesInstaller(r, assets(), source, shouldStop = { progress >= 250_000 })
        assertFailsWith<MuxVoicesInstaller.StoppedException> { first.install { d, _ -> progress = d } }
        assertTrue(first.downloadedBytes() >= 250_000)
        val src = source
        MuxVoicesInstaller(r, assets(), src).install { _, _ -> }
        val transferred = src.requests.sumOf { (from, to) -> to!! - from + 1 }
        assertTrue(transferred < voice.size + 100_000, "the saved engine is not fetched again: $transferred")
        assertTrue(File(r, "installed/version").isFile)
    }

    @Test
    fun aDroppedConnectionKeepsWhatArrived() {
        val r = root()
        val src = source.also { it.failAfter = 10_000 }
        assertFailsWith<IOException> { MuxVoicesInstaller(r, assets(), src).install { _, _ -> } }
        assertTrue(MuxVoicesInstaller(r, assets(), src).downloadedBytes() >= 10_000)
        src.failAfter = null
        MuxVoicesInstaller(r, assets(), src).install { _, _ -> }
        assertTrue(MuxVoicesInstaller(r, assets(), src).isInstalled())
    }

    @Test
    fun aFileThatFailsItsCheckIsNotInstalledAndIsDownloadedAgain() {
        val r = root()
        val inst = MuxVoicesInstaller(r, assets(voiceSha = "0".repeat(64)), source)
        val e = assertFailsWith<IOException> { inst.install { _, _ -> } }
        assertEquals("kristin failed its integrity check", e.message)
        assertFalse(inst.isInstalled())
        assertFalse(File(r, "download/kristin.part").exists(), "a bad download is not resumed")
    }

    @Test
    fun aChangedEngineArchiveIsRefused() {
        val r = root()
        val changed = assets().map { if (it is VoiceAsset.ZipEntry) it.copy(downloadBytes = it.downloadBytes + 1) else it }
        assertFailsWith<IOException> { MuxVoicesInstaller(r, changed, source).install { _, _ -> } }
    }

    @Test
    fun archivePathsCannotLeaveTheInstall() {
        val r = root()
        val evil = assets().map {
            if (it is VoiceAsset.Archive) it.copy(keep = { e -> if (e == "pkg/a.txt") "../outside.txt" else null }) else it
        }
        assertFailsWith<IOException> { MuxVoicesInstaller(r, evil, source).install { _, _ -> } }
        assertFalse(File(r, "outside.txt").exists())
    }

    @Test
    fun deleteRemovesTheVoicesAndPartialFiles() {
        val r = root()
        val inst = MuxVoicesInstaller(r, assets(), source)
        inst.install { _, _ -> }
        assertTrue(inst.installedBytes() > 0)
        inst.delete()
        assertFalse(inst.isInstalled())
        assertEquals(0, inst.installedBytes())
    }

    // ---- the pinned catalog ----

    @Test
    fun theCatalogPinsEnglishOnlyAndChecksEverything() {
        for (list in listOf(MuxVoicesCatalog.android, MuxVoicesCatalog.mac)) {
            assertTrue(list.all { it.url.startsWith("https://github.com/k2-fsa/sherpa-onnx/releases/download/") })
            assertTrue(list.all { a -> (if (a is VoiceAsset.ZipEntry) a.sha256 else (a as VoiceAsset.Archive).sha256).matches(Regex("[0-9a-f]{64}")) })
            assertEquals(listOf("engine", "kristin", "john"), list.map { it.name })
        }
        assertEquals(50_667_844, MuxVoicesCatalog.android.sumOf { it.downloadBytes })
        assertEquals(51_142_989, MuxVoicesCatalog.mac.sumOf { it.downloadBytes })
        val kristin = MuxVoicesCatalog.voices.first() as VoiceAsset.Archive
        val john = MuxVoicesCatalog.voices.last() as VoiceAsset.Archive
        val dir = "vits-piper-en_US-kristin-medium-int8/"
        assertEquals("kristin/model.onnx", kristin.keep(dir + "en_US-kristin-medium.onnx"))
        assertEquals("espeak-ng-data/en_dict", kristin.keep(dir + "espeak-ng-data/en_dict"))
        assertEquals(null, kristin.keep(dir + "espeak-ng-data/sk_dict"), "no other language's data")
        assertEquals(null, kristin.keep(dir + "espeak-ng-data/voices/!v/Alex"))
        assertEquals(null, kristin.keep(dir + "MODEL_CARD"))
        assertEquals(null, john.keep("vits-piper-en_US-john-medium-int8/espeak-ng-data/en_dict"), "espeak data comes once")
        assertEquals("john/tokens.txt", john.keep("vits-piper-en_US-john-medium-int8/tokens.txt"))
    }
}
