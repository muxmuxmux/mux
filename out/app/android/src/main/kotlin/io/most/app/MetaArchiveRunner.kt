package io.most.app

import android.content.Context
import android.os.ParcelFileDescriptor
import android.os.SystemClock
import io.most.shared.AccountExportGuide
import io.most.shared.AppBusy
import java.io.Closeable
import java.io.File
import java.net.URI
import java.time.ZonedDateTime
import java.time.format.DateTimeFormatter
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.launch
import kotlinx.coroutines.sync.Semaphore
import kotlinx.coroutines.sync.withPermit
import kotlinx.coroutines.withTimeoutOrNull
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.booleanOrNull
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.intOrNull
import kotlinx.serialization.json.longOrNull
import kotlinx.serialization.json.put

internal data class MetaArchivePart(
    val accountId: String, val profile: String, val guide: AccountExportGuide, val operationKey: String?,
    val manifestDigest: String, val partCount: Int, val partIndex: Int, val collectionKey: String,
)

internal enum class MetaArchiveEnqueue { Accepted, AlreadyQueued, Full, Unverified }
internal enum class MetaArchivePartState { Pending, Downloading, WaitingRetry, Ready, Committing, Committed, NeedsGesture, Failed, Uncertain }
internal enum class MetaArchiveReceiptState { Missing, Committed, Invalid, Unknown }
internal enum class MetaArchiveCommitResult { ReportedSuccess, Rejected, NeedsGesture, Busy, Unknown }

internal class MetaArchiveWork(
    val part: MetaArchivePart, val signal: ArchiveDownloadSignal, val session: String, val cacheDir: File,
)

internal interface MetaStagedArchive : Closeable {
    val fd: Int
}

internal sealed interface MetaArchiveTransferResult {
    data class Ready(val file: MetaStagedArchive) : MetaArchiveTransferResult
    data class TemporaryFailure(val retryAfterMs: Long?) : MetaArchiveTransferResult
    data object NeedsGesture : MetaArchiveTransferResult
    data object Failed : MetaArchiveTransferResult
}

private const val QueueLimit = 16
private const val HistoryLimit = 64
private const val DownloadAttempts = 3
// Match Core's multipart processing window. A waiting file has its own bound; its
// transfer budget begins after it gets a staging slot.
private const val QueueWaitMs = 30 * 60_000L
private const val PartBudgetMs = 30 * 60_000L

