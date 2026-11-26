package io.most.app

import android.content.Context
import androidx.core.content.pm.PackageInfoCompat
import io.most.shared.BuildConfig
import io.most.shared.QaChecklist
import java.io.IOException

internal fun loadQaChecklist(context: Context): QaChecklist {
    val preferences = context.getSharedPreferences("most", Context.MODE_PRIVATE)
    val manifest = try {
        context.assets.open("most-qa.json").bufferedReader().use { it.readText() }
    } catch (_: IOException) {
        null
    }
    val info = context.packageManager.getPackageInfo(context.packageName, 0)
    val versionCode = PackageInfoCompat.getLongVersionCode(info)
    val versionName = info.versionName ?: versionCode.toString()
    val fallbackBuildId = "$versionCode:$versionName:${BuildConfig.GIT_COMMIT}"
    val progressKey = "qa_checklist_progress"
    return QaChecklist(manifest, fallbackBuildId, versionName, preferences.getString(progressKey, null)) {
        preferences.edit().putString(progressKey, it).apply()
    }
}
