package io.most.shared

import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.material3.MaterialTheme
import androidx.compose.runtime.Composable
import androidx.compose.ui.ExperimentalComposeUiApi
import androidx.compose.ui.InternalComposeUiApi
import androidx.compose.ui.Modifier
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
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.encodeToJsonElement
import org.jetbrains.skia.Surface
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNotNull
import kotlin.test.assertTrue

@OptIn(ExperimentalComposeUiApi::class, InternalComposeUiApi::class, ExperimentalCoroutinesApi::class)
class AccountsScrollOffscreenTest {
    @Test
    fun importsAndNetworkAccountsOpenFromSeparateSections() = runTest {
        val accounts = listOf(
            Account("messenger:fixture", network = "messenger", remoteName = "Fixture Messenger", state = "CONNECTED"),
            Account("messenger:work", network = "messenger", remoteName = "Work sign-in", state = "LOGGED_OUT",
                attention = AccountAttention("logged_out", "Logged out", "relogin")),
            Account("fbexport:fixture", network = "fbexport", remoteName = "Fixture earlier file", state = "CONNECTED"),
            Account("discord:fixture", network = "discord", remoteName = "Fixture Discord", state = "CONNECTED"),
        )
        val api = Api(object : CoreClient {
            override val events = MutableSharedFlow<JsonObject>()
            override suspend fun call(method: String, params: JsonObject): JsonElement = when (method) {
                "accounts.list" -> MostJson.encodeToJsonElement(accounts)
                "networks.list" -> JsonArray(emptyList())
                else -> JsonObject(emptyMap())
            }
        })
        var archiveOpens = 0
        var accountOpened: String? = null
        probePage(content = {
            AccountsScreen(api, onBack = {}, onLogin = { _, _ -> }, onTelegramSetup = {},
                onMuxAccount = { archiveOpens++ }, onAccount = { accountOpened = it })
        }) {
            val messenger = accountNetworkLabel("messenger")
            awaitText(messenger)
            assertFalse(shows("Open Google Find Hub"))
            assertFalse(shows("Mux"))
            assertFalse(shows("Fixture Messenger"))
            assertFalse(shows("Work sign-in"))
            assertTrue(shows("2"))
            assertTrue(shows("Needs attention"))
            click("Fixture Discord")
            assertEquals("discord:fixture", accountOpened)

            click("Imports")
            assertTrue(shows("Facebook Import"))
            assertTrue(shows("Earlier Facebook Import"))
            assertTrue(shows("Fixture Messenger"), "The provider import identifies its owner")
            assertTrue(hasClickAction("Expand $messenger"), "Expanding Imports keeps the network collapsed")
            click("Mux")
            assertEquals(1, archiveOpens)
            click("Imports")
            assertFalse(shows("Facebook Import"))
            assertFalse(shows("Mux"))

            click(messenger)
            assertTrue(shows("Work sign-in"))
            click("Fixture Messenger")
            assertEquals("messenger:fixture", accountOpened)
        }
    }

