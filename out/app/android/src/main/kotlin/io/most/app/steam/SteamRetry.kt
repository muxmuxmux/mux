package io.most.app.steam

import kotlinx.coroutines.CancellationException

/** The wait before a saved Steam session connects again (steam.md). */
internal const val STEAM_RETRY_MS = 30_000L
private const val STEAM_RETRY_CAP_MS = 16 * 60_000L

/**
 * The wait after a lost Steam connection, repeated while the phone has no network: an attempt then
 * could only fail.
 */
internal suspend fun waitToReconnect(online: () -> Boolean, pause: suspend (Long) -> Unit) {
    do pause(STEAM_RETRY_MS) while (!online())
}

/** Reads until [read] answers, waiting longer after each failure and reporting it to [failed]. */
internal suspend fun <T> readUntilAnswered(
    pause: suspend (Long) -> Unit, failed: (Exception) -> Unit, read: suspend () -> T,
): T {
    var wait = STEAM_RETRY_MS
    while (true) {
        try {
            return read()
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            failed(e)
        }
        pause(wait)
        wait = minOf(wait * 2, STEAM_RETRY_CAP_MS)
    }
}
