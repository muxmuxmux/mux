package io.most.shared

import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.test.runTest
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith
import kotlin.test.assertFalse
import kotlin.test.assertNull
import kotlin.test.assertTrue

/** Saving and editing phone contacts (contacts.md "Saving and editing phone contacts"). */
class PhoneContactSaveTest {
    private val google = PhoneContactAccount("alice@example.com", "com.google", "alice@example.com")
    private val local = PhoneContactAccount(null, null, "On this phone")

    @Test
    fun aDialPadRequestOpensTheTemporaryMuxProfileOnce() {
        val number = "+16135550103"
        val stack = BackStack(Screen.Hub)
        val request = NavRequest.DialContact(number)
        applyNavRequest(stack, request)
        applyNavRequest(stack, request)
        assertEquals(Screen.DialContactProfile(number), stack.top.screen)
        stack.pop()
        assertEquals(Screen.Hub, stack.top.screen)
    }

    @Test
    fun dialPadLookupSendsOnlyTheNumberAndProfile() = runTest {
        val number = "+16135550103"
        val responses = listOf(
            """{"person_id":42,"name":"A fixture"}""" to DialContactMatch(personId = 42),
            """{"person_id":0,"ambiguous":true}""" to DialContactMatch(ambiguous = true),
            """{"person_id":0}""" to DialContactMatch(),
        )
        for ((response, expected) in responses) {
            val api = Api(object : CoreClient {
                override val events = MutableSharedFlow<JsonObject>()
                override suspend fun call(method: String, params: JsonObject): JsonElement {
                    assertEquals("contacts.person_by_phone", method)
                    assertEquals(JsonObject(mapOf("number" to JsonPrimitive(number), "profile_id" to JsonPrimitive("fixture"))), params)
                    return MostJson.parseToJsonElement(response)
                }
            })
            assertEquals(expected, api.dialContactMatch(number, "fixture"))
        }
    }

    @Test
    fun aDraftNeedsANameNumberOrAddressAndDropsBlankRows() {
        assertFalse(PhoneContactDraft(phones = listOf(" "), emails = listOf("")).canSave)
        val draft = PhoneContactDraft(given = "Bob", phones = listOf("+1 613 555 0102", " ", "+1 613 555 0102"), emails = listOf("Bob@example.com", "bob@example.com"))
        assertTrue(draft.canSave)
        assertEquals(listOf("+1 613 555 0102"), draft.cleanPhones)
        assertEquals(listOf("Bob@example.com"), draft.cleanEmails)
    }

    @Test
    fun theFormSplitsADisplayName() {
        assertEquals("Alice Mary" to "Example", splitDisplayName("Alice Mary  Example"))
        assertEquals("Bob" to "", splitDisplayName("Bob"))
        assertEquals("" to "", splitDisplayName("  "))
    }

    @Test
    fun theSaveTargetIsTheRememberedThenTheSystemDefaultThenTheFirst() {
        val accounts = listOf(google, local)
        assertEquals(local, defaultPhoneContactAccount(accounts, local.key, google.key))
        assertEquals(google, defaultPhoneContactAccount(accounts, "gone", google.key))
        assertEquals(google, defaultPhoneContactAccount(accounts, null, null))
        assertEquals(null, defaultPhoneContactAccount(emptyList(), null, null))
    }

    @Test
    fun aNameEditPreselectsOnlyTheEntriesHoldingTheShownName() {
        val entries = listOf(Triple("a", "Alice", "Example"), Triple("b", "Ally", "Example"))
        assertEquals(setOf("a"), phoneNameTargets(entries, "alice example"))
        // No entry holds the shown name and there are several: nothing is chosen silently.
        assertEquals(emptySet(), phoneNameTargets(entries, "Alice Sample"))
        assertEquals(setOf("b"), phoneNameTargets(listOf(Triple("b", "Ally", "Example")), "Alice Sample"))
    }

    @Test
    fun aPersonIsSavedUnsavedOrNotSavable() {
        val card = IdentityInfo(id = 1, network = "androidcontacts", nativeId = "device/alice-key")
        val sms = IdentityInfo(id = 2, network = "gmessages", nativeId = "+16135550101", phones = listOf("+16135550101"))
        val gphotos = IdentityInfo(id = 3, network = "gphotos", nativeId = "alice example")
        assertEquals(listOf("alice-key"), phoneContactKeys(listOf(card, sms)))
        assertEquals(PhoneContactState.Saved, phoneContactState(true, listOf(card, sms), isSelf = false))
        assertEquals(PhoneContactState.Unsaved, phoneContactState(true, listOf(sms), isSelf = false))
        assertEquals(PhoneContactState.Unavailable, phoneContactState(true, listOf(gphotos), isSelf = false))
        assertEquals(PhoneContactState.Unavailable, phoneContactState(false, listOf(sms), isSelf = false))
        assertEquals(PhoneContactState.Unavailable, phoneContactState(true, listOf(sms), isSelf = true))
    }

