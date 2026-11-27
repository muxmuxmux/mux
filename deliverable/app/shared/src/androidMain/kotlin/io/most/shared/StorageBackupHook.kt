package io.most.shared

/** Android host owns document picking and backup lifecycle. */
object StorageBackupHook {
    var schedule: (() -> Unit)? = null
    var history: (() -> Unit)? = null
    var export: (() -> Unit)? = null
}
