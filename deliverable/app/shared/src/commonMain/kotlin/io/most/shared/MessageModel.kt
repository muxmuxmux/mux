package io.most.shared

import kotlinx.serialization.Serializable
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

// Message actions of the core API (core-api.md, chat-networks.md "Message features").

/** What a reply quotes: the target's sender and text, or [found] false when it is not on this device. */
@Serializable
data class ReplyPreview(
    val nativeId: String = "",
    val found: Boolean = false,
    val fromMe: Boolean = false,
    val senderName: String = "",
    val summary: String = "",
    val redacted: Boolean = false,
)

/** What the conversation's connector supports; the UI offers only these actions. */
@Serializable
data class ChatFeatures(
    val reply: Boolean = false,
    val react: Boolean = false,
    val maxReactions: Int = 0,
    val allowedReactions: List<String> = emptyList(),
    val edit: Boolean = false,
    val editMaxAgeMs: Long = 0,
    val delete: Boolean = false,
    val deleteMaxAgeMs: Long = 0,
    val readReceipts: Boolean = false,
    val typing: Boolean = false,
    val incognito: Boolean = false,
    val unavailableReason: String = "",
    val networkMute: Boolean = false,
    val networkMarkUnread: Boolean = false,
    val networkDeleteChat: Boolean = false,
    val chat: Boolean = false,
)

suspend fun Api.features(conversationId: Long): ChatFeatures =
    client.request("channel.features", buildJsonObject { put("conversation_id", conversationId) })

/** Sends a text message, as a reply to [replyTo] (an item's native ID) when it is set. */
suspend fun Api.sendMessage(conversationId: Long, text: String, replyTo: String? = null): Item =
    client.request("channel.send", buildJsonObject {
        put("conversation_id", conversationId); put("text", text)
        if (!replyTo.isNullOrBlank()) put("reply_to", replyTo)
    })

suspend fun Api.react(conversationId: Long, nativeId: String, key: String) {
    client.call("channel.react", buildJsonObject { put("conversation_id", conversationId); put("native_id", nativeId); put("key", key) })
}

suspend fun Api.unreact(conversationId: Long, reactionId: String) {
    client.call("channel.unreact", buildJsonObject { put("conversation_id", conversationId); put("reaction_id", reactionId) })
}

suspend fun Api.editMessage(conversationId: Long, nativeId: String, text: String) {
    client.call("channel.edit", buildJsonObject { put("conversation_id", conversationId); put("native_id", nativeId); put("text", text) })
}

suspend fun Api.deleteForEveryone(conversationId: Long, nativeId: String) {
    client.call("channel.delete", buildJsonObject { put("conversation_id", conversationId); put("native_id", nativeId) })
}

suspend fun Api.typing(conversationId: Long, typing: Boolean) {
    client.call("channel.typing", buildJsonObject { put("conversation_id", conversationId); put("typing", typing) })
}

suspend fun Api.incognito(): Boolean =
    ((client.call("settings.get") as? JsonObject)?.get("incognito") as? JsonPrimitive)?.content == "true"

suspend fun Api.setIncognito(on: Boolean): Boolean =
    ((client.call("settings.set_incognito", buildJsonObject { put("on", on) }) as? JsonObject)?.get("incognito") as? JsonPrimitive)?.content == "true"

/** The Matrix msgtype of a message item ("m.text", "m.image", …), or "" for other items. */
fun Item.msgType(): String = (payload as? JsonObject)?.get("msgtype")?.let { (it as? JsonPrimitive)?.content } ?: ""

/** Whether the item is media that renders as a picture (images and stickers). */
fun Item.isPicture(): Boolean = eventType == "m.sticker" || msgType() == "m.image"

/** Whether the item is a video (a GIF arrives as a looping video on most networks). */
fun Item.isVideo(): Boolean = msgType() == "m.video"

/** The caption of a media message: its body when the body is not just the file name. */
fun Item.caption(): String {
    val p = payload as? JsonObject ?: return ""
    val body = (p["body"] as? JsonPrimitive)?.content.orEmpty()
    val name = (p["filename"] as? JsonPrimitive)?.content.orEmpty()
    return if (name.isNotEmpty() && body != name) body.trim() else ""
}

/** The text an edit starts from: the message's current text. */
fun Item.editableText(): String? = if (msgType() == "m.text" || msgType() == "m.notice") summary else null

/** The reactions offered in the long-press menu (views.md "Message actions"). */
val QuickReactions = listOf("👍", "❤️", "😂", "😮", "😢", "🙏")

/** Whether [ts] is still within a network's time limit ([maxAgeMs] 0 = no limit). */
fun withinAge(ts: Long, maxAgeMs: Long, now: Long): Boolean = maxAgeMs <= 0 || now - ts <= maxAgeMs

