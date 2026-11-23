package io.most.shared

import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.padding
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.ui.Modifier
import androidx.compose.ui.input.pointer.PointerEventPass
import androidx.compose.ui.unit.dp

/**
 * The channel rail of the person, merged-group and All-activity views (views.md "Network filter and
 * search"): All, then one compact entry per network, in a left column that a right swipe on [content]
 * slides in. It is never remembered: each view opens with it hidden. Swipe left or Back hides it.
 *
 * Right swipes are claimed before the timeline sees them, so the timeline's own left swipe (revealing
 * message times) and long-press keep working while the rail is hidden.
 */
@Composable
fun TimelineRail(
    networks: List<String>,
    active: List<String>,
    onPick: (String?) -> Unit,
    content: @Composable () -> Unit,
) {
    val state = remember { SnapReveal() }
    val scope = rememberCoroutineScope()
    PlatformBackHandler(enabled = state.open) { state.animateTo(scope, false) }
    // A rail with only All has nothing to pick, as the chips it replaces did not show for one network.
    val useful = networks.size > 1 || active.isNotEmpty()
    HubRailLayout(state, permanent = false, railWidth = RailWidth, pass = PointerEventPass.Initial, swipeEnabled = useful, rail = {
        RailColumn {
            RailEntry("All", null, active.isEmpty(), 0) { onPick(null) }
            for (n in networks) RailEntry(chipLabel(n), n, n in active, 0) { onPick(n) }
        }
    }, content = content)
}

/** The header's quiet mark of the active network filter: the network's glyph, or nothing for All. */
@Composable
fun TimelineFilterMark(active: List<String>) {
    val n = active.singleOrNull() ?: return
    Box(Modifier.padding(start = 6.dp)) { NetworkIcon(n, 14) }
}
