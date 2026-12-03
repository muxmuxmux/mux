package io.most.shared

import java.util.concurrent.ExecutorService
import java.util.concurrent.Executors

/**
 * What friends' voices and the mux voices share of sherpa-onnx (apps.md "Text to speech:
 * sherpa-onnx"): one speech thread, so the two never synthesize at once, and the callback form the
 * JNI expects. The library itself is loaded once by the vendored API's companion objects.
 */
object SherpaRuntime {
    /** The one thread every sherpa-onnx synthesis runs on. */
    val executor: ExecutorService = Executors.newSingleThreadExecutor { r -> java.lang.Thread(r, "sherpa-tts") }

    /**
     * [f] as the callback object the JNI can call. It looks the method up as
     * invoke([F)Ljava/lang/Integer;, which lambdas compiled by Kotlin 2 (invokedynamic) don't have,
     * so a plain lambda fails with NoSuchMethodError.
     */
    @Suppress("UNCHECKED_CAST")
    fun callback(f: (FloatArray) -> Int): (FloatArray) -> Int = CallbackAdapter(f) as (FloatArray) -> Int

    private class CallbackAdapter(private val f: (FloatArray) -> Int) : (FloatArray) -> Int? {
        override fun invoke(samples: FloatArray): Int? = f(samples)
    }
}
