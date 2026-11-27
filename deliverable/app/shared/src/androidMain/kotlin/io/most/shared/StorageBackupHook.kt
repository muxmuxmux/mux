package io.most.shared

/** Android host owns document picking and backup lifecycle. */
object StorageBackupHook {
    var export: (() -> Unit)? = null
}
