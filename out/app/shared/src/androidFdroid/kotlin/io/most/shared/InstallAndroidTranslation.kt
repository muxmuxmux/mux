package io.most.shared

import android.content.Context

@Suppress("UNUSED_PARAMETER")
fun installAndroidTranslation(context: Context, renderNanoPrompt: (String, String, String) -> String) {
    LanguageTools.translation = OpusMtEngine(context)
}
