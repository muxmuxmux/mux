package io.most.app

/** JNI binding of libmost's C ABI (core-api.md); see src/main/cpp/most_jni.c. */
object MostNative {
    init {
        System.loadLibrary("most")
        System.loadLibrary("most_jni")
    }

    @Volatile
    var eventSink: ((ByteArray) -> Unit)? = null

    @JvmStatic
    external fun nativeInit(config: ByteArray): ByteArray

    @JvmStatic
    external fun nativeCall(request: ByteArray): ByteArray

    @JvmStatic
    external fun nativeBackup(request: ByteArray): ByteArray

    @JvmStatic
    external fun nativeShutdown()

    /** Called by the core from its own threads; must return quickly. */
    @JvmStatic
    fun onEvent(json: ByteArray) {
        eventSink?.invoke(json)
    }
}
