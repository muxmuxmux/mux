package io.most.app

import java.net.URI
import java.net.URLDecoder

internal enum class TakeoutDownloadWait {
    Loading, GoogleVerification, CheckingAccount, AccountUnverified, AccountBeforeFile, AccountChanged, NoResponse, LoadFailed,
}

/** The export or part Mux chose, never a target recovered from Google's verification page. */
internal class TakeoutDownloadRecovery {
    var target: String? = null
        private set
    var checkingBeforeFile = false
        private set
    var needsAccount = true
        private set

    fun select(target: String) {
        require(takeoutSetupHost(target) == "takeout.google.com")
        this.target = target
        checkingBeforeFile = false
    }

    fun requireAccount() {
        needsAccount = true
    }

    fun accountVerified(): String? {
        needsAccount = false
        if (!checkingBeforeFile) return null
        checkingBeforeFile = false
        return target
    }

    fun continueTo(wait: TakeoutDownloadWait?, shownUrl: String?, accountPage: String): String? {
        val noDocument = shownUrl == null || shownUrl == "about:blank"
        if (takeoutSetupHost(shownUrl) == null && !(noDocument &&
                wait in setOf(TakeoutDownloadWait.AccountBeforeFile, TakeoutDownloadWait.NoResponse, TakeoutDownloadWait.LoadFailed))) return null
        if (target == null || takeoutSetupHost(accountPage) != "takeout.google.com") return null
        return when (wait) {
            TakeoutDownloadWait.AccountBeforeFile -> {
                checkingBeforeFile = true
                accountPage
            }
            TakeoutDownloadWait.GoogleVerification, TakeoutDownloadWait.AccountUnverified,
            TakeoutDownloadWait.NoResponse, TakeoutDownloadWait.LoadFailed ->
                if (checkingBeforeFile) accountPage else target
            else -> null
        }
    }
}

private data class TakeoutPartSelectors(val job: String?, val part: Int?, val account: Int?)

private fun takeoutPartSelectors(url: String): TakeoutPartSelectors? = runCatching {
    val uri = URI(url)
    val values = mutableMapOf<String, String>()
    for (field in uri.rawQuery.orEmpty().split('&')) {
        val key = URLDecoder.decode(field.substringBefore('='), "UTF-8")
        if (key !in setOf("j", "i", "authuser")) continue
        val value = URLDecoder.decode(field.substringAfter('=', ""), "UTF-8")
        if (value.isEmpty() || values.put(key, value) != null) return null
    }
    val part = values["i"]?.let { it.toIntOrNull()?.takeIf { i -> i >= 0 } ?: return null }
    val queryAccount = values["authuser"]?.let { it.toIntOrNull()?.takeIf { i -> i >= 0 } ?: return null }
    val pathAccount = Regex("(?:^|/)u/([^/]+)(?:/|$)").find(uri.path.orEmpty())?.groupValues?.get(1)
        ?.let { it.toIntOrNull()?.takeIf { i -> i >= 0 } ?: return null }
    if (pathAccount != null && queryAccount != null && pathAccount != queryAccount) return null
    TakeoutPartSelectors(values["j"], part, pathAccount ?: queryAccount)
}.getOrNull()

/** WebView does not provide a navigation ID with its DownloadListener callback. */
internal class TakeoutDownloadCallbacks {
    private val handedUrls = ArrayDeque<String>()

    fun part(
        armedUrl: String?,
        queuedIndex: Int?,
        unindexedPosition: Int,
        confirmedAccountIndex: Int?,
        callbackUrl: String,
        fileName: String,
        handed: Set<Int>,
    ): Int? {
        if (callbackUrl in handedUrls) return null
        val armed = armedUrl?.let { takeoutPartSelectors(it) ?: return null }
        val callback = takeoutPartSelectors(callbackUrl) ?: return null
        val fileIndex = Regex("^takeout-.*-(\\d{3,})\\.(zip|tgz)$", RegexOption.IGNORE_CASE)
            .matchEntire(fileName)?.groupValues?.get(1)?.toIntOrNull()?.minus(1)
        if (fileIndex != null && fileIndex < 0) return null

        val indices = listOfNotNull(queuedIndex, armed?.part, callback.part, fileIndex)
        if (indices.distinct().size > 1) return null
        if (armed?.job != null && callback.job != null && armed.job != callback.job) return null
        if (listOfNotNull(confirmedAccountIndex, armed?.account, callback.account).distinct().size > 1) return null

        if (armed == null && callback.part == null && fileIndex == null) return null
        val index = indices.firstOrNull() ?: unindexedPosition
        return index.takeUnless { it in handed }
    }

    fun recordHandoff(callbackUrl: String) {
        if (handedUrls.size == 32) handedUrls.removeFirst()
        handedUrls.addLast(callbackUrl)
    }
}
