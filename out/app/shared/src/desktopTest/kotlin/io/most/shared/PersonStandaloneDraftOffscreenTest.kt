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
import androidx.compose.ui.text.AnnotatedString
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
import kotlinx.serialization.json.JsonNull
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

/** The new-email draft of the person view and of a typed address while its email is being sent (email.md "Drafts"). */
@OptIn(ExperimentalComposeUiApi::class, InternalComposeUiApi::class, ExperimentalCoroutinesApi::class)
class PersonStandaloneDraftOffscreenTest {
    @Test
    fun aSendInFlightSavesNoDraftFromTheSubjectStillShown() = sendNewEmail(duringSave = false)

    @Test
    fun aSendTappedDuringASaveTakesTheDraftThatSaveMakes() = sendNewEmail(duringSave = true)

    @Test
    fun aSendToATypedAddressDuringASaveTakesTheDraftAndTheSubjectItHad() = sendNewEmail(duringSave = true, typed = true)

    private fun sendNewEmail(duringSave: Boolean, typed: Boolean = false) = runTest {
        val address = EmailAddressOption("alice@example.com", defaultAccountId = "mail",
            accounts = listOf(EmailAccountOption("mail", "me@example.com")))
        val saves = CopyOnWriteArrayList<JsonObject>()
        val deletes = CopyOnWriteArrayList<JsonObject>()
        val sends = CopyOnWriteArrayList<JsonObject>()
        val delivered = CompletableDeferred<Unit>()
        val saved = CompletableDeferred<Unit>()
        if (!duringSave) saved.complete(Unit)
        fun JsonObject.text(key: String) = (this[key] as? JsonPrimitive)?.content
        val api = Api(object : CoreClient {
            override val events = MutableSharedFlow<JsonObject>()
            override suspend fun call(method: String, params: JsonObject): JsonElement = when (method) {
                "person.get" -> MostJson.encodeToJsonElement(PersonDetail(1, displayName = "Alice"))
                "person.detail_email" -> MostJson.encodeToJsonElement(address)
                "email.address_details" -> MostJson.encodeToJsonElement(EmailAddressDetails(address, mailAccountIds = listOf("mail")))
                // A typed address continues its saved draft; the person view starts from the thread's.
                "email.drafts" -> MostJson.encodeToJsonElement(if (!typed) emptyList<EmailDraft>()
                    else listOf(EmailDraft("draft-0", "mail", listOf(address.address), subject = "Lunch", body = "See you")))
                // The thread's saved draft: a subject line behind its marker, then the body.
                "draft.get" -> buildJsonObject {
                    if (params.text("thread_id") == "p:1") put("text", "\u2063Subject: Lunch\nSee you at noon")
                }
                "email.draft.set" -> {
                    saves += params
                    saved.await()
                    MostJson.encodeToJsonElement(EmailDraft("draft-1", "mail", listOf(address.address),
                        subject = params.text("subject").orEmpty(), body = params.text("body").orEmpty()))
                }
                "email.draft.delete" -> { deletes += params; JsonNull }
                "email.compose" -> {
                    sends += params
                    delivered.await()
                    MostJson.encodeToJsonElement(Item(31, accountId = "mail", kind = "email"))
                }
                "prefs.get" -> buildJsonObject {}
                "draft.set" -> JsonNull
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
                            PersonScreen(api, if (typed) 0 else 1, onBack = {}, onOpenConversation = { _, _ -> }, onOpenProfile = {},
                                preferredEmail = if (typed) "" else address.address, typedEmail = if (typed) address.address else "")
                        }
                    }
                    var frame = 0L
                    fun render() = repeat(6) {
                        scene.render(surface.canvas.asComposeCanvas(), frame++ * 16_000_000L)
                        runCurrent()
                    }
                    // The timeline and the draft's own writes finish on other threads.
                    fun settle(what: String, done: () -> Boolean) {
                        repeat(300) {
                            render()
                            if (done()) return
                            java.lang.Thread.sleep(10)
                        }
                        fail("Timed out waiting for $what")
                    }
                    fun SemanticsNode.nodes(): Sequence<SemanticsNode> = sequence {
                        yield(this@nodes)
                        children.forEach { yieldAll(it.nodes()) }
                    }
                    fun field(text: String) = owners.asSequence().flatMap { it.rootSemanticsNode.nodes() }.firstOrNull { node ->
                        node.config.getOrNull(SemanticsProperties.EditableText)?.text == text
                    }?.config?.getOrNull(SemanticsActions.SetText)?.action
                    fun send() = owners.asSequence().flatMap { it.rootSemanticsNode.nodes() }.firstOrNull { node ->
                        node.config.getOrNull(SemanticsProperties.ContentDescription)?.contains("Send") == true
                    }?.config?.getOrNull(SemanticsActions.OnClick)?.action

                    settle("the composer") { send() != null }
                    if (typed) {
                        settle("the typed address's draft") { field("See you") != null }
                        assertTrue(assertNotNull(field("See you"))(AnnotatedString("See you at noon")))
                    }
                    // The save's wait starts a frame after the composer shows, so each poll renders before the clock moves.
                    settle("the typed draft's save") { advanceTimeBy(900); saves.isNotEmpty() }
                    assertEquals(listOf("Lunch" to "See you at noon"), saves.map { it.text("subject") to it.text("body") })

                    assertTrue(assertNotNull(send())())
                    if (duringSave) {
                        // The save under way has not said which draft it made yet, so the email waits for it.
                        render()
                        assertTrue(sends.isEmpty(), "sent without the draft being saved: $sends")
                        // Its subject is the one it was sent with, not what the field says by then.
                        assertTrue(assertNotNull(field("Lunch"))(AnnotatedString("Dinner")))
                        render()
                        saved.complete(Unit)
                    }
                    settle("the send") { sends.isNotEmpty() }
                    assertEquals("draft-1", sends.single().text("draft_id"))
                    assertEquals("Lunch", sends.single().text("subject"))

                    // The email is still going out, with the subject left in its field.
                    advanceTimeBy(2_000)
                    render()
                    assertEquals(1, saves.size, "a send in flight saved another draft: ${saves.last()}")

                    delivered.complete(Unit)
                    render()
                    advanceTimeBy(2_000)
                    render()
                    assertEquals(1, saves.size)
                    assertTrue(deletes.isEmpty())
                }
            } finally { scene.close() }
        } finally { Dispatchers.resetMain() }
    }
}
