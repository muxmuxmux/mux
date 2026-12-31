package io.most.app

import android.content.Context
import io.most.shared.AccountExportGuide
import io.most.shared.CoreError
import java.io.File
import java.net.URI
import java.net.HttpURLConnection
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.withContext
import kotlinx.serialization.json.booleanOrNull
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.put
import kotlin.coroutines.coroutineContext

internal const val LINKED_IN_ARCHIVE_MAX_BYTES = 512L * 1024 * 1024
private const val DOWNLOAD_TIMEOUT_MS = 20_000
internal const val LINKED_IN_ARCHIVE_SPACE_RESERVE = 96L * 1024 * 1024

internal class ReadyArchiveFailure(val issue: String, val guidance: String? = null) : Exception()

internal suspend fun importReadyArchive(
    accountId: String, archiveKey: String, url: URI, cookies: String, userAgent: String,
    keepWaiting: Boolean = false, incremental: Boolean = false,
    instagramDeliveryProfile: String? = null,
    archiveFD: Int? = null,
    onReceipt: suspend (String) -> Unit = {},
): String {
    val result = AndroidCore.call("directory.import_ready_archive", buildJsonObject {
        put("account_id", accountId)
        put("archive_key", archiveKey)
        put("url", url.toString())
        put("cookie", cookies)
        instagramDeliveryProfile?.let { put("instagram_delivery_profile", it) }
        archiveFD?.let { put("archive_fd", it) }
        put("user_agent", userAgent)
        put("keep_waiting", keepWaiting)
        put("incremental", incremental)
    }).jsonObject
    if (result["status"]?.jsonPrimitive?.content == "imported") {
        result["archive_key"]?.jsonPrimitive?.content?.takeIf(String::isNotBlank)?.let { onReceipt(it) }
        return ""
    }
    return result["issue"]?.jsonPrimitive?.content ?: "archive"
}

internal fun verifiedLinkedInDownloadUrl(url: String, pageUrl: String): URI? = runCatching {
    val page = URI(pageUrl)
    val target = URI(url)
    target.takeIf {
        page.scheme == "https" && page.host == "www.linkedin.com" && page.port in setOf(-1, 443) &&
            it.scheme == page.scheme && it.host == page.host && it.port in setOf(-1, 443) &&
            it.rawUserInfo == null && it.rawFragment == null && it.rawPath.orEmpty().startsWith('/') &&
            it.rawPath != page.rawPath
    }
}.getOrNull()

/** The browser's raw URL and headers never enter diagnostics. */
internal fun rejectedLinkedInArchiveCallback(url: String): String {
    val label = providerDestinationDiagnostic(url, exportPolicy(AccountExportGuide.LinkedIn))
    if (label.classification == ProviderDestinationDiagnostic.Allowed &&
        runCatching { URI(url).host.equals("linkedin.com", ignoreCase = true) }.getOrDefault(false)
    ) {
        return providerRejectedFileDestinationDiagnostic(
            ProviderDestinationLabel(ProviderDestinationDiagnostic.HttpsOrigin, ProviderOriginFamily.LinkedInBare))
    }
    return providerRejectedFileDestinationDiagnostic(label)
}

internal fun requireLinkedInArchiveTarget(
    signal: ArchiveDownloadSignal,
    pageUrl: String,
    selectedGeneration: Int?,
    currentGeneration: Int?,
): LinkedInArchiveTarget = linkedInArchiveTarget(signal, pageUrl, selectedGeneration, currentGeneration)
    ?: run {
        providerExportLog("linkedin", rejectedLinkedInArchiveCallback(signal.url))
        throw ReadyArchiveFailure("link_origin")
    }

internal suspend fun linkedInArchiveImported(accountId: String, archiveKey: String): Boolean =
    AndroidCore.call("directory.linkedin_archive_imported", buildJsonObject {
        put("account_id", accountId)
        put("archive_key", archiveKey)
    }).jsonObject["imported"]?.jsonPrimitive?.booleanOrNull == true

internal suspend fun downloadLinkedInArchive(
    context: Context,
    accountId: String,
    archiveKey: String,
    url: URI,
    scopedCookies: String,
    userAgent: String,
    partial: Boolean,
    reimport: Boolean = false,
) = withContext(Dispatchers.IO) {
    if (!reimport && linkedInArchiveImported(accountId, archiveKey)) return@withContext
    when (val issue = importReadyArchive(accountId, archiveKey, url, scopedCookies, userAgent, keepWaiting = partial)) {
        "" -> return@withContext
        "ranges" -> Unit
        else -> throw ReadyArchiveFailure(issue)
    }
    val connection = url.toURL().openConnection() as HttpURLConnection
    val staging = File.createTempFile("linkedin-archive-", ".zip", context.cacheDir)
    try {
        connection.instanceFollowRedirects = false
        connection.connectTimeout = DOWNLOAD_TIMEOUT_MS
        connection.readTimeout = DOWNLOAD_TIMEOUT_MS
        connection.setRequestProperty("User-Agent", userAgent)
        connection.setRequestProperty("Cookie", scopedCookies)
        connection.setRequestProperty("Accept", "application/zip, application/octet-stream")
        if (connection.responseCode != HttpURLConnection.HTTP_OK) throw ReadyArchiveFailure("download")
        if (connection.contentType.orEmpty().startsWith("text/html", ignoreCase = true)) throw ReadyArchiveFailure("link_response")
        // A chunked response has no declared length; the stream stays bounded by the same limits.
        val length = connection.contentLengthLong
        val limit = if (length < 0) LINKED_IN_ARCHIVE_MAX_BYTES else length
        if (length >= 0 && length < 4 || limit > LINKED_IN_ARCHIVE_MAX_BYTES || limit + LINKED_IN_ARCHIVE_SPACE_RESERVE > context.cacheDir.usableSpace) {
            throw ReadyArchiveFailure("storage")
        }
        connection.inputStream.buffered().use { input ->
            val signature = ByteArray(4)
            var filled = 0
            while (filled < signature.size) {
                val read = input.read(signature, filled, signature.size - filled)
                if (read <= 0) throw ReadyArchiveFailure("download")
                filled += read
            }
            if (!validLinkedInArchivePrefix(signature)) throw ReadyArchiveFailure("archive_not_zip")
            staging.outputStream().buffered().use { output ->
                output.write(signature)
                val buffer = ByteArray(64 * 1024)
                var written = signature.size.toLong()
                while (true) {
                    coroutineContext.ensureActive()
                    val read = input.read(buffer)
                    if (read < 0) break
                    written += read
                    if (written > limit || read + LINKED_IN_ARCHIVE_SPACE_RESERVE > context.cacheDir.usableSpace) {
                        throw ReadyArchiveFailure("storage")
                    }
                    output.write(buffer, 0, read)
                }
                if (length >= 0 && written != length) throw ReadyArchiveFailure("download")
            }
        }
        importLinkedInStagedArchive(accountId, archiveKey, partial, staging)
    } finally {
        connection.disconnect()
        staging.delete()
    }
}

internal suspend fun importLinkedInStagedArchive(accountId: String, archiveKey: String, partial: Boolean, file: File) {
    try {
        AndroidCore.call("directory.import", buildJsonObject {
            put("account_id", accountId)
            put("archive_key", archiveKey)
            put("keep_waiting", partial)
            put("path", file.absolutePath)
        })
    } catch (error: CoreError) {
        // Core reports parser failures with fixed messages that name the unreadable part.
        android.util.Log.i("MuxProviderExport", "linkedin local archive import stopped")
        throw ReadyArchiveFailure("archive", error.message)
    }
}
