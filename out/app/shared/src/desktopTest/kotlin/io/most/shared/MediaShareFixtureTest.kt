package io.most.shared

import java.nio.file.Files
import kotlin.test.Test
import kotlin.test.assertContentEquals
import kotlin.test.assertEquals
import kotlin.test.assertNull
import kotlin.test.assertTrue

class MediaShareFixtureTest {
    @Test
    fun extensionlessVideoIsStagedWithCorrectTypeAndOriginalBytes() {
        val root = Files.createTempDirectory("mux-share-fixture").toFile()
        try {
            val bytes = byteArrayOf(0, 0, 0, 24) + "ftypqt  ".encodeToByteArray()
            val source = root.resolve("synthetic-blob").apply { writeBytes(bytes) }
            val format = checkNotNull(localMediaFormat("video", "video/*", source::inputStream))
            assertEquals("video/quicktime", format.mime)
            val name = format.filename("../../video")
            val store = AttachmentShareStore(root.resolve("shares").toPath())
            val digest = localFileDigest(source::inputStream)
            val stage = store.stage(digest, name, source.toPath())
            assertEquals("video.mov", stage.fileName.toString())
            assertTrue(source.delete())
            assertContentEquals(bytes, Files.readAllBytes(stage))
        } finally {
            root.deleteRecursively()
        }
    }

    @Test
    fun playbackGetsAnExtensionWithoutCopyingTheBlob() {
        val root = Files.createTempDirectory("mux-video-alias-fixture").toFile()
        try {
            val bytes = byteArrayOf(0, 0, 0, 24) + "ftypisom".encodeToByteArray()
            val source = root.resolve("digest").apply { writeBytes(bytes) }
            val alias = checkNotNull(videoFileAlias(source.path, "video/*", root))
            assertEquals("mp4", alias.extension)
            assertTrue(Files.isSameFile(source.toPath(), alias.toPath()))
            assertTrue(alias.delete())
            assertContentEquals(bytes, source.readBytes())
        } finally {
            root.deleteRecursively()
        }
    }

    @Test
    fun emptyAndUnknownWildcardAreNotMislabelled() {
        assertNull(localMediaFormat("picture", "image/jpeg") { byteArrayOf().inputStream() })
        assertNull(localMediaFormat("picture", "image/*") { "fixture".byteInputStream() })
        val png = byteArrayOf(0x89.toByte()) + "PNG\r\n\u001a\n".encodeToByteArray()
        assertEquals(LocalMediaFormat("image/png", "png"),
            localMediaFormat("incorrect.jpg", "image/jpeg") { png.inputStream() })
    }
}