/** Process-owned transfer state. Core's receipts are the sole durable source of success. */
internal class MetaArchiveQueue(
    private val scope: CoroutineScope,
    private val elapsed: () -> Long,
    private val sessionMatches: (MetaArchiveWork) -> Boolean,
    private val inspect: suspend (MetaArchivePart) -> MetaArchiveReceiptState,
    private val download: suspend (MetaArchiveWork) -> MetaArchiveTransferResult,
    private val commit: suspend (MetaArchiveWork, MetaStagedArchive) -> MetaArchiveCommitResult,
) {
    private val lock = Any()
    private val downloads = Semaphore(2)
    // At most two downloads plus the file being committed can occupy private scratch at once.
    private val staging = Semaphore(3)
    private val commits = Semaphore(1)
    private val active = mutableSetOf<MetaArchivePart>()
    private val state = MutableStateFlow<Map<MetaArchivePart, MetaArchivePartState>>(emptyMap())
    val states = state.asStateFlow()

    fun enqueue(work: MetaArchiveWork): MetaArchiveEnqueue {
        val part = work.part
        synchronized(lock) {
            if (part in active || state.value[part] == MetaArchivePartState.Committed) {
                return MetaArchiveEnqueue.AlreadyQueued
            }
            if (active.size >= QueueLimit) return MetaArchiveEnqueue.Full
            active += part
            update(part, MetaArchivePartState.Pending)
        }
        val busy = AppBusy.hold("account export")
        scope.launch {
            var stageSlot = false
            try {
                val acquired = withTimeoutOrNull(QueueWaitMs) {
                    staging.acquire()
                    stageSlot = true
                    true
                }
                update(part, if (acquired == true) process(work, elapsed() + PartBudgetMs) else MetaArchivePartState.NeedsGesture)
            } catch (e: CancellationException) {
                update(part, if (state.value[part] == MetaArchivePartState.Committing) {
                    MetaArchivePartState.Uncertain
                } else MetaArchivePartState.NeedsGesture)
                throw e
            } catch (_: Exception) {
                update(part, MetaArchivePartState.Uncertain)
            } finally {
                if (stageSlot) staging.release()
            }
        }.invokeOnCompletion {
            synchronized(lock) { active -= part }
            busy.release()
        }
        return MetaArchiveEnqueue.Accepted
    }

    private fun update(part: MetaArchivePart, next: MetaArchivePartState) = synchronized(lock) {
        val updated = LinkedHashMap(state.value)
        updated.remove(part)
        updated[part] = next
        while (updated.size > HistoryLimit) {
            val old = updated.keys.firstOrNull { it !in active } ?: break
            updated.remove(old)
        }
        state.value = updated
    }

    private suspend fun verifiedStatus(work: MetaArchiveWork): MetaArchivePartState? {
        if (!sessionMatches(work)) return MetaArchivePartState.NeedsGesture
        return when (inspect(work.part)) {
            MetaArchiveReceiptState.Committed -> MetaArchivePartState.Committed
            MetaArchiveReceiptState.Invalid -> MetaArchivePartState.NeedsGesture
            MetaArchiveReceiptState.Unknown -> MetaArchivePartState.Uncertain
            MetaArchiveReceiptState.Missing -> null
        }
    }

    private suspend fun process(work: MetaArchiveWork, deadline: Long): MetaArchivePartState {
        val part = work.part
        for (attempt in 0 until DownloadAttempts) {
            var staged: MetaStagedArchive? = null
            try {
                val remaining = deadline - elapsed()
                if (remaining <= 0) return MetaArchivePartState.NeedsGesture
                var existing: MetaArchivePartState? = null
                val result = withTimeoutOrNull(remaining) {
                    downloads.withPermit {
                        existing = verifiedStatus(work)
                        if (existing != null) null else {
                            update(part, MetaArchivePartState.Downloading)
                            download(work).also { staged = (it as? MetaArchiveTransferResult.Ready)?.file }
                        }
                    }
                }
                existing?.let { return it }
                when (result) {
                    is MetaArchiveTransferResult.Ready -> {
                        update(part, MetaArchivePartState.Ready)
                        return commitReady(work, result.file, deadline)
                    }
                    is MetaArchiveTransferResult.TemporaryFailure -> {
                        val wait = maxOf(2_000L shl attempt, result.retryAfterMs ?: 0)
                        if (attempt + 1 == DownloadAttempts || wait >= deadline - elapsed()) {
                            return MetaArchivePartState.NeedsGesture
                        }
                        update(part, MetaArchivePartState.WaitingRetry)
                        delay(wait)
                    }
                    MetaArchiveTransferResult.Failed -> return MetaArchivePartState.Failed
                    MetaArchiveTransferResult.NeedsGesture, null -> return MetaArchivePartState.NeedsGesture
                }
            } finally {
                runCatching { staged?.close() }
            }
        }
        return MetaArchivePartState.NeedsGesture
    }

    private suspend fun commitReady(work: MetaArchiveWork, file: MetaStagedArchive, deadline: Long): MetaArchivePartState {
        for (attempt in 0 until DownloadAttempts) {
            val finished = commits.withPermit {
                verifiedStatus(work)?.let { return@withPermit it }
                if (elapsed() >= deadline) return@withPermit MetaArchivePartState.NeedsGesture
                update(work.part, MetaArchivePartState.Committing)
                val reported = try { commit(work, file) }
                catch (e: CancellationException) { throw e }
                catch (_: Exception) { MetaArchiveCommitResult.Unknown }
                if (reported == MetaArchiveCommitResult.Busy) null else completionAfterCommit(work.part, reported)
            }
            if (finished != null) return finished
            // Core rejected admission before reading the descriptor. Check the exact receipt
            // again on the next attempt and keep the staged file instead of downloading it again.
            val wait = 2_000L shl attempt
            if (attempt + 1 == DownloadAttempts || wait >= deadline - elapsed()) break
            update(work.part, MetaArchivePartState.WaitingRetry)
            delay(wait)
        }
        return verifiedStatus(work) ?: MetaArchivePartState.NeedsGesture
    }

    private suspend fun completionAfterCommit(part: MetaArchivePart, reported: MetaArchiveCommitResult): MetaArchivePartState =
        when (inspect(part)) {
            MetaArchiveReceiptState.Committed -> MetaArchivePartState.Committed
            MetaArchiveReceiptState.Missing -> when (reported) {
                MetaArchiveCommitResult.ReportedSuccess, MetaArchiveCommitResult.Unknown -> MetaArchivePartState.Uncertain
                MetaArchiveCommitResult.Busy -> MetaArchivePartState.NeedsGesture
                MetaArchiveCommitResult.Rejected -> MetaArchivePartState.Failed
                MetaArchiveCommitResult.NeedsGesture -> MetaArchivePartState.NeedsGesture
            }
            MetaArchiveReceiptState.Invalid -> MetaArchivePartState.NeedsGesture
            MetaArchiveReceiptState.Unknown -> MetaArchivePartState.Uncertain
        }
}

