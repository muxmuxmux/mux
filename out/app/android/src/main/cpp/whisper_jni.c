// JNI bridge to whisper.cpp for on-device voice-note transcription (apps.md "On-device language
// tools"). Kotlin side: io.most.shared.WhisperNative. Audio never leaves the device.
#include <jni.h>
#include <stdatomic.h>
#include <stdlib.h>
#include <string.h>
#include <android/log.h>

#include "whisper.h"

#define TAG "most-whisper"

static void throw_runtime(JNIEnv *env, const char *msg) {
    jclass cls = (*env)->FindClass(env, "java/lang/RuntimeException");
    if (cls != NULL) (*env)->ThrowNew(env, cls, msg);
}

static void quiet_log(enum ggml_log_level level, const char *text, void *user) {
    (void) user;
    if (level >= GGML_LOG_LEVEL_WARN) __android_log_write(ANDROID_LOG_WARN, TAG, text);
}

JNIEXPORT jlong JNICALL
Java_io_most_shared_WhisperNative_nativeInit(JNIEnv *env, jclass cls, jstring path) {
    (void) cls;
    whisper_log_set(quiet_log, NULL);
    const char *p = (*env)->GetStringUTFChars(env, path, NULL);
    if (p == NULL) return 0;
    struct whisper_context_params cparams = whisper_context_default_params();
    cparams.use_gpu = false;
    struct whisper_context *ctx = whisper_init_from_file_with_params(p, cparams);
    (*env)->ReleaseStringUTFChars(env, path, p);
    if (ctx == NULL) {
        throw_runtime(env, "could not load the speech model");
        return 0;
    }
    return (jlong) (intptr_t) ctx;
}

JNIEXPORT void JNICALL
Java_io_most_shared_WhisperNative_nativeFree(JNIEnv *env, jclass cls, jlong handle) {
    (void) env;
    (void) cls;
    if (handle != 0) whisper_free((struct whisper_context *) (intptr_t) handle);
}

static jbyteArray transcribe(JNIEnv *env, jlong handle, jfloatArray samples, jstring lang, jint threads,
                             atomic_bool *preview_cancelled);

_Static_assert(sizeof(atomic_bool) <= sizeof(jint), "Preview cancellation state must fit in a Java Int-sized buffer");

static atomic_bool *preview_cancellation_state(JNIEnv *env, jobject buffer) {
    if ((*env)->GetDirectBufferCapacity(env, buffer) < (jlong) sizeof(atomic_bool)) return NULL;
    return (*env)->GetDirectBufferAddress(env, buffer);
}

JNIEXPORT void JNICALL
Java_io_most_shared_WhisperNative_nativeInitPreviewCancellation(JNIEnv *env, jclass cls, jobject buffer) {
    (void) cls;
    atomic_bool *state = preview_cancellation_state(env, buffer);
    if (state == NULL) {
        throw_runtime(env, "invalid speech preview cancellation state");
        return;
    }
    atomic_init(state, false);
}

JNIEXPORT void JNICALL
Java_io_most_shared_WhisperNative_nativeCancelPreview(JNIEnv *env, jclass cls, jobject buffer) {
    (void) cls;
    atomic_bool *state = preview_cancellation_state(env, buffer);
    if (state != NULL) atomic_store_explicit(state, true, memory_order_relaxed);
}

static bool preview_aborted(void *state) {
    return atomic_load_explicit((atomic_bool *) state, memory_order_relaxed);
}

// Transcribes 16 kHz mono float samples. lang is a Whisper language code, or "auto" to detect it.
// Returns "<detected language code>\n<text>" as UTF-8 bytes.
JNIEXPORT jbyteArray JNICALL
Java_io_most_shared_WhisperNative_nativeTranscribe(JNIEnv *env, jclass cls, jlong handle, jfloatArray samples,
                                                   jstring lang, jint threads) {
    (void) cls;
    return transcribe(env, handle, samples, lang, threads, NULL);
}

