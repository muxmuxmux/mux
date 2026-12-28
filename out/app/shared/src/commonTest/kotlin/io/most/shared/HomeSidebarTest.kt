package io.most.shared

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNull
import kotlin.test.assertTrue

class HomeSidebarTest {
    private val whatsapp = RailChannel("net:whatsapp", "WhatsApp", "whatsapp")
    private val telegram = RailChannel("net:telegram", "Telegram", "telegram")
    private val mail = RailChannel("acct:mail-a", "Mail A", "gmail", accountId = "mail-a")
    private val otherMail = RailChannel("acct:mail-b", "Mail B", "gmail", accountId = "mail-b")
    private val label = RailChannel("label:1", "Family", "", labelId = 1)
    private val views = listOf(RailView.Inbox, RailView.Calendar, RailView.Drafts, RailView.Archived, RailView.Muted)

    private fun rail(
        layout: RailLayout = RailLayout(), channels: List<RailChannel> = listOf(whatsapp, telegram, mail),
        shownViews: List<RailView> = views, editing: Boolean = false,
    ) = railSections(shownViews, channels, listOf(label), layout, editing)

    @Test
    fun legacyLayoutKeepsTheOrderWithinEachOldSection() {
        val layout = RailLayout.decode(
            """{"order":["label:1","group:email","view:muted","view:archived","view:inbox","group:chats"],
               "hidden":["view:drafts"],"members":{"group:chats":["net:telegram","net:whatsapp"]}}""",
        )
        val sections = rail(layout)
        assertEquals(listOf("view:inbox", "view:calendar"), sections.homeRows.map { it.key })
        assertEquals(listOf("view:muted", "view:archived", mail.key, "group:chats", "label:1"),
            sections.sidebarRows.map { it.key })
        assertEquals(listOf(telegram, whatsapp), sections.groups.first { it.group == RailGroup.Chats }.primary)
        assertEquals(layout, RailLayout.decode(layout.encode()))
    }

    @Test
    fun everyTopLevelRowCanMoveToEverySlotAcrossTheDivider() {
        val layout = RailLayout()
        val initial = rail(layout, editing = true)
        val keys = initial.editPageKeys
        for (from in keys.indices) {
            for (to in keys.indices) {
                val changed = RailLayout.decode(layout.movedPage(initial, from, to).encode())
                val expected = keys.toMutableList()
                if (keys[from] != RailHomeDividerKey && from != to) expected.add(to, expected.removeAt(from))
                assertEquals(expected, rail(changed, editing = true).editPageKeys, "move ${keys[from]} to ${keys[to]}")
            }
        }
    }

    @Test
    fun emptyHomeStaysExplicitAndAnUnavailableViewRetainsItsPlace() {
        val empty = RailLayout.decode("""{"homePages":[]}""")
        assertTrue(rail(RailLayout.decode(empty.encode())).homeRows.isEmpty())
        assertEquals(RailView.Inbox, rail(empty).sidebarRows.first().view)

        val defaultWithoutCalendar = rail(shownViews = views - RailView.Calendar)
        assertEquals(listOf("view:inbox"), defaultWithoutCalendar.homeRows.map { it.key })
        val hidden = RailLayout().hide(RailView.Calendar.layoutKey)
        assertEquals(listOf("view:inbox"), rail(hidden).homeRows.map { it.key })
        assertEquals(listOf("view:inbox", "view:calendar"), rail(hidden.show(RailView.Calendar.layoutKey)).homeRows.map { it.key })
        assertEquals("view:drafts", rail().pageForChannel("drafts")?.key)
        assertNull(rail(shownViews = views - RailView.Drafts).pageForChannel("drafts"))
    }

    @Test
    fun aGroupedHomePageReturnsOnRegroupAndIndependentMembersCanBePinned() {
        val base = RailLayout(homePages = listOf("group:chats"))
        val grouped = rail(base)
        val chatPage = grouped.homeRows.single()
        assertEquals("group:chats", chatPage.key)
        assertEquals(setOf("whatsapp", "telegram"), chatPage.channel?.networks?.toSet())
        assertNull(grouped.page(whatsapp.key))

        val flat = base.withGrouping(RailGroup.Chats, RailGrouping.Ungroup)
        assertTrue(rail(flat).homeRows.isEmpty())
        val edit = rail(flat, editing = true)
        val keys = edit.editPageKeys
        val pinned = flat.movedPage(edit, keys.indexOf(whatsapp.key), keys.indexOf(RailHomeDividerKey))
        assertEquals(listOf(whatsapp.key), rail(pinned).homeRows.map { it.key })
        assertEquals(whatsapp, rail(pinned).page(whatsapp.key)?.channel)
        assertTrue(rail(pinned).sidebarRows.any { it.key == telegram.key })

        val regrouped = pinned.withGrouping(RailGroup.Chats, RailGrouping.Group)
        assertEquals(listOf("group:chats"), rail(regrouped).homeRows.map { it.key })
        assertEquals(listOf(whatsapp.key), rail(regrouped.withGrouping(RailGroup.Chats, RailGrouping.Ungroup)).homeRows.map { it.key })
    }

    @Test
    fun scopedReorderRetainsUnavailableAccountWithoutRoutingToASibling() {
        val base = RailLayout(
            grouping = mapOf("group:email" to RailGrouping.Ungroup),
            pageOrder = listOf(otherMail.key, mail.key, label.key),
            homePages = listOf(otherMail.key),
        )
        val smaller = rail(base, channels = listOf(mail), editing = true)
        val keys = smaller.editPageKeys
        assertFalse(otherMail.key in keys)
        val moved = base.movedPage(smaller, keys.indexOf(mail.key), keys.indexOf(RailHomeDividerKey))
        val local = rail(moved, channels = listOf(mail))
        assertEquals(listOf(mail.key), local.homeRows.map { it.key })
        assertEquals(listOf("mail-a"), local.homeRows.single().channel?.apply(HubFilter())?.accountIds)
        assertNull(local.page(otherMail.key))

        val restored = rail(RailLayout.decode(moved.encode()), channels = listOf(mail, otherMail))
        assertEquals(listOf(otherMail.key, mail.key), restored.homeRows.map { it.key })
        assertEquals(listOf("mail-b"), restored.page(otherMail.key)?.channel?.apply(HubFilter())?.accountIds)
    }
}
