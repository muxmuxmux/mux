package io.most.app

import io.most.shared.AccountExportGuide
import java.io.File
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.test.advanceTimeBy
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.jsonObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

@OptIn(ExperimentalCoroutinesApi::class)
class MetaArchiveRunnerTest {
    private fun part(index: Int = 1, guide: AccountExportGuide = AccountExportGuide.Instagram) = MetaArchivePart(
        "fixture:${guide.network}", "a".repeat(64), guide, "d".repeat(64),
        "b".repeat(64), 30, index, "c".repeat(64),
    )

    private fun work(part: MetaArchivePart = part()) = MetaArchiveWork(
        part, ArchiveDownloadSignal("https://example.invalid/synthetic", "fixture"), "session", File("."),
    )

    private class Staged : MetaStagedArchive {
        override val fd = 7
        var closed = false
        override fun close() { closed = true }
    }

    @Test
    fun twoDownloadsOverlapOneSerialCommitAndDuplicatesDoNotFetch() = runTest {
        val downloadGates = (1..4).associateWith { CompletableDeferred<Unit>() }
        val commitGate = CompletableDeferred<Unit>()
        val downloads = mutableListOf<Int>()
        val commits = mutableListOf<Int>()
        val durable = mutableSetOf<Int>()
        val files = mutableListOf<Staged>()
        val queue = MetaArchiveQueue(this, { testScheduler.currentTime }, { true }, {
            if (it.partIndex in durable) MetaArchiveReceiptState.Committed else MetaArchiveReceiptState.Missing
        }, {
            downloads += it.part.partIndex
            downloadGates.getValue(it.part.partIndex).await()
            MetaArchiveTransferResult.Ready(Staged().also(files::add))
        }, { w, _ ->
            commits += w.part.partIndex
            commitGate.await()
            durable += w.part.partIndex
            MetaArchiveCommitResult.ReportedSuccess
        })
        (1..4).forEach { assertEquals(MetaArchiveEnqueue.Accepted, queue.enqueue(work(part(it)))) }
        assertEquals(MetaArchiveEnqueue.AlreadyQueued, queue.enqueue(work()))
        runCurrent()
        assertEquals(listOf(1, 2), downloads)
        downloadGates.getValue(1).complete(Unit)
        runCurrent()
        assertEquals(listOf(1), commits)
        assertEquals(listOf(1, 2, 3), downloads)
        downloadGates.getValue(2).complete(Unit)
        runCurrent()
        assertEquals(MetaArchivePartState.Ready, queue.states.value[part(2)])
        assertEquals(listOf(1), commits)
        commitGate.complete(Unit)
        downloadGates.getValue(3).complete(Unit)
        downloadGates.getValue(4).complete(Unit)
        runCurrent()
        assertEquals(setOf(1, 2, 3, 4), commits.toSet())
        assertEquals(4, commits.size)
        assertTrue(files.all { it.closed })
        assertEquals(MetaArchiveEnqueue.AlreadyQueued, queue.enqueue(work(part(4))))
    }

    @Test
    fun retryAfterIsAHardMinimumAndAnAccountSwitchStopsBeforeAnotherFetch() = runTest {
        var valid = true
        val calls = mutableListOf<Long>()
        val queue = MetaArchiveQueue(this, { testScheduler.currentTime }, { valid }, { MetaArchiveReceiptState.Missing }, {
            calls += testScheduler.currentTime
            MetaArchiveTransferResult.TemporaryFailure(8_000)
        }, { _, _ -> error("No successful transfer") })
        queue.enqueue(work())
        runCurrent()
        assertEquals(MetaArchivePartState.WaitingRetry, queue.states.value[part()])
        advanceTimeBy(7_999)
        runCurrent()
        assertEquals(listOf(0L), calls)
        valid = false
        advanceTimeBy(1)
        runCurrent()
        assertEquals(listOf(0L), calls)
        assertEquals(MetaArchivePartState.NeedsGesture, queue.states.value[part()])
    }

    @Test
    fun missedCommitReplyIsResolvedOnlyByTheExactDurablePart() = runTest {
        var committed = false
        var downloads = 0
        var commits = 0
        val queue = MetaArchiveQueue(this, { testScheduler.currentTime }, { true }, {
            if (committed) MetaArchiveReceiptState.Committed else MetaArchiveReceiptState.Missing
        }, {
            downloads++
            MetaArchiveTransferResult.Ready(Staged())
        }, { _, _ ->
            commits++
            throw IllegalStateException("synthetic lost reply")
        })
        queue.enqueue(work())
        runCurrent()
        assertEquals(MetaArchivePartState.Uncertain, queue.states.value[part()])
        assertEquals(1, commits)
        committed = true
        queue.enqueue(work())
        runCurrent()
        assertEquals(MetaArchivePartState.Committed, queue.states.value[part()])
        assertEquals(1, downloads)
        assertEquals(1, commits)
    }

