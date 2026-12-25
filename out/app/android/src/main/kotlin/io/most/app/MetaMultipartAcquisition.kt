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

    fun progress(total: Int, verified: Set<Int>, states: Map<MetaArchivePart, MetaArchivePartState>): String {
        val imported = verified + accepted.filterValues { states[it] == MetaArchivePartState.Committed }.keys
        val processing = accepted.count { (index, part) ->
            index !in imported && when (states[part]) {
                MetaArchivePartState.Pending, MetaArchivePartState.Downloading, MetaArchivePartState.WaitingRetry,
                MetaArchivePartState.Ready, MetaArchivePartState.Committing -> true
                else -> false
            }
        }
        val receipts = "${imported.size} of $total files imported"
        return if (processing == 0) receipts else "$receipts · $processing processing"
    }

    val queued: Int get() = accepted.size
}
