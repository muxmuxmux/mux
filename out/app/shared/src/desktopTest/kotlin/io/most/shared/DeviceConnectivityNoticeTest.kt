package io.most.shared

import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.runtime.mutableStateOf
import androidx.compose.ui.ExperimentalComposeUiApi
import androidx.compose.ui.InternalComposeUiApi
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.asComposeCanvas
import androidx.compose.ui.input.pointer.PointerEventType
import androidx.compose.ui.input.pointer.PointerType
import androidx.compose.ui.platform.PlatformContext
import androidx.compose.ui.scene.CanvasLayersComposeScene
import androidx.compose.ui.semantics.SemanticsNode
import androidx.compose.ui.semantics.SemanticsOwner
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.semantics.getOrNull
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.IntSize
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.test.advanceTimeBy
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import org.jetbrains.skia.Surface
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNotNull
import kotlin.test.assertNull

@OptIn(ExperimentalComposeUiApi::class, InternalComposeUiApi::class, ExperimentalCoroutinesApi::class)
class DeviceConnectivityNoticeTest {
    @Test
    fun initialOfflineNoticeDoesNotBlockContentAndClearsOnRecovery() = runTest {
        for (width in listOf(360, 1024)) {
            val status = mutableStateOf(DeviceConnectivity.NoInternet)
            var taps = 0
            val owners = mutableSetOf<SemanticsOwner>()
            val platform = object : PlatformContext by PlatformContext.Empty {
                override val semanticsOwnerListener = object : PlatformContext.SemanticsOwnerListener {
                    override fun onSemanticsOwnerAppended(semanticsOwner: SemanticsOwner) { owners.add(semanticsOwner) }
                    override fun onSemanticsOwnerRemoved(semanticsOwner: SemanticsOwner) { owners.remove(semanticsOwner) }
                    override fun onSemanticsChange(semanticsOwner: SemanticsOwner) {}
                    override fun onLayoutChange(semanticsOwner: SemanticsOwner, semanticsNodeId: Int) {}
                }
            }
            val scene = CanvasLayersComposeScene(Density(1f), size = IntSize(width, 180),
                coroutineContext = coroutineContext, platformContext = platform)
            try {
                Surface.makeRasterN32Premul(width, 180).use { surface ->
                    fun frame() = repeat(3) {
                        scene.render(surface.canvas.asComposeCanvas(), testScheduler.currentTime * 1_000_000)
                        advanceTimeBy(16)
                        runCurrent()
                    }
                    fun SemanticsNode.nodes(): Sequence<SemanticsNode> = sequence {
                        yield(this@nodes)
                        children.forEach { yieldAll(it.nodes()) }
                    }
                    fun notice(message: String) = owners.asSequence().flatMap { it.rootSemanticsNode.nodes() }
                        .firstOrNull { node -> node.config.getOrNull(SemanticsProperties.Text)?.any { it.text == message } == true }
                    scene.setContent {
                        DeviceConnectivityNotice(status.value) {
                            Box(Modifier.fillMaxSize().clickable(indication = null, interactionSource = null) { taps++ })
                        }
                    }
                    frame()
                    assertNull(notice("No internet connection"))
                    advanceTimeBy(800)
                    frame()
                    val point = assertNotNull(notice("No internet connection")).boundsInRoot.center
                    scene.sendPointerEvent(PointerEventType.Press, point, type = PointerType.Touch)
                    scene.sendPointerEvent(PointerEventType.Release, point, type = PointerType.Touch)
                    frame()
                    assertEquals(1, taps)

                    status.value = DeviceConnectivity.Connected
                    frame()
                    assertNull(notice("No internet connection"))
                    status.value = DeviceConnectivity.NoNetworkPath
                    frame()
                    advanceTimeBy(400)
                    status.value = DeviceConnectivity.Connected
                    frame()
                    advanceTimeBy(800)
                    frame()
                    assertNull(notice("No network connection"))
                }
            } finally {
                scene.close()
            }
        }
    }
}
