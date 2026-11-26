package io.most.shared

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNull

class PhoneSmsTest {
    @Test
    fun doesNotSelectPhoneSmsAsAnInAppSendTarget() {
        val sms = PersonChannel(id = 1, network = PhoneSmsNetwork, kind = "dm")
        val bridge = PersonChannel(id = 2, network = "gmessages", kind = "dm")
        val person = PersonDetail(id = 3, channels = listOf(sms, bridge), replyConversationId = sms.id)
        assertFalse(sms.canSend())
        assertEquals(ReplyTarget.Existing(bridge), resolveReply(person, ReplyTarget.Existing(sms)))
        assertNull(resolveReply(person.copy(channels = listOf(sms)), null))
        assertNull(filterTarget(person, emptyList(), PhoneSmsNetwork))
    }

    @Test
    fun offersExplicitExternalSmsCompose() {
        val link = "smsto:+16135550102"
        assertEquals(listOf(OpenInAppEntry("Open SMS app", PhoneSmsNetwork, link)),
            openInAppEntries(listOf(OpenInAppSource(PhoneSmsNetwork, url = link))))
    }
}
