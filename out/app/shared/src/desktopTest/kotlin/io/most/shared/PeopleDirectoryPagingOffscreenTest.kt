package io.most.shared

import androidx.compose.material3.MaterialTheme
import androidx.compose.ui.ExperimentalComposeUiApi
import androidx.compose.ui.InternalComposeUiApi
import androidx.compose.ui.graphics.asComposeCanvas
import androidx.compose.ui.platform.PlatformContext
import androidx.compose.ui.scene.CanvasLayersComposeScene
import androidx.compose.ui.semantics.SemanticsActions
import androidx.compose.ui.semantics.SemanticsNode
import androidx.compose.ui.semantics.SemanticsOwner
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.semantics.getOrNull
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.IntSize
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.test.StandardTestDispatcher
import kotlinx.coroutines.test.advanceTimeBy
import kotlinx.coroutines.test.resetMain
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import kotlinx.coroutines.test.setMain
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonArray
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.encodeToJsonElement
import kotlinx.serialization.json.put
import org.jetbrains.skia.Surface
import java.util.concurrent.CopyOnWriteArrayList
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNotNull
import kotlin.test.assertTrue
import kotlin.test.fail

/** The People directory's pages while its filters and its people change (views.md "People directory"). */
@OptIn(ExperimentalComposeUiApi::class, InternalComposeUiApi::class, ExperimentalCoroutinesApi::class)
class PeopleDirectoryPagingOffscreenTest {
    private data class Read(val everyone: Boolean, val offset: Int, val limit: Int)

    @Test
    fun aPageOfTheOldFilterNeverJoinsTheNewRows() = inDirectory { reads, hold, screen ->
        val page = CompletableDeferred<Unit>()
        hold(Read(everyone = false, offset = 100, limit = 100), page)
        screen.scrollTo(95)
        screen.settle("the second page to be asked for") { Read(false, 100, 100) in reads }
        screen.tap("Everyone")
        screen.settle("the new filter's first page") { Read(true, 0, 100) in reads }
        page.complete(Unit)
        screen.settle("the new filter's second page") { reads.any { it.everyone && it.offset > 0 } }
        screen.quiet(reads)
        // The offset counts the shown rows, so rows of the old filter among them would shift it.
        assertEquals(listOf(Read(true, 0, 100), Read(true, 100, 100)), reads.filter { it.everyone })
    }

    @Test
    fun aBurstOfChangesReadsTheShownRowsOnce() = inDirectory { reads, _, screen ->
        screen.scrollTo(95)
        screen.settle("the second page") { Read(false, 100, 100) in reads }
        screen.quiet(reads)
        val before = reads.size
        repeat(5) { screen.emit("people.changed") }
        screen.settle("the reload") { reads.size > before }
        screen.quiet(reads)
        assertEquals(listOf(Read(false, 0, 150)), reads.drop(before))
    }

    private class Screen(
        val scrollTo: (Int) -> Unit, val tap: (String) -> Unit, val emit: (String) -> Unit,
        val settle: (String, () -> Boolean) -> Unit,
    ) {
        /** Waits until no read has followed another for a while. */
        fun quiet(reads: List<Read>) {
            var seen = -1
            var same = 0
            settle("the directory to stop reading") {
                same = if (reads.size == seen) same + 1 else 0
                seen = reads.size
                same >= 5
            }
        }
    }

    /** Opens the directory on 150 fictional people for each filter. */
    private fun inDirectory(
        block: (reads: List<Read>, hold: (Read, CompletableDeferred<Unit>) -> Unit, screen: Screen) -> Unit,
    ) = runTest {
        val events = MutableSharedFlow<JsonObject>(extraBufferCapacity = 16)
        val reads = CopyOnWriteArrayList<Read>()
        val held = mutableMapOf<Read, CompletableDeferred<Unit>>()
        val api = Api(object : CoreClient {
            override val events = events
            override suspend fun call(method: String, params: JsonObject): JsonElement = when (method) {
                "people.directory" -> {
                    fun value(key: String) = (params[key] as JsonPrimitive).content
                    val read = Read(value("everyone").toBoolean(), value("offset").toInt(), value("limit").toInt())
                    reads += read
                    held[read]?.await()
                    val first = if (read.everyone) 1_001L else 1L
                    val people = (0L until 150L).drop(read.offset).take(read.limit)
                        .map { PeopleRow(first + it, displayName = "Person ${first + it}") }
                    MostJson.encodeToJsonElement(people)
                }
                "prefs.get" -> buildJsonObject {}
                else -> buildJsonArray {}
            }
        })
        val owners = mutableSetOf<SemanticsOwner>()
        val platform = object : PlatformContext by PlatformContext.Empty {
            override val semanticsOwnerListener = object : PlatformContext.SemanticsOwnerListener {
                override fun onSemanticsOwnerAppended(semanticsOwner: SemanticsOwner) { owners.add(semanticsOwner) }
                override fun onSemanticsOwnerRemoved(semanticsOwner: SemanticsOwner) { owners.remove(semanticsOwner) }
                override fun onSemanticsChange(semanticsOwner: SemanticsOwner) {}
                override fun onLayoutChange(semanticsOwner: SemanticsOwner, semanticsNodeId: Int) {}
            }
        }
        Dispatchers.setMain(StandardTestDispatcher(testScheduler))
        try {
            val scene = CanvasLayersComposeScene(Density(1f), size = IntSize(360, 720),
                coroutineContext = coroutineContext, platformContext = platform)
            try {
                Surface.makeRasterN32Premul(360, 720).use { surface ->
                    scene.setContent {
                        MaterialTheme {
                            PeopleDirectoryScreen(api, onBack = {}, onOpenPerson = {}, onOpenChannel = { _, _ -> },
                                onAccounts = {}, onAddTo = {}, onMerged = {})
                        }
                    }
                    var frame = 0L
                    fun render() = repeat(6) {
                        scene.render(surface.canvas.asComposeCanvas(), frame++ * 16_000_000L)
                        runCurrent()
                    }
                    fun settle(what: String, done: () -> Boolean) {
                        repeat(300) {
                            render()
                            if (done()) return
                            advanceTimeBy(100)
                            java.lang.Thread.sleep(5)
                        }
                        fail("Timed out waiting for $what")
                    }
                    fun SemanticsNode.nodes(): Sequence<SemanticsNode> = sequence {
                        yield(this@nodes)
                        children.forEach { yieldAll(it.nodes()) }
                    }
                    fun nodes() = owners.asSequence().flatMap { it.rootSemanticsNode.nodes() }
                    fun shows(text: String) = nodes().any { node ->
                        node.config.getOrNull(SemanticsProperties.Text)?.any { it.text == text } == true
                    }
                    val screen = Screen(
                        scrollTo = { index ->
                            assertTrue(assertNotNull(nodes().firstNotNullOfOrNull {
                                it.config.getOrNull(SemanticsActions.ScrollToIndex)?.action
                            })(index))
                        },
                        tap = { label ->
                            assertTrue(assertNotNull(nodes().firstNotNullOfOrNull { node ->
                                node.config.getOrNull(SemanticsActions.OnClick)?.action?.takeIf {
                                    node.config.getOrNull(SemanticsProperties.Text)?.any { it.text == label } == true
                                }
                            })())
                        },
                        emit = { type -> assertTrue(events.tryEmit(buildJsonObject { put("type", type) })) },
                        settle = ::settle,
                    )
                    settle("the first page") { shows("Person 1") }
                    block(reads, { read, gate -> held[read] = gate }, screen)
                }
            } finally { scene.close() }
        } finally { Dispatchers.resetMain() }
    }
}
