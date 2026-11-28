package io.most.app

import io.most.shared.AccountExportGuide
import io.most.shared.PageControl
import io.most.shared.PageSnapshot
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class AccountExportOptionsTest {
    @Test
    fun linkedInChoosesOnlyTheArchiveRadio() {
        val guide = AccountExportGuide.LinkedIn
        val choice = PageControl(1, "radio", "Download larger data archive", checked = false)
        val request = PageControl(2, "button", "Request archive")
        val page = PageSnapshot(listOf(choice, request), "Download your data\nRequest archive", guide.url)

        assertEquals(choice, accountExportOption(guide, "", page)?.control)
        assertEquals(choice, accountExportOption(guide, "", page.copy(
            url = "https://www.linkedin.com/mypreferences/d/download-my-data",
        ))?.control)
        assertNull(accountExportOption(guide, "", page.copy(controls = listOf(request))))
        assertNull(accountExportOption(guide, "", page.copy(controls = listOf(choice.copy(checked = true)))))
        assertNull(accountExportOption(guide, "", page.copy(url = "https://www.linkedin.com/login")))
    }

    @Test
    fun metaOptionsRequireTheExpectedProfileAndRecognizedStep() {
        for (guide in listOf(AccountExportGuide.Facebook, AccountExportGuide.Instagram)) {
            val profile = "Alice Example • ${guide.provider}"
            val save = PageControl(5, "button", "Save")
            val options = mapOf(
                "Choose where to export" to PageControl(0, "button", "Export to device"),
                "Format" to PageControl(1, "radio", "JSON", checked = false),
                "Date range" to PageControl(2, "radio", "All time May take longer to export", checked = false),
            )
            for ((heading, option) in options) {
                val page = PageSnapshot(listOf(option, save), "$profile\n$heading", guide.url)
                assertEquals(option, accountExportOption(guide, "Alice Example", page)?.control)
                assertNull(accountExportOption(guide, "Bob Example", page))
                assertNull(accountExportOption(guide, "", page))
                assertNull(accountExportOption(guide, "Alice Example", page.copy(controls = listOf(save))))
                assertNull(accountExportOption(guide, "Alice Example", page.copy(text = "$profile\nConfirm your export")))
            }
        }
    }

    @Test
    fun untrustedPagesAndAmbiguousControlsStayManual() {
        val guide = AccountExportGuide.Instagram
        val control = PageControl(0, "radio", "JSON", checked = false)
        val page = PageSnapshot(listOf(control), "Alice Example • Instagram\nFormat", guide.url)
        val browser = exportPolicy(guide)

        assertTrue(browser.allows("https://www.instagram.com/accounts/login/"))
        for (url in listOf(
            "http://accountscenter.instagram.com/info_and_permissions/",
            "https://accountscenter.instagram.com:444/info_and_permissions/",
            "https://alice@accountscenter.instagram.com/info_and_permissions/",
            "https://accountscenter.instagram.com.example.com/info_and_permissions/",
        )) {
            assertFalse(browser.allows(url))
            assertNull(accountExportOption(guide, "Alice Example", page.copy(url = url)))
        }
        assertNull(accountExportOption(guide, "Alice Example", page.copy(url = AccountExportGuide.Facebook.url)))
        assertNull(accountExportOption(guide, "Alice Example", page.copy(controls = listOf(control, control.copy(i = 1)))))
    }
}
