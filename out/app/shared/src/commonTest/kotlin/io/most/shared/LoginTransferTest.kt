package io.most.shared

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertTrue

class LoginTransferTest {
    private fun item(network: String, treatment: String, status: String = "pending", label: String = "Alice") =
        LoginItem(network = network, account = "$network:1", label = label, treatment = treatment, status = status)

    @Test
    fun checklistPutsQuickLinksFirstAndMetaLast() {
        val rows = pendingLoginChecklist(listOf(
            item("gmessages", LoginTreatment.PhoneOnly),
            item("instagram", LoginTreatment.Link),
            item("outlook", LoginTreatment.Reauth),
            item("whatsapp", LoginTreatment.Link),
            item("discord", LoginTreatment.Link),
            item("telegram", LoginTreatment.Link),
            item("matrix", LoginTreatment.Link, status = "done"),
            item("messenger", LoginTreatment.Link),
            item("signal", LoginTreatment.Link),
        ))
        assertEquals(listOf("telegram", "signal", "discord", "outlook", "whatsapp", "messenger", "instagram", "gmessages"),
            rows.map { it.network })
    }

    private fun account(network: String, createdTs: Long) =
        Account(id = "$network:x", kind = "chat", network = network, createdTs = createdTs)

    @Test
    fun metaRowsAreOfferedOneAtATimeDaysApart() {
        val day = 24L * 60 * 60 * 1000
        val pending = pendingLoginChecklist(listOf(
            item("instagram", LoginTreatment.Link), item("messenger", LoginTreatment.Link), item("telegram", LoginTreatment.Link)))
        // No Meta account yet: Telegram and the first Meta row only.
        var plan = loginChecklistPlan(pending, emptyList(), 10 * day)
        assertEquals(listOf(true, true, false), plan.map { it.canSignIn })
        assertEquals("messenger", plan[1].item.network)
        // WhatsApp linked a day ago: every Meta row waits.
        plan = loginChecklistPlan(pending, listOf(account("whatsapp", 9 * day)), 10 * day)
        assertEquals(listOf(true, false, false), plan.map { it.canSignIn })
        assertEquals(12 * day, plan[1].waitUntilMs)
        assertEquals("in 2 days", metaWaitLabel(plan[1].waitUntilMs!!, 10 * day))
        // Three days later the next one opens.
        plan = loginChecklistPlan(pending, listOf(account("whatsapp", 9 * day)), 12 * day)
        assertEquals(listOf(true, true, false), plan.map { it.canSignIn })
    }

    @Test
    fun oneTapUsesTheRecommendedFlow() {
        val net = NetworkInfo(id = "signal", flows = listOf(LoginFlow("link"), LoginFlow("qr", recommended = true)))
        assertEquals("qr", loginChecklistFlow(net)?.id)
        assertEquals("link", loginChecklistFlow(net.copy(flows = listOf(LoginFlow("link"))))?.id)
    }

    @Test
    fun phoneOnlyRowsOfferNoSignIn() {
        assertFalse(loginChecklistCanSignIn(item("gmessages", LoginTreatment.PhoneOnly)))
        assertFalse(loginChecklistCanSignIn(item("line", LoginTreatment.PhoneOnly)))
        assertTrue(loginChecklistCanSignIn(item("telegram", LoginTreatment.Link)))
        assertTrue(loginChecklistCanSignIn(item("outlook", LoginTreatment.Reauth)))
    }

    @Test
    fun metaRowsSayTheyArePaced() {
        for (network in listOf("whatsapp", "messenger", "instagram")) {
            assertTrue("days apart" in loginChecklistSummary(item(network, LoginTreatment.Link)))
        }
        assertTrue("QR code" in loginChecklistSummary(item("signal", LoginTreatment.Link)))
    }
}
