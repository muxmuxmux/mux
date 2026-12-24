package io.most.app

import io.most.shared.MessageChannelPrefix

internal data class MessageChannelPolicy(
    val dndBypass: Boolean = false,
    val mutedChannels: List<String> = emptyList(),
)

internal inline fun <T> readMessageChannelPolicy(
    load: () -> List<T>,
    id: (T) -> String,
    isMuted: (T) -> Boolean,
    canBypassDnd: (T) -> Boolean,
): MessageChannelPolicy = runCatching {
    val muted = mutableListOf<String>()
    var dndBypass = false
    for (channel in load()) {
        val channelId = id(channel)
        if (!channelId.startsWith(MessageChannelPrefix)) continue
        if (isMuted(channel)) {
            muted.add(channelId.removePrefix(MessageChannelPrefix))
        } else if (!dndBypass) {
            dndBypass = canBypassDnd(channel)
        }
    }
    MessageChannelPolicy(dndBypass, muted)
}.getOrElse { MessageChannelPolicy() }
