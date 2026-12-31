package io.most.app

import kotlinx.coroutines.runBlocking
import org.junit.Assert.assertEquals
import org.junit.Test

class NotificationReplyTest {
    private fun run(sendFails: Boolean = false, markReadFails: Boolean = false): List<String> {
        val steps = mutableListOf<String>()
        runBlocking {
            deliverNotificationReply(
                send = { steps += "send"; if (sendFails) throw IllegalStateException("offline") },
                sent = { steps += "sent" },
                markRead = { steps += "mark_read"; if (markReadFails) throw IllegalStateException("mailbox unavailable") },
                notSent = { steps += "not_sent:${it.message}" },
                notMarkedRead = { steps += "not_marked_read:${it.message}" },
            )
        }
        return steps
    }

    @Test fun aSentReplyShowsAndMarksTheConversationRead() {
        assertEquals(listOf("send", "sent", "mark_read"), run())
    }

    @Test fun aFailedSendIsReportedOnceAndNothingElseRuns() {
        assertEquals(listOf("send", "not_sent:offline"), run(sendFails = true))
    }

    @Test fun aFailedMarkReadAfterTheSendIsNotAFailedReply() {
        assertEquals(
            listOf("send", "sent", "mark_read", "not_marked_read:mailbox unavailable"),
            run(markReadFails = true),
        )
    }
}