    @Test
    fun busyCommitRechecksTheReceiptAndKeepsTheSameDescriptor() = runTest {
        val file = Staged()
        var inspections = 0
        var commits = 0
        var downloads = 0
        var durable = false
        val queue = MetaArchiveQueue(this, { testScheduler.currentTime }, { true }, {
            inspections++
            if (durable) MetaArchiveReceiptState.Committed else MetaArchiveReceiptState.Missing
        }, {
            downloads++
            MetaArchiveTransferResult.Ready(file)
        }, { _, staged ->
            assertTrue(staged === file)
            commits++
            if (commits == 1) MetaArchiveCommitResult.Busy else {
                durable = true
                MetaArchiveCommitResult.ReportedSuccess
            }
        })
        queue.enqueue(work())
        runCurrent()
        assertFalse(file.closed)
        assertEquals(1, commits)
        assertEquals(2, inspections)
        advanceTimeBy(2_000)
        runCurrent()
        assertEquals(1, downloads)
        assertEquals(2, commits)
        assertTrue(file.closed)
        assertEquals(4, inspections)
        assertEquals(MetaArchivePartState.Committed, queue.states.value[part()])
    }

    @Test
    fun stagedQueueIsBoundedAndEachWaiterHasItsOwnTransferWindow() = runTest {
        val hold = CompletableDeferred<Unit>()
        val starts = mutableListOf<Long>()
        val queue = MetaArchiveQueue(this, { testScheduler.currentTime }, { true }, { MetaArchiveReceiptState.Missing }, {
            starts += testScheduler.currentTime
            hold.await()
            MetaArchiveTransferResult.NeedsGesture
        }, { _, _ -> error("No successful transfer") })
        for (i in 1..16) assertEquals(MetaArchiveEnqueue.Accepted, queue.enqueue(work(part(i))))
        assertEquals(MetaArchiveEnqueue.Full, queue.enqueue(work(part(17))))
        runCurrent()
        // Time spent on earlier staging/downloads must not consume the later parts' transfer window.
        advanceTimeBy(420_000)
        hold.complete(Unit)
        runCurrent()
        assertEquals(16, starts.size)
        assertEquals(listOf(0L, 0L), starts.take(2))
        assertTrue(starts.drop(2).all { it == 420_000L })
    }

    @Test
    fun receiptRequiresMatchingScopeAndDurableEvidence() {
        val key = part().collectionKey
        val manifest = part().manifestDigest
        val content = "e".repeat(64)
        val row = """{"key":"$key","manifest_digest":"$manifest","part_count":30,"state":"partial","completed_parts":1,
                     "parts":[{"index":1,"state":"checked","imported_at":1,"content_digest":"$content"},
                              {"index":2,"state":"pending"}]}"""
        val strong = """{"found":true,"collection":$row}"""
        assertEquals(MetaArchiveReceiptState.Committed, metaArchiveReceiptState(part(), Json.parseToJsonElement(strong).jsonObject, true))
        assertEquals(MetaArchiveReceiptState.Missing, metaArchiveReceiptState(part(2), Json.parseToJsonElement(row).jsonObject, false))
        assertEquals(MetaArchiveReceiptState.Invalid,
            metaArchiveReceiptState(part().copy(collectionKey = "f".repeat(64)), Json.parseToJsonElement(row).jsonObject, false))
        assertEquals(MetaArchiveReceiptState.Unknown,
            metaArchiveReceiptState(part(), Json.parseToJsonElement(row.replace("\"imported_at\":1", "\"imported_at\":0")).jsonObject, false))
        assertEquals(MetaArchiveReceiptState.Invalid,
            metaArchiveReceiptState(part(), Json.parseToJsonElement(row.replace("partial", "ready")).jsonObject, false))
        assertEquals(MetaArchiveReceiptState.Invalid,
            metaArchiveReceiptState(part(), Json.parseToJsonElement("""{"found":false}""").jsonObject, true))
    }

    @Test
    fun retryAfterAcceptsStandardDelaysAndDates() {
        assertEquals(7_000L, metaArchiveRetryAfter("7", 0))
        assertEquals(10_000L, metaArchiveRetryAfter("Thu, 1 Jan 1970 00:00:10 GMT", 0))
        assertEquals(null, metaArchiveRetryAfter("invalid", 0))
        assertTrue(metaArchiveRetryAfter("99999999999999999999999", 0)!! > 1_800_000)
    }
}
