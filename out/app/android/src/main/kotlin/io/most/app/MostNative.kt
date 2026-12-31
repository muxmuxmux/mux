package io.most.app

import android.webkit.CookieManager
import io.most.shared.AccountExportGuide
import io.most.shared.MostJson
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.put
import java.net.URI

/** JNI binding of libmost's C ABI (core-api.md); see src/main/cpp/most_jni.c. */
object MostNative {
    init {
        System.loadLibrary("most")
        System.loadLibrary("most_jni")
    }

    @Volatile
    var eventSink: ((ByteArray) -> Unit)? = null

    @JvmStatic
    external fun nativeInit(config: ByteArray): ByteArray

    @JvmStatic
    external fun nativeCall(request: ByteArray): ByteArray

    @JvmStatic
    private external fun nativeManagedCutover(seed: ByteArray): ByteArray?

    internal fun managedCutover(seed: ByteArray): ByteArray? = nativeManagedCutover(seed)

    @JvmStatic
    private external fun nativeNanoTranslationPrompt(request: ByteArray): ByteArray

    fun nanoTranslationPrompt(from: String, to: String, text: String): String {
        val request = buildJsonObject {
            put("from", from)
            put("to", to)
            put("text", text)
        }
        val response = MostJson.parseToJsonElement(
            nativeNanoTranslationPrompt(request.toString().encodeToByteArray()).decodeToString()
        ).jsonObject
        val prompt = response["result"] as? JsonPrimitive
        check(response["ok"] == JsonPrimitive(true) && prompt?.isString == true) {
            "Could not prepare the on-device translation prompt"
        }
        return prompt.content
    }

    @JvmStatic
    external fun nativeBackup(request: ByteArray): ByteArray

    @JvmStatic
    external fun nativeAnalyzerReady(): Boolean

    @JvmStatic
    external fun nativeAnalyzerSample(flags: Int)

    @JvmStatic
    external fun nativeAnalyzerModelDescriptor(): ByteArray?

    @JvmStatic
    external fun nativeProvisionAnalyzer(fd: Int): Boolean

    @JvmStatic
    external fun nativeUnloadAnalyzer()

    @JvmStatic
    external fun nativeShutdown()

    @JvmStatic
    fun instagramArchiveCookies(location: ByteArray, profile: ByteArray): ByteArray? {
        val url = location.decodeToString()
        val destination = runCatching { URI(url) }.getOrNull() ?: return null
        if (!isInstagramArchiveDelivery(destination)) return null
        val before = currentMetaSession(AccountExportGuide.Instagram) ?: return null
        if (before.profile != profile.decodeToString()) return null
        val cookies = CookieManager.getInstance().getCookie(url).orEmpty()
        if (currentMetaSession(AccountExportGuide.Instagram) != before) return null
        if (cookies.any { it == '\r' || it == '\n' || it == '\u0000' }) return null
        return cookies.encodeToByteArray()
    }

    /** Called by the core from its own threads; must return quickly. */
    @JvmStatic
    fun onEvent(json: ByteArray) {
        eventSink?.invoke(json)
    }
}
