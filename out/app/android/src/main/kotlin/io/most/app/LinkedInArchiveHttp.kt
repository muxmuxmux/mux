package io.most.app

import java.net.URI

/** Classify only the observed archive fetch, never a provider's unrelated subresources. */
internal fun linkedInArchiveHttpIssue(url: String, status: Int): String? = runCatching {
    val uri = URI(url)
    if (status in 500..599 && uri.scheme == "https" && uri.host == "www.linkedin.com" &&
        uri.port in setOf(-1, 443) && uri.rawUserInfo == null && uri.rawFragment == null &&
        uri.path in setOf("/mysettings-api/settingsApiArchivedMemberDataDownload/",
            "/mysettings-api/settingsApiArchivedMemberDataDownload")) "provider_error" else null
}.getOrNull()

/** Only a blocked GET redirect during the verified archive selection can explain a handoff timeout. */
internal class LinkedInArchiveHandoff {
    private var selectionStarted = false
    private var redirectBlocked = false

    fun beginSelection() {
        selectionStarted = true
        redirectBlocked = false
    }

    fun recordBlockedNavigation(method: String, redirect: Boolean): Boolean {
        val duringHandoff = selectionStarted && method == "GET" && redirect
        if (duringHandoff) redirectBlocked = true
        return duringHandoff
    }

    fun httpIssue(url: String, method: String, status: Int): String? =
        if (selectionStarted && method == "GET") linkedInArchiveHttpIssue(url, status) else null

    fun missingCallbackIssue(): String = if (redirectBlocked) "link_origin" else "link_timeout"
}
