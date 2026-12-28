package io.most.shared

import androidx.compose.foundation.layout.Column
import androidx.compose.runtime.SideEffect
import androidx.compose.runtime.mutableStateOf
import androidx.compose.ui.ExperimentalComposeUiApi
import androidx.compose.ui.ImageComposeScene
import androidx.compose.ui.InternalComposeUiApi
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.input.key.KeyEvent
import androidx.compose.ui.input.key.KeyEventType
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.input.pointer.PointerButtons
import androidx.compose.ui.input.pointer.PointerEventType
import androidx.compose.ui.input.pointer.PointerType
import androidx.compose.ui.unit.Density
import java.awt.Canvas
import java.awt.event.KeyEvent as AwtKeyEvent
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.test.advanceTimeBy
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertTrue

@OptIn(ExperimentalComposeUiApi::class, InternalComposeUiApi::class, ExperimentalCoroutinesApi::class)
class DialContactSaveOffscreenTest {
    @Test
    fun typingANameAndTappingSaveCreatesTheExactDraftOnce() {
        val number = "+16135550103"
        val account = PhoneContactAccount(null, null, "On this phone")
        val calls = mutableListOf<String>()
        val saved = mutableListOf<Long>()
        val api = Api(object : CoreClient {
            override val events = MutableSharedFlow<JsonObject>()
            override suspend fun call(method: String, params: JsonObject): JsonObject {
                assertEquals("contacts.card_person", method)
                assertEquals(JsonPrimitive("fixture-card"), params["lookup_key"])
                calls += "resolve"
                return JsonObject(mapOf("person_id" to JsonPrimitive(42)))
            }
        })
        val oldRequest = PhoneContactsHook.requestSaveAccess
        val oldAccounts = PhoneContactsHook.writableAccounts
        val oldCreate = PhoneContactsHook.createContact
        val oldLast = PhoneContactsHook.lastAccount
        val oldRemember = PhoneContactsHook.rememberAccount
        PhoneContactsHook.requestSaveAccess = { calls += "permission"; true }
        PhoneContactsHook.writableAccounts = { calls += "destination"; listOf(account) to account.key }
        PhoneContactsHook.lastAccount = null
        PhoneContactsHook.rememberAccount = null
        PhoneContactsHook.createContact = { target, draft ->
            assertEquals(account, target)
            assertEquals(PhoneContactDraft("Alice", "Fixture", phones = listOf(number)), draft)
            calls += "create"
            "fixture-card"
        }
        val scene = ImageComposeScene(360, 260, Density(1f)) {
            MostTheme { Column { DialContactSaveForm(api, number, onSaved = { saved += it }) } }
        }
        try {
            for (i in 0L..64L step 16) scene.render(i * 1_000_000).close()
            scene.tap(Offset(78f, 80f), 72)
            scene.render(96_000_000).close()
            assertTrue(calls.isEmpty())
            scene.tap(Offset(80f, 30f), 110)
            scene.render(144_000_000).close()
            val keyboard = Canvas()
            for (character in "Alice Fixture") {
                val typed = AwtKeyEvent(keyboard, AwtKeyEvent.KEY_TYPED, 160, 0, AwtKeyEvent.VK_UNDEFINED, character)
                assertTrue(scene.sendKeyEvent(KeyEvent(Key.Unknown, KeyEventType.Unknown, character.code, nativeEvent = typed)))
            }
            scene.render(176_000_000).close()
            assertTrue(calls.isEmpty())
            scene.tap(Offset(78f, 80f), 192)
            for (i in 208L..288L step 16) scene.render(i * 1_000_000).close()
            assertEquals(listOf("permission", "destination", "create", "resolve"), calls)
            assertEquals(listOf(42L), saved)
        } finally {
            scene.close()
            PhoneContactsHook.requestSaveAccess = oldRequest
            PhoneContactsHook.writableAccounts = oldAccounts
            PhoneContactsHook.createContact = oldCreate
            PhoneContactsHook.lastAccount = oldLast
            PhoneContactsHook.rememberAccount = oldRemember
        }
    }