    @Test
    fun accountAndPairedDetailsReturnToTheExactListPositionAtBothWidths() = runTest {
        val accounts = (1..28).flatMap { n ->
            val label = n.toString().padStart(2, '0')
            val local = Account("signal:fixture-$label", network = "signal", remoteName = "Fixture account $label", state = "CONNECTED")
            listOf(local, local.copy(id = "peer:fixture-$label", peerDeviceId = "fixture-peer", peerDeviceName = "Fixture device $label",
                sameProviderAccountId = local.id))
        }
        val encoded = MostJson.encodeToJsonElement(accounts)
        for (width in listOf(390, 1020)) {
            val wide = width >= 600
            val stack = BackStack(Screen.Hub, Screen.Settings)
            var delayedRead: CompletableDeferred<Unit>? = null
            val api = Api(object : CoreClient {
                override val events = MutableSharedFlow<JsonObject>()
                override suspend fun call(method: String, params: JsonObject): JsonElement = when (method) {
                    "accounts.list" -> {
                        delayedRead?.await()
                        encoded
                    }
                    "networks.list" -> JsonArray(emptyList())
                    else -> JsonObject(emptyMap())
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
            val height = 480
            val scene = CanvasLayersComposeScene(Density(1f), size = IntSize(width, height),
                coroutineContext = coroutineContext, platformContext = platform)
            Surface.makeRasterN32Premul(width, height).use { surface ->
                fun settle() = repeat(48) {
                    scene.render(surface.canvas.asComposeCanvas(), testScheduler.currentTime * 1_000_000)
                    advanceTimeBy(20)
                    runCurrent()
                }
                fun SemanticsNode.descendants(): Sequence<SemanticsNode> = sequence {
                    yield(this@descendants)
                    children.forEach { yieldAll(it.descendants()) }
                }
                fun nodes() = owners.asSequence().flatMap { it.rootSemanticsNode.descendants() }
                fun SemanticsNode.shows(label: String) =
                    config.getOrNull(SemanticsProperties.Text).orEmpty().any { it.text == label }
                fun click(label: String) {
                    val action = nodes().firstNotNullOfOrNull { node ->
                        node.config.getOrNull(SemanticsActions.OnClick)?.action
                            ?.takeIf { node.descendants().any { it.shows(label) } }
                    }
                    assertTrue(assertNotNull(action, "Click $label at $width dp").invoke())
                    settle()
                }
                fun position(label: String): Float = assertNotNull(nodes().firstOrNull { it.shows(label) }, label).boundsInRoot.top
                try {
                    scene.setContent {
                        MaterialTheme {
                            NavHost(stack, singlePane = true) { screen ->
                                val accountsPage: @Composable () -> Unit = {
                                    AccountsScreen(api, onBack = { stack.pop() }, onLogin = { _, _ -> }, onTelegramSetup = {},
                                        onAccount = { stack.push(Screen.AccountSettings(it)) })
                                }
                                when (screen) {
                                    Screen.Hub -> Box(Modifier.fillMaxSize())
                                    Screen.Settings -> SettingsScreen(api, SettingsNav(stack::push, {}), onBack = { stack.pop() },
                                        embed = { if (it == Screen.Accounts) accountsPage() })
                                    Screen.Accounts -> accountsPage()
                                    is Screen.AccountSettings -> AccountSettingsScreen(api, screen.accountId, onBack = { stack.pop() },
                                        onLogin = { _, _ -> })
                                    else -> error("Unexpected screen $screen")
                                }
                            }
                        }
                    }
                    settle()
                    if (!wide) click("Accounts")
                    click("Signal")
                    val scroll = nodes().firstNotNullOfOrNull { node ->
                        node.config.getOrNull(SemanticsActions.ScrollBy)?.action?.takeIf { !wide || node.boundsInRoot.left >= 300f }
                    }
                    assertTrue(assertNotNull(scroll).invoke(0f, 680f))
                    settle()
                    val label = (4..27).map { it.toString().padStart(2, '0') }.first { candidate ->
                        nodes().any { it.shows("Fixture account $candidate") && it.boundsInRoot.top in 100f..270f }
                    }
                    val localLabel = "Fixture account $label"
                    val pairedLabel = "From Fixture device $label"
                    val originalPosition = position(localLabel)
                    val priorScreen = if (wide) Screen.Settings else Screen.Accounts
                    for ((row, id) in listOf(localLabel to "signal:fixture-$label", pairedLabel to "peer:fixture-$label")) {
                        click(row)
                        assertEquals(Screen.AccountSettings(id), stack.top.screen)
                        val refresh = CompletableDeferred<Unit>()
                        delayedRead = refresh
                        if (row == localLabel) {
                            val back = nodes().firstNotNullOfOrNull { node ->
                                node.config.getOrNull(SemanticsActions.OnClick)?.action?.takeIf {
                                    node.descendants().any { child ->
                                        child.config.getOrNull(SemanticsProperties.ContentDescription).orEmpty().contains("Back")
                                    }
                                }
                            }
                            assertTrue(assertNotNull(back).invoke())
                        } else DesktopBackActions.back()
                        settle()
                        assertEquals(priorScreen, stack.top.screen)
                        assertEquals(originalPosition, position(localLabel), 1f, "Restored the same row and offset while data refreshes")
                        delayedRead = null
                        refresh.complete(Unit)
                        settle()
                        assertEquals(originalPosition, position(localLabel), 1f, "Refreshing the list preserves its viewport")
                    }
                    if (wide) click("Privacy & security") else {
                        DesktopBackActions.back()
                        settle()
                    }
                    click("Accounts")
                    assertFalse(nodes().any { it.shows("Fixture account 01") }, "A fresh Accounts section starts collapsed")
                    click("Signal")
                    assertTrue(nodes().any { it.shows("Fixture account 01") }, "A fresh Accounts section starts at the first account")
                } finally {
                    scene.close()
                }
            }
        }
    }
}
