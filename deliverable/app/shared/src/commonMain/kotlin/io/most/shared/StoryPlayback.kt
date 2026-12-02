package io.most.shared

/** How long a photo or text story shows before the viewer moves on (graph.md "Stories and statuses"). */
internal const val StoryStillMillis = 5_000L

/**
 * How full the current story's bar is, 0..1. A video's bar follows its playback position and
 * length, so a video that has not started stays empty; a still story fills over [StoryStillMillis].
 */
internal fun storyProgress(kind: String, elapsedMs: Long, positionMs: Long, durationMs: Long): Float =
    if (kind == "video") {
        if (durationMs <= 0L) 0f else (positionMs.toFloat() / durationMs).coerceIn(0f, 1f)
    } else (elapsedMs.toFloat() / StoryStillMillis).coerceIn(0f, 1f)

/** Where the viewer goes next. */
internal sealed interface StoryStep {
    data class Item(val index: Int) : StoryStep
    data object NextPerson : StoryStep
    data object PreviousPerson : StoryStep
    data object Close : StoryStep
}

/** After a story ends or the user taps right: the next story, else the next person, else close. */
internal fun storyForward(index: Int, count: Int, hasNextPerson: Boolean): StoryStep = when {
    index + 1 < count -> StoryStep.Item(index + 1)
    hasNextPerson -> StoryStep.NextPerson
    else -> StoryStep.Close
}

/** A left tap: the previous story, else the previous person, else the first story again. */
internal fun storyBackward(index: Int, hasPreviousPerson: Boolean): StoryStep = when {
    index > 0 -> StoryStep.Item(index - 1)
    hasPreviousPerson -> StoryStep.PreviousPerson
    else -> StoryStep.Item(0)
}

/**
 * The people the strip's story viewer plays through, left to right (views.md "Pinning"): pinned
 * people with a story in pin order, then the story tiles, then statuses. Friend statuses open a
 * profile rather than the viewer, so they are skipped.
 */
internal fun storyViewOrder(pins: List<Thread>, stories: List<GraphStoryPerson>): List<GraphStoryPerson> {
    val byScope = stories.associateBy { it.stripId }
    val pinned = pins.mapNotNull { byScope[it.personId ?: -it.conversationId] }
    val tiles = stripTiles(pins, stories, emptyList(), emptyList(), emptyList()).mapNotNull {
        when (it) {
            is StripTile.Story -> it.entry
            is StripTile.Status -> it.entry
            else -> null
        }
    }
    val seen = HashSet<Long>()
    return (pinned + tiles).filter { it.preview.key.isNotBlank() && !it.preview.isFriendStatus && seen.add(it.stripId) }
}

/** A story viewer opened from the strip: who is showing, the exact story if one was tapped, and the order. */
internal data class StripStoryOpen(val entry: GraphStoryPerson, val key: String?, val order: List<GraphStoryPerson>)

/** The person [step] places away from [current] in [order], or null at either end. */
internal fun storyNeighbour(order: List<GraphStoryPerson>, current: Long, step: Int): GraphStoryPerson? {
    val i = order.indexOfFirst { it.stripId == current }
    return if (i < 0) null else order.getOrNull(i + step)
}

/** What tapping the author's name in the story viewer's header does (views.md "Story viewer header"). */
internal sealed interface StoryAuthorAction {
    data class Chat(val personId: Long) : StoryAuthorAction
    data class Profile(val personId: Long) : StoryAuthorAction
    /** The viewer was opened inside this person's chat: closing returns to it. */
    data object Close : StoryAuthorAction
    data object None : StoryAuthorAction
}

internal fun storyAuthorAction(authorId: Long, chatPersonId: Long?, canOpenChat: Boolean, canOpenProfile: Boolean): StoryAuthorAction =
    when {
        authorId <= 0L -> StoryAuthorAction.None
        chatPersonId == authorId -> StoryAuthorAction.Close
        canOpenChat -> StoryAuthorAction.Chat(authorId)
        canOpenProfile -> StoryAuthorAction.Profile(authorId)
        else -> StoryAuthorAction.None
    }
