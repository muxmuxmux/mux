package io.most.shared

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNull
import kotlin.test.assertTrue

/** The rail's groups, order and edit mode (views.md "Channel rail"). */
class RailGroupsTest {
    private val whatsapp = Account("whatsapp:1", "chat", "whatsapp")
    private val telegram = Account("telegram:5", "chat", "telegram")
    private val gmail = Account("gmail:alice@example.com", "email", "gmail", remoteName = "alice@example.com")
    private val outlook = Account("outlook:alice@example.com", "email", "outlook", remoteName = "alice@example.com")
    private val views = listOf(RailView.Inbox, RailView.Archived, RailView.Muted)

    private fun sections(accounts: List<Account>, layout: RailLayout = RailLayout(), labels: List<RailChannel> = emptyList()) =
        railSections(views, railChannels(accounts), labels, layout)

    @Test
    fun aGroupOfOneShowsItsMemberAndAnEmptyGroupIsGone() {
        val s = sections(listOf(whatsapp, gmail, outlook))
        assertEquals(listOf(RailGroup.Chats, RailGroup.Email), s.groups.map { it.group })
        val chats = s.groups[0]
        assertTrue(chats.single)
        assertEquals(listOf("net:whatsapp"), chats.members.map { it.key })
        assertFalse(s.groups[1].single)
        // No Phone, Social, GitHub or Nearby accounts: those groups are not there at all.
        assertTrue(s.groups.none { it.group == RailGroup.Phone || it.group == RailGroup.Social })
    }

    @Test
    fun aGroupFiltersToAllItsMembersAndAMemberNarrows() {
        val s = sections(listOf(whatsapp, telegram, gmail, outlook))
        val email = s.groups.first { it.group == RailGroup.Email }
        val f = email.entry.apply(HubFilter(accountIds = listOf("x")))
        assertEquals(listOf("gmail", "outlook"), f.networks)
        assertEquals(emptyList<String>(), f.accountIds)
        val mail = Thread("m", networks = listOf("outlook"))
        val chat = Thread("c", networks = listOf("telegram"))
        assertTrue(email.entry.matches(mail))
        assertFalse(email.entry.matches(chat))
        // A member narrows to its account.
        val gmailMember = email.members.first { it.network == "gmail" }
        assertEquals(listOf("gmail:alice@example.com"), gmailMember.apply(HubFilter()).accountIds)
        assertFalse(gmailMember.matches(mail.copy(accountIds = listOf("outlook:alice@example.com"))))
        // Search under the group follows the same scope.
        assertEquals(listOf("gmail", "outlook"), railSearchFilter(email.entry)?.networks)
    }

    @Test
    fun theSelectedGroupIsTheOneExpandedAndBackGoesMemberGroupInbox() {
        val s = sections(listOf(whatsapp, telegram, gmail, outlook))
        val chats = s.groups.first { it.group == RailGroup.Chats }
        val member = chats.members.first()
        assertEquals(chats, expandedRailGroup(chats.entry, s.groups))
        assertEquals(chats, expandedRailGroup(member, s.groups))
        assertNull(expandedRailGroup(null, s.groups))
        assertEquals(chats.entry, railParent(member, s.groups))
        assertNull(railParent(chats.entry, s.groups))
        // Back: member → group → Inbox → leave.
        assertEquals(HubBack.ToGroup, hubBack(false, false, member, parent = railParent(member, s.groups)))
        assertEquals(HubBack.ToInbox, hubBack(false, false, chats.entry, parent = railParent(chats.entry, s.groups)))
        assertEquals(HubBack.Exit, hubBack(false, false, null))
        // A single-member group's member has no group to go back to.
        val single = sections(listOf(whatsapp, gmail, outlook))
        val wa = single.groups.first { it.group == RailGroup.Chats }.members.single()
        assertNull(railParent(wa, single.groups))
        // Edit mode is left first, before anything else.
        assertEquals(HubBack.ExitEdit, hubBack(true, true, member, parent = chats.entry, editing = true))
    }

    @Test
    fun aGitHubAccountsOrganizationsDoNotMakeItAGroup() {
        val github = Account("github:alice", "code", "github", loginId = "alice")
        val org = RailChannel("repo:github:alice/acme/*", "acme", "github", accountId = "github:alice", repo = "repo:github:alice/acme/*")
        val members = railChannels(listOf(github)) + org
        val s = railSections(views, members, emptyList(), RailLayout())
        val gh = s.groups.single()
        assertTrue(gh.single)
        assertEquals(listOf("acct:github:alice", org.key), gh.members.map { it.key })
    }

    @Test
    fun anEntryAddedLaterTakesItsDefaultPlace() {
        // "c" follows "b" by default, so it goes right after "b".
        assertEquals(listOf("b", "c", "a"), applyOrder(listOf("a", "b", "c"), listOf("b", "a")))
        // "x" follows "a" by default, so it goes right after "a" in the user's order.
        assertEquals(listOf("c", "a", "x", "b"), applyOrder(listOf("a", "x", "b", "c"), listOf("c", "a", "b")))
        // First by default, first among the user's order; keys no longer there are dropped.
        assertEquals(listOf("z", "b", "a"), applyOrder(listOf("z", "a", "b"), listOf("gone", "b", "a")))
    }

