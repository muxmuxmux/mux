#import <jni.h>
#import <stdbool.h>
#import <stdlib.h>

extern bool mux_window_notifications_prepare(void);
extern char *mux_window_notifications_settings(void);
extern bool mux_window_notifications_request(void);
extern void mux_window_notifications_submit(const char *encoded, const char *socketPath);

JNIEXPORT jboolean JNICALL Java_io_most_shared_MacNotificationWindow_install(JNIEnv *env, jclass cls) {
    return mux_window_notifications_prepare() ? JNI_TRUE : JNI_FALSE;
}

JNIEXPORT jstring JNICALL Java_io_most_shared_MacNotificationWindow_readSettings(JNIEnv *env, jclass cls) {
    char *settings = mux_window_notifications_settings();
    if (!settings) return NULL;
    jstring result = (*env)->NewStringUTF(env, settings);
    free(settings);
    return result;
}

JNIEXPORT jboolean JNICALL Java_io_most_shared_MacNotificationWindow_requestAuthorization(JNIEnv *env, jclass cls) {
    return mux_window_notifications_request() ? JNI_TRUE : JNI_FALSE;
}

JNIEXPORT void JNICALL Java_io_most_shared_MacNotificationWindow_submit(JNIEnv *env, jclass cls, jstring request, jstring socketPath) {
    const char *encoded = (*env)->GetStringUTFChars(env, request, NULL);
    if (!encoded) return;
    const char *path = (*env)->GetStringUTFChars(env, socketPath, NULL);
    if (path) {
        mux_window_notifications_submit(encoded, path);
        (*env)->ReleaseStringUTFChars(env, socketPath, path);
    }
    (*env)->ReleaseStringUTFChars(env, request, encoded);
}
