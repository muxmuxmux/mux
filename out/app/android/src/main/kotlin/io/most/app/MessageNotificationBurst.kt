package io.most.app

/** Recent message posts, scoped to the conversation and its most recent delivering profile. */
internal class MessageNotificationBurst {
    private data class Post(val profileId: String, val arrivalMs: Long)

    private val recent = LinkedHashMap<Long, Post>(16, 0.75f, true)

    fun continues(conversationId: Long, profileId: String, arrivalMs: Long): Boolean {
        val previous = recent[conversationId] ?: return false
        val gap = arrivalMs - previous.arrivalMs
        return previous.profileId == profileId && gap >= 0 && gap < QUIET_GAP_MS
    }

    fun posted(conversationId: Long, profileId: String, arrivalMs: Long) {
        recent[conversationId] = Post(profileId, arrivalMs)
        if (recent.size > MAX_CONVERSATIONS) recent.remove(recent.keys.first())
    }

    fun clear(conversationId: Long) {
        recent.remove(conversationId)
    }

    private companion object {
        const val QUIET_GAP_MS = 5_000L
        const val MAX_CONVERSATIONS = 128
    }
}