    @Test
    fun twoTapsOnSaveBeforeARedrawCreateOneContact() = runTest {
        val account = PhoneContactAccount(null, null, "On this phone")
        val created = mutableListOf<PhoneContactDraft>()
        val saved = mutableListOf<Long>()
        val api = Api(object : CoreClient {
            override val events = MutableSharedFlow<JsonObject>()
            override suspend fun call(method: String, params: JsonObject): JsonObject =
                JsonObject(mapOf("person_id" to JsonPrimitive(42)))
        })
        val oldRequest = PhoneContactsHook.requestSaveAccess
        val oldAccounts = PhoneContactsHook.writableAccounts
        val oldCreate = PhoneContactsHook.createContact
        val oldLast = PhoneContactsHook.lastAccount
        val oldRemember = PhoneContactsHook.rememberAccount
        PhoneContactsHook.requestSaveAccess = { true }
        PhoneContactsHook.writableAccounts = { listOf(account) to account.key }
        PhoneContactsHook.lastAccount = null
        PhoneContactsHook.rememberAccount = null
        PhoneContactsHook.createContact = { _, draft -> created += draft; "fixture-card" }
        try {
            frameScene(content = { Column { DialContactSaveForm(api, "+16135550103", onSaved = { saved += it }) } }) {
                type("Alice Fixture")
                frame()
                click("Save to Contacts", times = 2)
                frame()
                assertEquals(listOf(PhoneContactDraft("Alice", "Fixture", phones = listOf("+16135550103"))), created)
                assertEquals(listOf(42L), saved)
            }
        } finally {
            PhoneContactsHook.requestSaveAccess = oldRequest
            PhoneContactsHook.writableAccounts = oldAccounts
            PhoneContactsHook.createContact = oldCreate
            PhoneContactsHook.lastAccount = oldLast
            PhoneContactsHook.rememberAccount = oldRemember
        }
    }

    @Test
    fun newDigitsImmediatelyUseProvisionalUnknownAndIgnoreTheOldLookup() = runTest {
        val number = mutableStateOf("6135550101")
        val known = mutableListOf<Boolean>()
        val api = Api(object : CoreClient {
            override val events = MutableSharedFlow<JsonObject>()
            override suspend fun call(method: String, params: JsonObject): JsonObject {
                assertEquals("contacts.person_by_phone", method)
                assertEquals(JsonPrimitive(EverythingProfileId), params["profile_id"])
                val typed = params["number"]
                if (typed == JsonPrimitive("6135550102")) delay(300)
                return JsonObject(mapOf("person_id" to JsonPrimitive(if (typed == JsonPrimitive("6135550103")) 0 else 42)))
            }
        })
        val scene = ImageComposeScene(100, 100, Density(1f), coroutineContext = coroutineContext) {
            val current = rememberKnownDialContact(api, number.value, profiles = null)
            SideEffect { known += current }
        }
        try {
            fun frame(millis: Long) {
                runCurrent()
                scene.render(millis * 1_000_000).close()
                runCurrent()
            }
            frame(0)
            assertEquals(false, known.last())
            advanceTimeBy(160)
            frame(160)
            assertEquals(true, known.last())
            number.value = "6135550102"
            frame(176)
            assertEquals(false, known.last())
            advanceTimeBy(160)
            number.value = "6135550103"
            frame(336)
            advanceTimeBy(500)
            frame(836)
            assertEquals(false, known.last())
        } finally {
            scene.close()
        }
    }

    private fun ImageComposeScene.tap(point: Offset, time: Long) {
        sendPointerEvent(PointerEventType.Press, point, timeMillis = time, type = PointerType.Mouse,
            buttons = PointerButtons(isPrimaryPressed = true))
        sendPointerEvent(PointerEventType.Release, point, timeMillis = time + 8, type = PointerType.Mouse,
            buttons = PointerButtons())
    }
}
