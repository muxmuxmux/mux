package io.most.shared

import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.NonCancellable
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.withContext

/** Keeps a read action visible while Home is covered or its next snapshot is still in flight. */
internal class HubUnreadChanges(private val refresh: () -> Unit) {
    data class Target(val profile: String, val conversation: Long)

    class Intent(val target: Target, val unread: Boolean, val after: CompletableDeferred<Unit>?) {
        val finished = CompletableDeferred<Unit>()
    }
    data class Confirmed(val count: Int, val revision: Long)
    data class Change(val intent: Intent? = null, val confirmed: Confirmed? = null, val lastReadRevision: Long = 0)

    private val current = MutableStateFlow<Map<Target, Change>>(emptyMap())
    val changes: StateFlow<Map<Target, Change>> get() = current
    private val completed = MutableStateFlow(0L)
    val revision: Long get() = completed.value
    private val writing = mutableMapOf<Long, CompletableDeferred<Unit>>()

    suspend fun read(profile: String, conversation: Long, request: suspend () -> Unit) =
        write(begin(Target(profile, conversation), unread = false), request, count = { 0 })

    suspend fun readRow(profile: String, conversations: List<Long>, request: suspend (Long) -> Unit) {
        val reads = conversations.distinct().map { begin(Target(profile, it), unread = false) }.iterator()
        try {
            for (read in reads) write(read, { request(read.target.conversation) }, count = { 0 })
        } finally {
            // The row action stops at its first failure. Revert the chats it never attempted.
            for (read in reads) write(read, request = {}, count = { null })
        }
    }

    suspend fun unread(profile: String, conversation: Long, request: suspend () -> UnreadAction) =
        unread(beginUnread(profile, conversation), request)

    fun beginUnread(profile: String, conversation: Long): Intent = begin(Target(profile, conversation), unread = true)

    suspend fun unread(intent: Intent, request: suspend () -> UnreadAction) = write(intent, request, count = { it.count })

    private fun begin(target: Target, unread: Boolean): Intent {
        val intent = Intent(target, unread, writing[target.conversation])
        writing[target.conversation] = intent.finished
        current.value = current.value + (target to (current.value[target] ?: Change()).copy(intent = intent))
        return intent
    }

    private suspend fun <T> write(
        intent: Intent, request: suspend () -> T, count: (T) -> Int?,
    ): T = withContext(NonCancellable) {
        val key = intent.target
        // Run commands in tap order, even if their screen closes. A response to an earlier
        // command supplies a fallback, but cannot replace a later pending tap.
        intent.after?.await()
        var accepted: Confirmed? = null
        try {
            val result = request()
            count(result)?.let { count ->
                completed.value += 1
                accepted = Confirmed(count, completed.value)
            }
            result
        } finally {
            val previous = current.value.getValue(key)
            val next = Change(
                intent = previous.intent.takeUnless { it === intent },
                confirmed = accepted ?: previous.confirmed,
                lastReadRevision = accepted?.revision?.takeIf { !intent.unread } ?: previous.lastReadRevision,
            )
            current.value = if (next == Change()) current.value - key else current.value + (key to next)
            if (writing[key.conversation] === intent.finished) writing.remove(key.conversation)
            intent.finished.complete(Unit)
            refresh()
        }
    }
}

internal fun Thread.withUnreadChanges(profile: String, changes: Map<HubUnreadChanges.Target, HubUnreadChanges.Change>): Thread {
    if (changes.isEmpty()) return this
    val children = allConversationIds()
    // Older cached rows may have only an aggregate. A single chat is unambiguous; a nonempty
    // combined count must wait for the normal fresh page rather than guessing which chat owned it.
    val initial = when {
        unreadConversations.isNotEmpty() -> unreadConversations
        (unreadCount != 0 || unreadMention) && children.size == 1 -> mapOf(children.single() to ThreadUnread(unreadCount, unreadMention))
        unreadCount == 0 && !unreadMention -> emptyMap()
        else -> return this
    }
    var count = unreadCount
    var mentions = initial.values.count { it.mention }
    for (id in children) {
        val change = changes[HubUnreadChanges.Target(profile, id)] ?: continue
        val old = initial[id] ?: ThreadUnread()
        val confirmed = change.confirmed?.takeIf { it.revision > unreadRevision }
        val base = confirmed?.count ?: old.count
        val next = when (change.intent?.unread) {
            true -> maxOf(1, base)
            false -> 0
            null -> base
        }
        count += next - old.count
        if (old.mention && (next == 0 || change.lastReadRevision > unreadRevision)) mentions--
    }
    val mention = mentions > 0
    return if (count == unreadCount && mention == unreadMention) this else copy(unreadCount = count, unreadMention = mention)
}
