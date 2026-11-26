package io.most.shared

import kotlinx.serialization.Serializable
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

internal enum class NewChatMode(val label: String) {
    Conversation("Conversation"),
    Group("Group"),
    Blast("Blast"),
}

@Serializable
internal data class ChatPick(
    val id: Long,
    val title: String,
    val group: Boolean = false,
    val email: String = "",
    val avatar: String = "",
    val networks: List<String> = emptyList(),
) {
    val threadId: String get() = when {
        email.isNotBlank() -> "email:${email.lowercase()}"
        group -> "c:$id"
        else -> "p:$id"
    }
}

/** A selection remains at the top even when it falls outside the current search. */
internal fun visibleChatPicks(picks: List<ChatPick>, matches: List<ChatPick>): List<ChatPick> =
    (picks + matches).distinctBy { it.threadId }

internal fun automaticChatMode(picks: List<ChatPick>): NewChatMode =
    if (picks.size > 1 || picks.any { it.group }) NewChatMode.Group else NewChatMode.Conversation

internal fun chatSelectionProblem(mode: NewChatMode, picks: List<ChatPick>): String? {
    if (picks.isEmpty()) return "Select people or an existing group."
    if (picks.any { it.email.isNotBlank() }) {
        return if (mode == NewChatMode.Conversation && picks.size == 1) null
        else "Select one email recipient by itself in Conversation."
    }
    return when (mode) {
        NewChatMode.Conversation -> if (picks.size == 1 && !picks.single().group) null else "Select exactly one person for a conversation."
        NewChatMode.Group -> if (picks.size >= 2 || picks.any { it.group }) null else "Select at least two people or an existing group."
        NewChatMode.Blast -> null
    }
}

internal fun suggestedChatName(picks: List<ChatPick>, mode: NewChatMode, maxLength: Int = 0): String {
    val fallback = if (mode == NewChatMode.Blast) "New Blast" else "New group"
    val limit = if (maxLength > 0) minOf(maxLength, 36) else 36
    val names = picks.mapNotNull { pick ->
        val title = pick.title.trim()
        if (title.isBlank() || '@' in title || !title.any { it.isLetter() } ||
            title.equals("Unknown", ignoreCase = true) || title.equals("Unnamed group", ignoreCase = true)
        ) null
        else if (pick.group) title else title.split(Regex("\\s+"), 2).first()
    }
    val brief = when {
        names.size != picks.size || names.isEmpty() -> ""
        picks.size == 1 && picks.single().group && mode == NewChatMode.Group -> "Copy of ${names.single()}"
        names.size <= 3 -> names.joinToString(" · ")
        else -> ""
    }
    return brief.takeIf { it.isNotBlank() && it.encodeToByteArray().size <= limit } ?: fallback.take(limit)
}

@Serializable
internal data class NewGroupOptions(
    val members: List<PersonSummary> = emptyList(),
    val unresolvedMembers: Int = 0,
    val reason: String = "",
    val candidates: List<NewGroupCandidate> = emptyList(),
)

@Serializable
internal data class NewGroupCandidate(
    val network: String,
    val displayName: String = "",
    val accountId: String = "",
    val identityIds: List<Long> = emptyList(),
    val available: Boolean = false,
    val reason: String = "",
    val groupNameRequired: Boolean = false,
    val groupNameMaxLen: Int = 0,
    val groupNameAllowed: Boolean = true,
)

internal suspend fun Api.newGroupOptions(picks: List<ChatPick>): NewGroupOptions =
    client.request("chat.group_options", buildJsonObject {
        put("person_ids", longs(picks.filterNot { it.group }.map { it.id }))
        put("group_ids", longs(picks.filter { it.group }.map { it.id }))
    })

internal suspend fun Api.createSelectedGroup(
    choice: NewGroupCandidate,
    name: String,
    picks: List<ChatPick>,
): Conversation = client.request("chat.create_group", buildJsonObject {
    put("network", choice.network)
    put("identity_ids", longs(choice.identityIds))
    put("account_id", choice.accountId)
    put("name", name)
    put("person_ids", longs(picks.filterNot { it.group }.map { it.id }))
    put("group_ids", longs(picks.filter { it.group }.map { it.id }))
})

@Serializable
internal data class BlastCandidates(val recipients: List<BroadcastPreviewRecipient> = emptyList())

internal suspend fun Api.blastCandidates(picks: List<ChatPick>): BlastCandidates =
    client.request("blast.candidates", buildJsonObject {
        put("thread_ids", JsonArray(picks.map { JsonPrimitive(it.threadId) }))
    })

internal fun preferredBlastNetworks(recipients: List<BroadcastPreviewRecipient>): List<String> =
    recipients.asSequence().filter { it.kind == "person" }.flatMap { it.channels.asSequence() }
        .map { it.network }.filter { it.isNotBlank() }.distinct().sortedBy { networkLabel(it).lowercase() }.toList()

internal fun preferredBlastRoutes(
    recipients: List<BroadcastPreviewRecipient>,
    previous: Map<String, Long>,
    network: String?,
): Map<String, Long> = buildMap {
    if (network == null) return@buildMap
    for (recipient in recipients.filter { it.kind == "person" }) {
        val channels = recipient.channels.filter { it.network == network }
        val fallback = channels.maxWithOrNull(compareBy<BroadcastChannel> { it.lastSentTs }.thenBy { it.lastActivityTs })
        if (fallback != null) {
            val previousOnNetwork = channels.find { it.conversationId == previous[recipient.threadId] }
            val defaultOnNetwork = channels.find { it.conversationId == recipient.conversationId }
            put(recipient.threadId, (previousOnNetwork ?: defaultOnNetwork ?: fallback).conversationId)
        } else {
            recipient.channels.find { it.conversationId == previous[recipient.threadId] }?.let {
                put(recipient.threadId, it.conversationId)
            }
        }
    }
}

/** A group with several source chats needs an explicit route choice; person defaults still work. */
internal fun blastPickerRoute(
    recipient: BroadcastPreviewRecipient,
    overrides: Map<String, Long>,
    preferred: Map<String, Long> = emptyMap(),
): BroadcastChannel? {
    val selected = overrides[recipient.threadId]
    if (selected != null) return recipient.channels.find { it.conversationId == selected }
    return if (recipient.kind == "person") {
        recipient.channels.find { it.conversationId == preferred[recipient.threadId] }
            ?: recipient.channels.find { it.conversationId == recipient.conversationId }
    }
    else recipient.channels.singleOrNull()
}
