package io.most.shared

import kotlin.test.Test
import kotlin.test.assertEquals

class FinderPairedActionsTest {
    @Test
    fun pairingIdsAppearForSameNameAndTaskOnly() {
        val laptopChat = FinderPairedRoute("mux:one", "muxchat", "Laptop", verification = "ONE")
        val laptopPing = FinderPairedRoute("kde:two", "kdeconnect", "Laptop", verification = "TWO")
        val anotherLaptopPing = FinderPairedRoute("kde:three", "kdeconnect", "Laptop", verification = "THREE")

        assertEquals("Open Mux chat", laptopChat.shortcutLabel)
        assertEquals("Send KDE Connect Ping", laptopPing.shortcutLabel)
        assertEquals(emptyMap(), finderPairingLabels(listOf(laptopChat, laptopPing)))
        assertEquals(mapOf("kde:two" to "Pairing ID TWO", "kde:three" to "Pairing ID THREE"),
            finderPairingLabels(listOf(laptopChat, laptopPing, anotherLaptopPing)))
    }
}
