package io.most.shared

import androidx.compose.ui.text.font.FontWeight
import kotlin.test.Test
import kotlin.test.assertEquals

class SharedSearchTest {
    data class Row(val id: Int, val name: String)

    @Test
    fun selectionSurvivesQueriesAndRefreshesById() {
        val saved = listOf(Row(1, "Alice"), Row(2, "Bob"), Row(3, "Charlie"))
        val matches = listOf(Row(4, "Bob"), Row(2, "Bob Smith"), Row(2, "Bob Smith"))
        assertEquals(
            listOf(Row(2, "Bob Smith"), Row(1, "Alice"), Row(4, "Bob")),
            retainedSearchRows(matches, listOf(2, 1), saved, Row::id),
        )
        assertEquals(
            listOf(Row(1, "Alice"), Row(4, "Bob"), Row(2, "Bob Smith")),
            retainedSearchRows(matches, listOf(1), saved, Row::id),
        )
    }

    @Test
    fun searchSnippetBoldsUnicodeMatchesAndKeepsLiteralBrackets() {
        val hit = SearchHit("item", 1, snippet = "😀 [Šimon] [?] 七", snippetParts = listOf(
            SearchSnippetPart("😀 ["), SearchSnippetPart("Šimon", match = true),
            SearchSnippetPart("] [?] "), SearchSnippetPart("七", match = true),
        ))
        val formatted = searchSnippetText(hit)
        assertEquals(hit.snippet, formatted.text)
        assertEquals(listOf("Šimon", "七"), formatted.spanStyles.map { formatted.text.substring(it.start, it.end) })
        assertEquals(listOf(FontWeight.Bold, FontWeight.Bold), formatted.spanStyles.map { it.item.fontWeight })
        assertEquals("[literal]", searchSnippetText(hit.copy(snippet = "[literal]", snippetParts = emptyList())).text)
    }
}
