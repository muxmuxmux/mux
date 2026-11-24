package io.most.shared

import kotlin.test.Test
import kotlin.test.assertEquals

class HubMenuTest {
    @Test
    fun scheduledAndMergeSuggestionsShowOnlyWhenThereAreSome() {
        assertEquals(listOf(HubMenuItem.Search, HubMenuItem.Incognito, HubMenuItem.Settings), hubMenuItems(0, 0))
        assertEquals(listOf(HubMenuItem.Search, HubMenuItem.Incognito, HubMenuItem.MergeSuggestions, HubMenuItem.Settings),
            hubMenuItems(scheduledCount = 0, suggestionCount = 3))
        assertEquals(listOf(HubMenuItem.Search, HubMenuItem.Incognito, HubMenuItem.Scheduled, HubMenuItem.Settings),
            hubMenuItems(scheduledCount = 2, suggestionCount = 0))
        assertEquals(listOf(HubMenuItem.Search, HubMenuItem.Incognito, HubMenuItem.Scheduled, HubMenuItem.MergeSuggestions, HubMenuItem.Settings),
            hubMenuItems(scheduledCount = 1, suggestionCount = 1))
    }

    @Test
    fun mergeSuggestionsNamesTheCount() {
        assertEquals("Merge suggestions · 3", mergeSuggestionsLabel(3))
    }
}