// The same for the voice panel's live transcript (apps.md "Transcription"): the encoder window is
// sized to the audio instead of a padded 30 seconds, the output is one segment, and there is no
// temperature fallback, so a pass over a few seconds of speech takes a fraction of a full one.
JNIEXPORT jbyteArray JNICALL
Java_io_most_shared_WhisperNative_nativeTranscribeLive(JNIEnv *env, jclass cls, jlong handle, jfloatArray samples,
                                                       jstring lang, jint threads, jobject buffer) {
    (void) cls;
    atomic_bool *state = preview_cancellation_state(env, buffer);
    if (state == NULL) {
        throw_runtime(env, "invalid speech preview cancellation state");
        return NULL;
    }
    return transcribe(env, handle, samples, lang, threads, state);
}

static jbyteArray transcribe(JNIEnv *env, jlong handle, jfloatArray samples, jstring lang, jint threads,
                             atomic_bool *preview_cancelled) {
    if (preview_cancelled != NULL && preview_aborted(preview_cancelled)) return NULL;
    struct whisper_context *ctx = (struct whisper_context *) (intptr_t) handle;
    if (ctx == NULL) {
        throw_runtime(env, "speech model not loaded");
        return NULL;
    }
    const char *language = (*env)->GetStringUTFChars(env, lang, NULL);
    if (language == NULL) return NULL;
    char language_copy[16];
    strncpy(language_copy, language, sizeof(language_copy) - 1);
    language_copy[sizeof(language_copy) - 1] = 0;
    (*env)->ReleaseStringUTFChars(env, lang, language);

    struct whisper_full_params params = whisper_full_default_params(WHISPER_SAMPLING_GREEDY);
    params.n_threads = threads > 0 ? threads : 4;
    params.translate = false;
    params.no_timestamps = true;
    params.print_special = false;
    params.print_progress = false;
    params.print_realtime = false;
    params.print_timestamps = false;
    params.language = language_copy;
    params.detect_language = false;
    params.suppress_blank = true;

    jsize n = (*env)->GetArrayLength(env, samples);
    if (preview_cancelled != NULL) {
        params.abort_callback = preview_aborted;
        params.abort_callback_user_data = preview_cancelled;
        // 50 encoder frames per second of audio, with a margin, never more than the model's window.
        int ctx_frames = (int) (n / 320) + 64;
        int full = whisper_model_n_audio_ctx(ctx);
        params.audio_ctx = ctx_frames < full ? ctx_frames : 0;
        params.single_segment = true;
        params.no_context = true;
        params.temperature_inc = 0.0f;
    }
    jfloat *pcm = (*env)->GetFloatArrayElements(env, samples, NULL);
    if (pcm == NULL) return NULL;
    int rc = whisper_full(ctx, params, pcm, n);
    (*env)->ReleaseFloatArrayElements(env, samples, pcm, JNI_ABORT);
    if (preview_cancelled != NULL && preview_aborted(preview_cancelled)) return NULL;
    if (rc != 0) {
        throw_runtime(env, "transcription failed");
        return NULL;
    }

    size_t cap = 1024, len = 0;
    char *text = malloc(cap);
    if (text == NULL) {
        throw_runtime(env, "out of memory");
        return NULL;
    }
    text[0] = 0;
    int segments = whisper_full_n_segments(ctx);
    for (int i = 0; i < segments; i++) {
        const char *seg = whisper_full_get_segment_text(ctx, i);
        size_t sl = strlen(seg);
        if (len + sl + 1 > cap) {
            while (len + sl + 1 > cap) cap *= 2;
            char *grown = realloc(text, cap);
            if (grown == NULL) {
                free(text);
                throw_runtime(env, "out of memory");
                return NULL;
            }
            text = grown;
        }
        memcpy(text + len, seg, sl + 1);
        len += sl;
    }
    const char *detected = whisper_lang_str(whisper_full_lang_id(ctx));
    if (detected == NULL) detected = "";

    // Returned as UTF-8 bytes, "<language>\n<text>": segment text can hold 4-byte UTF-8 or split
    // characters, which NewStringUTF's modified UTF-8 rejects.
    size_t dl = strlen(detected);
    jbyteArray out = (*env)->NewByteArray(env, (jsize) (dl + 1 + len));
    if (out != NULL) {
        jbyte nl = '\n';
        (*env)->SetByteArrayRegion(env, out, 0, (jsize) dl, (const jbyte *) detected);
        (*env)->SetByteArrayRegion(env, out, (jsize) dl, 1, &nl);
        (*env)->SetByteArrayRegion(env, out, (jsize) (dl + 1), (jsize) len, (const jbyte *) text);
    }
    free(text);
    return out;
}
