package io.most.shared

import kotlin.test.Test
import kotlin.test.assertEquals

class ConversationMattersTest {
    @Test
    fun mergedChatShowsEachLinkedMatterOnceInActivityOrder() {
        val shared = LinkedMatter(2, 1, "Plans", activity = 1, conversationIds = listOf(20, 30))
        val newest = LinkedMatter(3, 1, "Tickets", activity = 2, conversationIds = listOf(30))
        val index = linkedMattersByConversation(listOf(shared, newest))

        assertEquals(listOf(newest, shared), index.mattersFor(listOf(30, 20)))
        assertEquals(listOf(shared), index.mattersFor(listOf(20)))
        assertEquals(emptyList(), index.mattersFor(listOf(40)))
    }

    @Test
    fun matterStaysStandaloneUntilAnEligibleChatIsShown() {
        val rows = listOf(FollowUp(2, 1, "Linked", "open"), FollowUp(1, 1, "Standalone", "open"))
        val index = linkedMattersByConversation(listOf(LinkedMatter(2, 1, "Linked", conversationIds = listOf(20))))
        val merged = Thread("p:1", kind = "person", conversationIds = listOf(20, 30))

        assertEquals(rows, standaloneMatters(rows, index, emptyList()))
        assertEquals(rows, standaloneMatters(rows, index, listOf(merged.copy(archiveReadOnly = true))))
        assertEquals(rows, standaloneMatters(rows, index, listOf(merged.copy(draft = "Draft", draftConversationId = 30))))
        assertEquals(listOf(rows[1]), standaloneMatters(rows, index, listOf(merged)))
        assertEquals(listOf(rows[1]), standaloneMatters(rows, index, listOf(Thread("chat:20", conversationId = 20))))
    }
}