    @Test
    fun aMacContactCardIsAWritablePhoneContact() {
        val mac = IdentityInfo(id = 4, network = "maccontacts", nativeId = "device/ABC-123:ABPerson")
        assertEquals(listOf("ABC-123:ABPerson"), phoneContactKeys(listOf(mac)))
        assertEquals(PhoneContactState.Saved, phoneContactState(true, listOf(mac), isSelf = false))
    }

    @Test
    fun aPickedPhotoTravelsWithTheDraft() {
        val draft = PhoneContactDraft(given = "Alice", photoPath = "/tmp/fixture.jpg")
        assertTrue(draft.canSave)
        assertEquals("", draft.copy(photoPath = "").photoPath)
    }

    @Test
    fun theProfileMenuOffersSaveForUnsavedAndEditForSaved() {
        val unsaved = profileMenu(ProfileMenuState(phoneContact = PhoneContactState.Unsaved)).flatten()
        assertTrue(ProfileAction.SaveToPhone in unsaved && ProfileAction.AddToPhoneContact in unsaved)
        assertFalse(ProfileAction.EditPhoneName in unsaved)
        val saved = profileMenu(ProfileMenuState(phoneContact = PhoneContactState.Saved)).flatten()
        assertTrue(ProfileAction.EditPhoneName in saved)
        assertFalse(ProfileAction.SaveToPhone in saved)
    }

    @Test
    fun anUnknownCallerCanBeSavedFromTheCallScreen() {
        val unknown = CallUi("1", "", "+16135550103", CallPhase.Active, connectedAt = 0)
        assertEquals(listOf(MoreAction.Message, MoreAction.ContactInfo, MoreAction.CreateContact, MoreAction.AddToContact),
            moreActions(InCallUi(primary = unknown)))
        val known = unknown.copy(name = "Bob Example")
        assertEquals(listOf(MoreAction.Message, MoreAction.ContactInfo), moreActions(InCallUi(primary = known)))
    }

    @Test
    fun savingTheSameContactAgainWhileMuxHasNotReadItBackSavesItOnce() = runTest {
        var known = false
        val asked = mutableSetOf<JsonElement?>()
        val api = Api(object : CoreClient {
            override val events = MutableSharedFlow<JsonObject>()
            override suspend fun call(method: String, params: JsonObject): JsonElement {
                assertEquals("contacts.card_person", method)
                asked += params["lookup_key"]
                return JsonObject(mapOf("person_id" to JsonPrimitive(if (known) 42 else 0)))
            }
        })
        val oldRequest = PhoneContactsHook.requestSaveAccess
        val oldCreate = PhoneContactsHook.createContact
        val oldRemember = PhoneContactsHook.rememberAccount
        val oldResync = PhoneContactsHook.resync
        val created = mutableListOf<PhoneContactDraft>()
        PhoneContactsHook.requestSaveAccess = { true }
        PhoneContactsHook.rememberAccount = null
        PhoneContactsHook.createContact = { _, draft -> created += draft; "card-${created.size}" }
        try {
            val saved = SavedPhoneContact()
            val alice = PhoneContactDraft(given = "Alice", emails = listOf("alice@example.com"))
            // Only reading the address book again brings the contact into mux.
            PhoneContactsHook.resync = { known = true }
            assertFailsWith<IllegalStateException> { api.saveNewPhoneContact(alice, saved) { local } }
            assertEquals(42L, api.saveNewPhoneContact(alice, saved) { local })
            assertEquals(listOf(alice), created)
            assertEquals(setOf<JsonElement?>(JsonPrimitive("card-1")), asked)

            val bob = PhoneContactDraft(given = "Bob", emails = listOf("bob@example.com"))
            assertEquals(42L, api.saveNewPhoneContact(bob, saved) { local })
            assertEquals(listOf(alice, bob), created)
        } finally {
            PhoneContactsHook.requestSaveAccess = oldRequest
            PhoneContactsHook.createContact = oldCreate
            PhoneContactsHook.rememberAccount = oldRemember
            PhoneContactsHook.resync = oldResync
        }
    }
}
