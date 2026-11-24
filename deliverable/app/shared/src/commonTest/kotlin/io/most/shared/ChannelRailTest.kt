package io.most.shared

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNull
import kotlin.test.assertTrue

/** The channel rail's entries (views.md "Channel rail"). */
class ChannelRailTest {
    private val whatsapp = Account("whatsapp:1", "chat", "whatsapp")
    private val signal = Account("signal:abc", "chat", "signal")
    private val discord = Account("discord:9", "chat", "discord")
    private val reddit = Account("reddit:7", "chat", "reddit")

    @Test
    fun everyChatAccountGetsAnEntryKnownNetworksFirst() {
        val keys = railChannels(listOf(reddit, discord, signal, whatsapp)).map { it.key }
        assertEquals(listOf("net:whatsapp", "net:signal", "net:discord", "net:reddit"), keys)
        assertEquals("Discord", networkLabel("discord"))
    }

    @Test
    fun instagramSitsWithTheMetaNetworks() {
        val instagram = Account("instagram:1784", "chat", "instagram")
        val messenger = Account("messenger:1000", "chat", "messenger")
        val telegram = Account("telegram:5", "chat", "telegram")
        val keys = railChannels(listOf(reddit, telegram, instagram, messenger, whatsapp)).map { it.key }
        assertEquals(listOf("net:whatsapp", "net:messenger", "net:instagram", "net:telegram", "net:reddit"), keys)
        assertEquals("Instagram", networkLabel("instagram"))
        assertEquals(BrandMarks.Instagram, networkGlyph("instagram"))
    }

    @Test
    fun aProfilesOwnAccountShowsBeforeItHasConversations() {
        val channels = railChannels(listOf(whatsapp, signal))
        val work = Profile("p1", "Work", members = listOf(ProfileMember(mode = "include", accountId = "whatsapp:1")))
        // No threads at all: a freshly linked Signal account has no conversation with messages yet.
        assertEquals(listOf("net:signal"), profileRailChannels(channels, emptyList(), GlobalProfileId, null, listOf(whatsapp, signal), listOf(work)).map { it.key })
        assertEquals(listOf("net:whatsapp"), profileRailChannels(channels, emptyList(), "p1", null, listOf(whatsapp, signal), listOf(work)).map { it.key })
    }

    @Test
    fun theTopSectionIsInItsOrderWithEveryEntryShown() {
        val all = railViews(RailViewState(drafts = 2, graphOn = true, scheduled = 1, snoozed = 3, requests = true))
        assertEquals(listOf(RailView.Inbox, RailView.Drafts, RailView.Map, RailView.SendLater, RailView.Snoozed,
            RailView.Archived, RailView.Muted, RailView.Requests), all)
        assertEquals(listOf("Inbox", "Drafts", "Map", "Send later", "Snoozed", "Archived", "Muted", "Requests"), all.map { it.label })
    }

    @Test
    fun theTopSectionHidesWhatIsEmptyOrOff() {
        // No drafts, Graph off, nothing scheduled or snoozed, and nothing in Requests.
        assertEquals(listOf(RailView.Inbox, RailView.Archived, RailView.Muted), railViews(RailViewState()))
        // Map follows Graph alone.
        assertEquals(listOf(RailView.Inbox, RailView.Map, RailView.Archived, RailView.Muted), railViews(RailViewState(graphOn = true)))
        assertEquals(listOf(RailView.Inbox, RailView.SendLater, RailView.Snoozed, RailView.Archived, RailView.Muted),
            railViews(RailViewState(scheduled = 1, snoozed = 1)))
    }

    @Test
    fun draftsMutedAndRequestsAreFiltersTheRestAreDestinations() {
        assertEquals(DraftsChannel, RailView.Drafts.channel())
        assertEquals(MutedChannel, RailView.Muted.channel())
        assertEquals(RequestsChannel, RailView.Requests.channel())
        for (v in listOf(RailView.Inbox, RailView.Map, RailView.SendLater, RailView.Snoozed, RailView.Archived)) {
            assertNull(v.channel(), v.name)
        }
        assertTrue(MutedChannel.apply(HubFilter()).mutedOnly)
        assertTrue(MutedChannel.matches(Thread("m", muted = true)))
        assertFalse(MutedChannel.matches(Thread("n")))
    }

    @Test
    fun phoneIsAChannelAfterTheChatsAndBeforeGmail() {
        val phone = Account("androidcalllog:device", "calls", "androidcalllog", remoteName = "Phone calls")
        val gmail = Account("gmail:alice@example.com", "email", "gmail", remoteName = "alice@example.com")
        val keys = railChannels(listOf(gmail, phone, signal, whatsapp)).map { it.key }
        assertEquals(listOf("net:whatsapp", "net:signal", "net:androidcalllog", "acct:gmail:alice@example.com"), keys)
        assertEquals("Phone", PhoneChannel.label)
        assertEquals("Phone", networkLabel(PhoneNetwork))
        // No call history account, no Phone entry.
        assertEquals(listOf("net:whatsapp"), railChannels(listOf(whatsapp)).map { it.key })
    }

    @Test
    fun thePhoneFilterKeepsThreadsWithPhoneCalls() {
        val number = Thread("c1", networks = listOf("androidcalllog"))
        val person = Thread("p1", kind = "person", networks = listOf("androidcalllog", "whatsapp"))
        val chatOnly = Thread("p2", kind = "person", networks = listOf("whatsapp"))
        assertTrue(hasPhoneCalls(number))
        assertTrue(hasPhoneCalls(person))
        assertFalse(hasPhoneCalls(chatOnly))
        assertEquals(listOf("c1", "p1"), listOf(number, person, chatOnly).filter(PhoneChannel::matches).map { it.id })
        val f = PhoneChannel.apply(HubFilter(accountIds = listOf("whatsapp:1")))
        assertEquals(listOf("androidcalllog"), f.networks)
        assertEquals(emptyList<String>(), f.accountIds)
    }

    @Test
    fun theSnoozedListHasPendingSnoozesSoonestFirst() {
        val later = Thread("a", archived = true, reminder = ReminderInfo(dueTs = 2_000))
        val sooner = Thread("b", archived = true, reminder = ReminderInfo(dueTs = 1_000))
        val fired = Thread("c", reminder = ReminderInfo(dueTs = 500, firedTs = 600))
        val none = Thread("d")
        assertEquals(listOf("b", "a"), snoozedThreads(listOf(later, fired, none, sooner)).map { it.id })
        assertFalse(snoozePending(fired))
    }
}
