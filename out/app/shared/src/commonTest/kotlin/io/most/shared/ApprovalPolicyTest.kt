package io.most.shared

import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.test.runTest
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNull

class ApprovalPolicyTest {
    @Test
    fun readLocalAndPhoneAreAllowedAndTheRestAsksByDefault() {
        for (g in approvalGroups) assertEquals(if (g.id in setOf("read", "local", "phone")) "allow" else "ask", approvalDecision(emptyMap(), g.id), g.id)
        assertEquals("never", approvalDecision(mapOf("send" to "never"), "send"))
        // An unknown stored value falls back to the default.
        assertEquals("ask", approvalDecision(mapOf("send" to "sometimes"), "send"))
    }

    @Test
    fun allGroupsShowsTheEffectiveSharedDecisionOrMixed() {
        assertNull(uniformApprovalDecision(emptyMap()))
        assertEquals("allow", uniformApprovalDecision(
            approvalGroups.filter { defaultApprovalDecision(it.id) == "ask" }.associate { it.id to "allow" },
        ))
        for ((decision, _) in approvalDecisions) {
            val all = approvalGroups.associate { it.id to decision }
            assertEquals(decision, uniformApprovalDecision(all + ("obsolete" to "sometimes")))
            val override = if (decision == "never") "ask" else "never"
            assertNull(uniformApprovalDecision(all + ("send" to override)))
        }
    }

    @Test
    fun settingAllGroupsUsesOnePolicyRequestAndReadback() = runTest {
        val writes = mutableListOf<JsonObject>()
        val api = Api(object : CoreClient {
            override val events = MutableSharedFlow<JsonObject>()
            override suspend fun call(method: String, params: JsonObject): JsonElement {
                assertEquals("approval.policy.set", method)
                writes += params
                return params
            }
        })
        for ((decision, _) in approvalDecisions) {
            val expected = approvalGroups.associate { it.id to decision }
            assertEquals(expected, api.setAllApprovalDecisions(decision).policy)
            assertEquals(JsonObject(mapOf("policy" to JsonObject(expected.mapValues { JsonPrimitive(it.value) }))), writes.last())
        }
        assertEquals(3, writes.size)
    }

    @Test
    fun cardsNameTheirGroup() {
        assertEquals("Always allow send messages and replies", alwaysAllowLabel("send"))
        assertEquals("Always allow delete", alwaysAllowLabel("delete"))
        assertNull(alwaysAllowLabel(""))
    }

    @Test
    fun mcpClientsAreNeverOfferedPhoneTools() {
        assertFalse(mcpApprovalGroups.any { it.id == "phone" })
        assertEquals(approvalGroups.size - 1, mcpApprovalGroups.size)
    }
}
