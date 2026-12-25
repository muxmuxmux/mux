package io.most.shared

import androidx.compose.runtime.saveable.listSaver

internal object HomePagerPage {
    const val LeftRail = "home:rail:left"
    const val RightRail = "home:rail:right"
    const val Inbox = "view:inbox"
    const val Calendar = "view:calendar"

    fun isRail(key: String): Boolean = key == LeftRail || key == RightRail
}

internal class HomePagerSwipe internal constructor(
    internal val origin: HomePagerState,
    val target: String,
)

/** The horizontal strip contains Home pages and rail stops. Screen destinations use NavHost. */
internal class HomePagerState private constructor(
    val permanentOrder: List<String>,
    val profileId: String?,
    val selected: String,
) {
    val pages: List<String> = buildList {
        add(HomePagerPage.LeftRail)
        addAll(permanentOrder)
        add(HomePagerPage.RightRail)
    }

    /** Supply the visible, eligible Home rows for the current profile. */
    fun configure(order: List<String>, profileId: String?): HomePagerState {
        val permanent = normalizedOrder(order)
        if (profileId == this.profileId && permanent == permanentOrder) return this
        val target = selected.takeIf { HomePagerPage.isRail(it) || it in permanent } ?: permanent.first()
        return HomePagerState(permanent, profileId, target)
    }

    fun open(destination: String): HomePagerState =
        if (destination in pages) select(destination) else this

    /** Plan one adjacent page before a drag. Discard the plan if the drag is canceled. */
    fun planSwipe(delta: Int): HomePagerSwipe? {
        if (delta != -1 && delta != 1) return null
        val target = pages.getOrNull(pages.indexOf(selected) + delta) ?: return null
        return HomePagerSwipe(this, target)
    }

    /** Commit only after the host settles on the planned page. Earlier configurations cannot settle. */
    fun commitSwipe(swipe: HomePagerSwipe): HomePagerState =
        if (swipe.origin === this) select(swipe.target) else this

    fun move(delta: Int): HomePagerState = planSwipe(delta)?.let(::commitSwipe) ?: this

    fun backToHome(): HomePagerState = select(permanentOrder.first())

    private fun select(target: String): HomePagerState =
        if (target == selected) this else HomePagerState(permanentOrder, profileId, target)

    companion object {
        fun create(
            permanentOrder: List<String> = listOf(HomePagerPage.Inbox, HomePagerPage.Calendar),
            profileId: String? = null,
        ): HomePagerState {
            val permanent = normalizedOrder(permanentOrder)
            return HomePagerState(permanent, profileId, permanent.first())
        }

        val Saver = listSaver<HomePagerState, String>(
            save = { listOf(it.profileId.orEmpty(), it.selected) + it.permanentOrder },
            restore = { if (it.size < 3) null else create(it.drop(2), it[0].ifEmpty { null }).open(it[1]) },
        )

        private fun normalizedOrder(order: List<String>): List<String> =
            order.filterNot { it.isBlank() || HomePagerPage.isRail(it) }.distinct().ifEmpty { listOf(HomePagerPage.Inbox) }
    }
}
