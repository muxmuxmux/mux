package io.most.shared

import androidx.compose.material3.MaterialTheme
import androidx.compose.runtime.LaunchedEffect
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
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.test.advanceTimeBy
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.encodeToJsonElement
import kotlinx.serialization.json.put
import org.jetbrains.skia.Surface
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNotNull
import kotlin.test.assertTrue

@OptIn(ExperimentalComposeUiApi::class, InternalComposeUiApi::class, ExperimentalCoroutinesApi::class)
class SuggestionsScrollOffscreenTest {
    @Test
    fun normalRefreshPreservesTheVisibleCardWhileAccessChangeClearsIt() = runTest {
        val clusters = (1..4).map { card ->
            ClusterView("fixture-$card", persons = (1..3).map { member ->
                PersonSummary(id = (card * 10 + member).toLong(), displayName = "Fixture $card contact $member")
            })
        }
        val encoded = MostJson.encodeToJsonElement(clusters)
        var pendingRead: CompletableDeferred<Unit>? = null
        val stream = MutableSharedFlow<JsonObject>()
        val api = Api(object : CoreClient {
            override val events = stream
            override suspend fun call(method: String, params: JsonObject): JsonElement = when (method) {
                "people.clusters" -> { pendingRead?.await(); encoded }
                "groups.suggestions" -> JsonArray(emptyList())
                "directory.prioritize_avatar" -> JsonNull
                else -> error(method)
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
        val width = 900
        val height = 360
        val scene = CanvasLayersComposeScene(Density(1f), size = IntSize(width, height),
            coroutineContext = coroutineContext, platformContext = platform)
        Surface.makeRasterN32Premul(width, height).use { surface ->
            fun settle() = repeat(30) {
                scene.render(surface.canvas.asComposeCanvas(), testScheduler.currentTime * 1_000_000)
                advanceTimeBy(20)
                runCurrent()
            }
            fun SemanticsNode.descendants(): Sequence<SemanticsNode> = sequence {
                yield(this@descendants)
                children.forEach { yieldAll(it.descendants()) }
            }
            fun nodes() = owners.asSequence().flatMap { it.rootSemanticsNode.descendants() }
            fun position(text: String) = nodes().firstOrNull { node ->
                node.config.getOrNull(SemanticsProperties.Text).orEmpty().any { it.text == text }
            }?.boundsInRoot?.top
            try {
                scene.setContent {
                    LaunchedEffect(api) { api.observeSuggestionReads() }
                    MaterialTheme { PeoplePage(api, onBack = {}, onOpenPerson = {}, onOpenGroup = {}) }
                }
                settle()
                val scroll = nodes().firstNotNullOfOrNull { it.config.getOrNull(SemanticsActions.ScrollBy)?.action }
                assertTrue(assertNotNull(scroll).invoke(0f, 350f))
                settle()
                val anchor = clusters.drop(1).flatMap { it.persons }.first {
                    position(it.displayName)?.let { top -> top in 90f..290f } == true
                }.displayName
                val oldPosition = assertNotNull(position(anchor))
                val refresh = CompletableDeferred<Unit>()
                pendingRead = refresh
                stream.emit(buildJsonObject { put("type", "discovery.changed") })
                settle()
                assertEquals(oldPosition, assertNotNull(position(anchor)), 1f)
                refresh.complete(Unit)
                settle()
                assertEquals(oldPosition, assertNotNull(position(anchor)), 1f)

                val access = CompletableDeferred<Unit>()
                pendingRead = access
                stream.emit(buildJsonObject { put("type", "profiles.changed") })
                settle()
                assertEquals(null, position(anchor))
                access.complete(Unit)
                settle()
                assertNotNull(position("Fixture 1 contact 1"))
            } finally {
                scene.close()
            }
        }
    }
}