internal object MetaArchiveRunner {
    private val queue = MetaArchiveQueue(
        CoroutineScope(SupervisorJob() + Dispatchers.IO), SystemClock::elapsedRealtime,
        sessionMatches = { currentMetaSession(it.part.guide)?.let { s -> s.profile == it.part.profile && s.session == it.session } == true },
        inspect = ::inspectMetaArchivePart,
        download = ::downloadMetaArchivePart,
        commit = ::commitMetaArchivePart,
    )
    val states = queue.states

    /** The browser has verified the account/card/part and admitted this GET before calling. */
    fun enqueue(context: Context, part: MetaArchivePart, signal: ArchiveDownloadSignal): MetaArchiveEnqueue {
        val url = runCatching { URI(signal.url) }.getOrNull() ?: return MetaArchiveEnqueue.Unverified
        if (signal.selection != null || signal.issue != null ||
            part.guide == AccountExportGuide.LinkedIn || !isMetaArchiveDelivery(part.guide, url) ||
            exportPolicy(part.guide).acceptsSetup(signal.url) || signal.url.length > 16_384 ||
            signal.userAgent.length > 1024 || part.partCount !in 1..1000 || part.partIndex !in 1..part.partCount ||
            part.accountId.isBlank() || !isArchiveDigest(part.collectionKey) || !isArchiveDigest(part.manifestDigest) ||
            !isArchiveDigest(part.profile) || !part.operationKey.isNullOrEmpty() && !isArchiveDigest(part.operationKey)
        ) return MetaArchiveEnqueue.Unverified
        val session = currentMetaSession(part.guide)?.takeIf { it.profile == part.profile }
            ?: return MetaArchiveEnqueue.Unverified
        return queue.enqueue(MetaArchiveWork(part, detachMetaArchiveHeaders(signal), session.session,
            context.applicationContext.cacheDir))
    }
}

private fun isArchiveDigest(value: String): Boolean = value.length == 64 && value.all { it in '0'..'9' || it in 'a'..'f' }

private suspend fun inspectMetaArchivePart(part: MetaArchivePart): MetaArchiveReceiptState {
    val strong = !part.operationKey.isNullOrEmpty()
    val method = if (strong) "directory.archive_collection.resolve" else "directory.archive_collection"
    val response = try {
        if (!strong && !verifyMetaExportProfile(part.accountId, part.profile)) return MetaArchiveReceiptState.Invalid
        AndroidCore.call(method, buildJsonObject {
            put("account_id", part.accountId)
            put("manifest_digest", part.manifestDigest)
            put("part_count", part.partCount)
            if (strong) {
                put("operation_key", part.operationKey)
                put("profile", part.profile)
            } else {
                put("archive_key", part.collectionKey)
                put("read_only", true)
            }
        }) as? JsonObject
    } catch (e: CancellationException) { throw e }
    catch (_: Exception) { return MetaArchiveReceiptState.Unknown }
    return metaArchiveReceiptState(part, response, strong)
}

