package io.most.app

import kotlinx.coroutines.CompletableDeferred

internal enum class PhoneActivityResultKind { OnePhoto, TwoPhotos, ThreePhotos, Camera, Contact }

/** Runs on the activity's main thread and outlives a request while its system UI is open. */
internal class PhoneActivityResultSlot {
    class Pending(val kind: PhoneActivityResultKind) {
        val answer = CompletableDeferred<Any?>()
    }

    private var pending: Pending? = null
    private var closed = false

    fun begin(kind: PhoneActivityResultKind): Pending? {
        if (closed || pending != null) return null
        return Pending(kind).also { pending = it }
    }

    fun delivered(kind: PhoneActivityResultKind, value: Any?) {
        val operation = pending?.takeIf { it.kind == kind } ?: return
        pending = null
        operation.answer.complete(value)
    }

    fun launchFailed(operation: Pending) {
        if (pending !== operation) return
        pending = null
        operation.answer.cancel()
    }

    fun cancelWaiting() {
        pending?.answer?.cancel()
    }

    fun close() {
        closed = true
        cancelWaiting()
        pending = null
    }
}
