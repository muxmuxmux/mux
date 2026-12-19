package io.most.app

/** Orders browser acquisition independently from the runner's completed receipts. */
internal class MetaMultipartAcquisition {
    private val accepted = linkedMapOf<Int, MetaArchivePart>()

    fun accept(part: MetaArchivePart) {
        accepted[part.partIndex] = part
    }

    fun recoverMissing(states: Map<MetaArchivePart, MetaArchivePartState>): Int? {
        val failed = accepted.entries.firstOrNull { (_, part) ->
            states[part] in setOf(MetaArchivePartState.NeedsGesture, MetaArchivePartState.Failed, MetaArchivePartState.Uncertain)
        } ?: return null
        accepted.remove(failed.key)
        return failed.key
    }

    fun next(indices: List<Int>, verified: Set<Int>): Int? =
        indices.firstOrNull { it !in verified && it !in accepted }

    fun permits(candidate: Int, indices: List<Int>, verified: Set<Int>, pinned: Int?): Boolean =
        candidate == (pinned ?: next(indices, verified)) && candidate !in accepted && candidate !in verified

    val queued: Int get() = accepted.size
}