internal fun metaArchiveReceiptState(part: MetaArchivePart, result: JsonObject?, strong: Boolean): MetaArchiveReceiptState {
    if (result == null) return MetaArchiveReceiptState.Unknown
    val row = if (strong) {
        if ((result["found"] as? JsonPrimitive)?.booleanOrNull != true) return MetaArchiveReceiptState.Invalid
        result["collection"] as? JsonObject ?: return MetaArchiveReceiptState.Unknown
    } else result
    if (row.text("key") != part.collectionKey || row.text("manifest_digest") != part.manifestDigest ||
        (row["part_count"] as? JsonPrimitive)?.intOrNull != part.partCount ||
        row.text("state") !in setOf("partial", "complete")
    ) return MetaArchiveReceiptState.Invalid
    val parts = row["parts"] as? JsonArray ?: return MetaArchiveReceiptState.Unknown
    val exact = parts.filterIsInstance<JsonObject>().singleOrNull {
        (it["index"] as? JsonPrimitive)?.intOrNull == part.partIndex
    } ?: return MetaArchiveReceiptState.Unknown
    val verified = exact.text("state") in setOf("imported", "checked")
    return when {
        !verified -> MetaArchiveReceiptState.Missing
        ((row["completed_parts"] as? JsonPrimitive)?.intOrNull ?: 0) in 1..part.partCount &&
            (exact["imported_at"] as? JsonPrimitive)?.longOrNull?.let { it > 0 } == true &&
            exact.text("content_digest")?.let(::isArchiveDigest) == true -> MetaArchiveReceiptState.Committed
        else -> MetaArchiveReceiptState.Unknown
    }
}

private suspend fun commitMetaArchivePart(work: MetaArchiveWork, stage: MetaStagedArchive): MetaArchiveCommitResult {
    val part = work.part
    val result = AndroidCore.call("directory.import_ready_archive", buildJsonObject {
        put("account_id", part.accountId)
        put("collection_key", part.collectionKey)
        put("archive_key", part.collectionKey)
        put("manifest_digest", part.manifestDigest)
        put("part_index", part.partIndex)
        put("part_count", part.partCount)
        put("url", work.signal.url)
        put("instagram_delivery_profile", part.profile)
        put("archive_fd", stage.fd)
        put("user_agent", work.signal.userAgent)
        put("incremental", true)
        put("keep_waiting", true)
        if (!part.operationKey.isNullOrEmpty()) {
            put("operation_key", part.operationKey)
            put("profile", part.profile)
        }
    }) as? JsonObject ?: error("Unknown archive import outcome")
    if (result.text("status") == "imported") return MetaArchiveCommitResult.ReportedSuccess
    val issue = result.text("issue")?.takeIf { it.isNotBlank() } ?: error("Unknown archive import outcome")
    return when (issue) {
        "busy" -> MetaArchiveCommitResult.Busy
        "sign_in", "instagram_archive_sign_in", "unavailable", "account", "collection", "link_origin" -> MetaArchiveCommitResult.NeedsGesture
        else -> MetaArchiveCommitResult.Rejected
    }
}

private suspend fun downloadMetaArchivePart(work: MetaArchiveWork): MetaArchiveTransferResult {
    var descriptor: ParcelFileDescriptor? = null
    var transient: MetaArchiveTransferResult.TemporaryFailure? = null
    try {
        val part = work.part
        val result = downloadInstagramArchive(work.cacheDir, part.profile, work.signal, part.guide, work.session,
            onTemporaryFailure = { transient = MetaArchiveTransferResult.TemporaryFailure(it) }) { fd ->
            descriptor = ParcelFileDescriptor.fromFd(fd)
            MetaReadyResult.Imported
        }
        if (result == MetaReadyResult.Imported) {
            val file = checkNotNull(descriptor)
            return MetaArchiveTransferResult.Ready(object : MetaStagedArchive {
                override val fd: Int get() = file.fd
                override fun close() = file.close()
            }).also { descriptor = null }
        }
        transient?.let { return it }
        val reason = (result as? MetaReadyResult.Failure)?.reason
        return if (reason in setOf("sign_in", "instagram_archive_sign_in", "unavailable", "link_origin", "instagram_archive_html")) {
            MetaArchiveTransferResult.NeedsGesture
        } else MetaArchiveTransferResult.Failed
    } finally {
        runCatching { descriptor?.close() }
    }
}

private fun JsonObject.text(key: String): String? = (get(key) as? JsonPrimitive)?.content

internal fun metaArchiveRetryAfter(value: String?, nowMs: Long): Long? {
    val header = value?.trim()?.takeIf { it.isNotEmpty() } ?: return null
    if (header.all { it in '0'..'9' }) return (header.toLongOrNull() ?: Long.MAX_VALUE).coerceAtMost(Long.MAX_VALUE / 1000) * 1000
    return runCatching { (ZonedDateTime.parse(header, DateTimeFormatter.RFC_1123_DATE_TIME).toInstant().toEpochMilli() - nowMs).coerceAtLeast(0) }
        .getOrNull()
}
