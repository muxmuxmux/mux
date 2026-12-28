package io.most.shared

import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.test.runTest
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlin.test.Test
import kotlin.test.assertFalse
import kotlin.test.assertTrue

/** Back on a waiting login step goes on with the step the network returns (login-and-health.md). */
class LoginBackOffscreenTest {
    private val wait = CompletableDeferred<JsonElement>()
    private val back = CompletableDeferred<JsonElement>()
    private val api = Api(object : CoreClient {
        override val events = MutableSharedFlow<JsonObject>()
        override suspend fun call(method: String, params: JsonObject): JsonElement = when (method) {
            "login.start" -> Json.parseToJsonElement("""{"login_id":"l1","network":"linkedin","step":{"type":"display_and_wait",
                "step_id":"approve","instructions":"Approve on your phone","display_and_wait":{"type":"nothing","can_cancel":true}}}""")
            "login.wait" -> wait.await()
            "login.cancel_step" -> back.await()
            else -> error("Unexpected call: $method")
        }
    })
    private val choice = """{"login_id":"l1","network":"linkedin","step":{"type":"user_input","step_id":"method",
        "instructions":"Choose how to verify","user_input":{"fields":[{"type":"username","id":"code","name":"Code"}]}}}"""

    @Test
    fun theAbandonedWaitsErrorDoesNotReplaceTheStepBackLeadsTo() = runTest {
        buttonScene({ LoginScreen(api, "linkedin", "cookies", "Web", onDone = {}) }) {
            assertTrue(shows("Approve on your phone"))
            press("Back")
            frame()
            // Back is answered first; the wait it stopped ends before the next frame is drawn.
            back.complete(Json.parseToJsonElement(choice))
            wait.completeExceptionally(CoreError("went back from this login step"))
            frame()
            assertTrue(shows("Choose how to verify"))
            assertFalse(shows("went back from this login step"))
        }
    }

    @Test
    fun anErrorWhileTheStepWaitsIsShown() = runTest {
        buttonScene({ LoginScreen(api, "linkedin", "cookies", "Web", onDone = {}) }) {
            wait.completeExceptionally(CoreError("The code expired"))
            frame()
            assertTrue(shows("The code expired"))
        }
    }

    @Test
    fun anAppleSignInFailureOffersTheOfficialBrowserHandoff() = runTest {
        val instructions = "Sign in to Apple to connect Find My."
        val failure = "Mux couldn’t complete Apple sign-in."
        val form = """"step":{"type":"user_input","step_id":"most.applefindmy.account","instructions":"$instructions",
            "user_input":{"fields":[{"type":"email","id":"email","name":"Apple Account email"},
            {"type":"password","id":"password","name":"Apple Account password"}]}}"""
        val finderApi = Api(object : CoreClient {
            override val events = MutableSharedFlow<JsonObject>()
            override suspend fun call(method: String, params: JsonObject): JsonElement = when (method) {
                "login.start" -> Json.parseToJsonElement("""{"login_id":"l1","network":"applefindmy",$form}""")
                "login.submit" -> Json.parseToJsonElement(
                    """{"login_id":"l1","network":"applefindmy",$form,"repeated":true,"error":"$failure"}""",
                )
                else -> error("Unexpected call: $method")
            }
        })
        buttonScene({ LoginScreen(finderApi, "applefindmy", "apple_account", "Apple Account", onDone = {}) }) {
            assertFalse(shows("Open Apple Find My"))
            press("Continue")
            frame()
            assertTrue(shows(failure))
            assertTrue(shows("Open Apple Find My"))
        }
    }
}
