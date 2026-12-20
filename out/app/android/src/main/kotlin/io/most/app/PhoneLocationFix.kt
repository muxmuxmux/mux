package io.most.app

import kotlinx.coroutines.withTimeoutOrNull

internal sealed interface PhoneLocationFix<out T> {
    data class Available<T>(val fix: T) : PhoneLocationFix<T>
    data object Unavailable : PhoneLocationFix<Nothing>
    data object TimedOut : PhoneLocationFix<Nothing>
}

internal suspend fun <T : Any> awaitPhoneLocationFix(
    timeoutMs: Long,
    currentFix: suspend () -> T?,
): PhoneLocationFix<T> = withTimeoutOrNull(timeoutMs) {
    val fix = currentFix()
    if (fix == null) PhoneLocationFix.Unavailable else PhoneLocationFix.Available(fix)
} ?: PhoneLocationFix.TimedOut
