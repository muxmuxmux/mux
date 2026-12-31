package io.most.app.steam

import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.NonCancellable
import kotlinx.coroutines.withContext

internal data class SteamMultiSendAttempt(val attempt: String, val clientId: String, val peer: Long, val text: String)
internal data class SteamMultiSendOutcome(val kind: String, val acknowledgement: SteamFriendMessage? = null)

/** The caller already owns the durable claim. Nothing in this path repeats the provider call. */
internal suspend fun dispatchSteamMultiSend(
    attempt: SteamMultiSendAttempt,
    eligible: (Long) -> Boolean,
    send: suspend (Long, String, String) -> SteamFriendMessage,
    complete: (SteamMultiSendOutcome) -> Unit,
) {
    var outcome = SteamMultiSendOutcome("uncertain")
    try {
        if (!eligible(attempt.peer)) {
            outcome = SteamMultiSendOutcome("failed")
            return
        }
        try {
            val ack = send(attempt.peer, attempt.text, attempt.clientId)
            if (ack.peerId == attempt.peer && ack.outgoing && ack.timestampSeconds > 0) {
                outcome = SteamMultiSendOutcome("sent", ack)
            }
        } catch (e: CancellationException) {
            throw e
        } catch (_: Exception) {
            // An error after submission cannot prove that Steam did not accept it.
        }
    } finally {
        withContext(NonCancellable) {
            if (runCatching { complete(outcome) }.isFailure && outcome.kind != "uncertain") {
                // A lost local acknowledgement can be held without retrying the Steam request.
                runCatching { complete(SteamMultiSendOutcome("uncertain")) }
            }
        }
    }
}
