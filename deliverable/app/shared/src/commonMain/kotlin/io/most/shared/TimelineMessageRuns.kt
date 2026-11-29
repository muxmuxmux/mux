package io.most.shared

private const val MessageRunGapMs = 120_000L

internal enum class MessageRunPosition(val startsRun: Boolean, val endsRun: Boolean) {
    Single(true, true),
    First(true, false),
    Middle(false, false),
    Last(false, true),
}

/** The last actual message in the oldest-first view, independent of typing and system rows. */
internal fun chatMessageTail(entries: List<TimelineEntry>): TimelineEntry? = entries.lastOrNull { entry ->
    entry.multiSend != null || entry.item?.let { it.kind in setOf("message", "email") && it.systemLine() == null } == true
}

internal fun chatDeliveryItem(tail: Item?, visibleItem: Item, albums: AlbumIndex): Item? =
    tail?.takeIf { it.fromMe && !it.redacted && albums.visibleRowId(it) == visibleItem.id }

/** Positions for joined chat bubbles in an oldest-first timeline. Each item retains its own row. */
internal fun timelineMessageRuns(
    entries: List<TimelineEntry>,
    albums: AlbumIndex,
    firstUnreadId: Long?,
    hasSeparator: (olderTs: Long, newerTs: Long) -> Boolean = { _, _ -> false },
    localDay: (Long) -> Long = { localParts(it).epochDay },
): Map<Long, MessageRunPosition> {
    val positions = mutableMapOf<Long, MessageRunPosition>()
    var previous: TimelineEntry? = null
    for (entry in entries) {
        val older = previous
        val item = entry.groupableMessage(albums)
        previous = entry.takeIf { item != null }
        if (item == null || older == null || item.id == firstUnreadId) continue
        val prior = checkNotNull(older.item)
        if (!sameMessageRun(prior, older.network, item, entry.network)) continue
        if (localDay(prior.ts) != localDay(item.ts) || hasSeparator(prior.ts, item.ts)) continue
        positions[prior.id] = if (prior.id in positions) MessageRunPosition.Middle else MessageRunPosition.First
        positions[item.id] = MessageRunPosition.Last
    }
    return positions
}

private fun TimelineEntry.groupableMessage(albums: AlbumIndex): Item? {
    val i = item ?: return null
    return i.takeIf {
        multiSend == null && it.kind == "message" && it.ts > 0 && it.conversationId > 0 &&
            it.accountId.isNotBlank() && !it.redacted && it.via == null && it.systemLine() == null &&
            (it.fromMe || (it.senderIdentityId ?: 0) > 0) && !albums.hides(it) && albums.albumOf(it) == null
    }
}

private fun sameMessageRun(older: Item, olderNetwork: String, newer: Item, newerNetwork: String): Boolean {
    val network = groupSenderNetwork(newer, newerNetwork)
    if (network.isBlank() || network != groupSenderNetwork(older, olderNetwork) ||
        older.accountId != newer.accountId || older.conversationId != newer.conversationId ||
        older.senderIdentityId != newer.senderIdentityId || older.fromMe != newer.fromMe ||
        newer.ts - older.ts !in 0..MessageRunGapMs) return false
    val delivery = messageDeliveryLabel(newer)
    return messageDeliveryLabel(older) == delivery &&
        (delivery != DeliveryLabel.Failed || older.sendError == newer.sendError)
}