    @Test
    fun reorderAndHideAreRememberedAndSurviveARestart() {
        val shown = sections(listOf(whatsapp, telegram, gmail, outlook)).groups.map { it.entry.key }
        assertEquals(listOf("group:chats", "group:email"), shown)
        var layout = RailLayout().moved(shown, 1, 0)
        layout = layout.movedMember("group:email", listOf("acct:gmail:alice@example.com", "acct:outlook:alice@example.com"), 1, 0)
        layout = layout.hide("net:telegram").hide(RailView.Archived.layoutKey)
        val restored = RailLayout.decode(layout.encode())
        assertEquals(layout, restored)
        val s = sections(listOf(whatsapp, telegram, gmail, outlook), restored)
        assertEquals(listOf(RailGroup.Email, RailGroup.Chats), s.groups.map { it.group })
        assertEquals(listOf("acct:outlook:alice@example.com", "acct:gmail:alice@example.com"), s.groups[0].members.map { it.key })
        // Telegram hidden: Chats is left with WhatsApp alone, shown as itself.
        assertTrue(s.groups[1].single)
        assertEquals(listOf(RailView.Inbox, RailView.Muted), s.views)
        assertEquals(setOf("net:telegram", RailView.Archived.layoutKey), s.hidden.map { it.key }.toSet())
        // Showing it again puts it back.
        assertEquals(listOf(RailView.Inbox, RailView.Archived, RailView.Muted), sections(listOf(whatsapp), restored.show(RailView.Archived.layoutKey)).views)
        // Inbox can't be hidden; a bad saved value is the default layout.
        assertEquals(RailLayout(), RailLayout().hide(RailLayout.InboxKey))
        assertEquals(RailLayout(), RailLayout.decode("not json"))
    }

    @Test
    fun anOrderSavedInOneProfileKeepsTheOthersEntries() {
        // Moving the two shown groups keeps a third, not shown in this profile, in the saved order.
        val layout = RailLayout(order = listOf("group:github", "group:chats", "group:email")).moved(listOf("group:chats", "group:email"), 1, 0)
        assertEquals(listOf("group:email", "group:chats", "group:github"), layout.order)
    }

    @Test
    fun hidingAGroupHidesItWholeAndEachLabelIsItsOwnEntry() {
        val family = RailChannel("label:1", "Family", network = "", labelId = 1)
        val work = RailChannel("label:2", "Work", network = "", labelId = 2)
        val s = sections(listOf(whatsapp, telegram), RailLayout().hide("group:chats"), listOf(family, work))
        assertTrue(s.groups.isEmpty())
        assertEquals(listOf("group:chats"), s.hidden.map { it.key })
        assertEquals(listOf(family, work), s.labels)
        val moved = sections(listOf(whatsapp), RailLayout().moved(listOf("label:1", "label:2"), 0, 1), listOf(family, work))
        assertEquals(listOf(work, family), moved.labels)
    }

    @Test
    fun editModeIsEnteredByEditOrALongPressAndLeftByDoneOrBack() {
        val normal = RailEdit()
        assertFalse(normal.showsAdd)
        assertFalse(normal.showsHidden)
        assertNull(normal.back())
        assertEquals(normal, normal.tapGroup("group:email"))
        val editing = normal.toggle()
        assertTrue(editing.editing)
        assertTrue(editing.showsAdd)
        assertTrue(editing.showsHidden)
        assertEquals(editing, normal.longPress())
        assertEquals(editing, editing.longPress())
        // A group tap opens or folds it, to drag its members.
        val open = editing.tapGroup("group:email")
        assertEquals("group:email", open.open)
        assertNull(open.tapGroup("group:email").open)
        // Done and Back both leave.
        assertEquals(normal, open.toggle())
        assertEquals(normal, open.back())
    }

    @Test
    fun aRememberedGroupOrMemberIsRestoredFromTheAccounts() {
        val keys = railRestorable(listOf(whatsapp, telegram, gmail)).map { it.key }
        for (k in listOf("group:chats", "group:email", "net:whatsapp", "trk:deliveries", "group:travel", "trk:flights", "kind:marketplace")) {
            assertTrue(k in keys, k)
        }
    }

    @Test
    fun marketplaceIsShoppingWhenThereAreMarketplaceChats() {
        val messenger = Account("messenger:1", "chat", "messenger")
        assertEquals(listOf("net:messenger"), railChannels(listOf(messenger)).map { it.key })
        val rail = railChannels(listOf(messenger), listOf(Thread("m", kind = "marketplace")))
        assertEquals(listOf("net:messenger", "kind:marketplace"), rail.map { it.key })
        assertEquals(RailGroup.Shopping, railGroupOf(rail[1]))
        assertTrue("marketplace" in railGroupEntry(RailGroup.Shopping, listOf(rail[1])).apply(HubFilter()).trackingTypes)
        assertTrue(railGroupEntry(RailGroup.Shopping, listOf(rail[1])).matches(Thread("m", kind = "marketplace")))
    }

    @Test
    fun shoppingHoldsOrdersReturnsPriceWatchesAndMarketplace() {
        val threads = listOf(Thread("o", trackingType = "orders"), Thread("r", trackingType = "returns"),
            Thread("w", trackingType = "pricewatch"), Thread("k", trackingType = "marketplace"), Thread("d", trackingType = "deliveries"))
        val rail = railChannels(emptyList(), threads)
        assertEquals(listOf("trk:deliveries", "trk:orders", "trk:returns", "trk:pricewatch", "kind:marketplace"), rail.map { it.key })
        assertEquals(RailGroup.Deliveries, railGroupOf(rail[0]))
        assertTrue(rail.drop(1).all { railGroupOf(it) == RailGroup.Shopping })
        val entry = railGroupEntry(RailGroup.Shopping, rail.drop(1))
        assertEquals(listOf("o", "r", "w", "k"), threads.filter(entry::matches).map { it.id })
        assertEquals(listOf("k"), threads.filter(rail[4]::matches).map { it.id })
        assertTrue("trk:orders" in railRestorable(emptyList()).map { it.key })
    }
}
