package io.most.shared

import androidx.compose.foundation.ExperimentalFoundationApi
import androidx.compose.foundation.text.contextmenu.builder.TextContextMenuBuilderScope
import androidx.compose.foundation.text.contextmenu.builder.item
import androidx.compose.foundation.text.contextmenu.data.TextContextMenuComponent
import androidx.compose.foundation.text.contextmenu.data.TextContextMenuData
import androidx.compose.foundation.text.contextmenu.data.TextContextMenuItem
import androidx.compose.foundation.text.contextmenu.data.TextContextMenuKeys
import androidx.compose.foundation.text.contextmenu.data.TextContextMenuSession
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertTrue

@OptIn(ExperimentalFoundationApi::class)
class ComposerAndroidPasteMenuTest {
    @Test
    fun textOnlyKeepsComposePasteAndOtherActions() {
        val keys = listOf(TextContextMenuKeys.CutKey, TextContextMenuKeys.CopyKey, TextContextMenuKeys.PasteKey)
        assertEquals(keys, keys.filter { keepComposerPasteMenuItem(it, usesImagePaste = false) })
    }

    @Test
    fun imageOnlyAndMixedClipsProduceOnePasteAndRetainCopy() {
        for (hasText in listOf(false, true)) {
            val scope = TextContextMenuBuilderScope::class.java.getDeclaredConstructor().newInstance()
            var insertedText = false
            var attachedImage = false
            scope.item(TextContextMenuKeys.CopyKey, "Copy") {}
            if (hasText) scope.item(TextContextMenuKeys.PasteKey, "Paste") { insertedText = true }
            scope.addComposerImagePaste("Paste") { attachedImage = true }

            // Inspect the actual menu components produced by the pinned Android builder.
            val methods = TextContextMenuBuilderScope::class.java.methods
            val addFilter = methods.single { it.name.startsWith("addFilter\$") }
            val keep: (TextContextMenuComponent) -> Boolean = { keepComposerPasteMenuItem(it.key, usesImagePaste = true) }
            addFilter.invoke(scope, keep)
            val build = methods.single { it.name.startsWith("build\$") }
            val data = build.invoke(scope) as TextContextMenuData
            val items = data.components.filterIsInstance<TextContextMenuItem>()
            assertEquals(listOf("Copy", "Paste"), items.map { it.label })
            items.last().onClick(object : TextContextMenuSession {
                override fun close() {}
            })
            assertTrue(attachedImage)
            assertFalse(insertedText)
        }
    }
}
