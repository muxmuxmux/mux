plugins {
    kotlin("multiplatform")
    kotlin("plugin.serialization")
    kotlin("plugin.compose")
    id("org.jetbrains.compose")
    id("com.android.library")
}

kotlin {
    androidTarget {
        compilerOptions {
            jvmTarget.set(org.jetbrains.kotlin.gradle.dsl.JvmTarget.JVM_17)
        }
    }

    sourceSets {
        commonMain.dependencies {
            api(compose.runtime)
            api(compose.foundation)
            api(compose.material3)
            api(compose.ui)
            api("org.jetbrains.kotlinx:kotlinx-serialization-json:1.9.0")
            api("org.jetbrains.kotlinx:kotlinx-coroutines-core:1.10.2")
        }
        commonTest.dependencies {
            implementation(kotlin("test"))
            implementation("org.jetbrains.kotlinx:kotlinx-coroutines-test:1.10.2")
        }
        androidMain.dependencies {
            implementation("androidx.activity:activity-compose:1.10.1")
            implementation("androidx.webkit:webkit:1.14.0")
            // Links open in Chrome Custom Tabs (links.md "Tap and long-press").
            implementation("androidx.browser:browser:1.10.0")
            // Email HTML sanitizer (email.md, Rendering).
            implementation("com.googlecode.owasp-java-html-sanitizer:owasp-java-html-sanitizer:20261110.1")
            // On-device translation and language ID (apps.md "On-device language tools").
            implementation("com.google.mlkit:translate:17.0.3")
            implementation("com.google.mlkit:language-id:17.0.6")
            // Gemini Nano through Android AICore, on the device, where the phone offers it.
            implementation("com.google.mlkit:genai-prompt:1.0.0-beta4")
            // OPUS-MT (Mongolian) on ONNX Runtime.
            implementation("com.microsoft.onnxruntime:onnxruntime-android:1.32.0")
            // Connect (views.md "Connect"): the back camera, ML Kit's bundled QR model (no download),
            // and ZXing's encoder for the codes the app draws.
            implementation("androidx.camera:camera-camera2:1.4.2")
            implementation("androidx.camera:camera-lifecycle:1.4.2")
            implementation("androidx.camera:camera-view:1.4.2")
            implementation("androidx.lifecycle:lifecycle-runtime-compose:2.9.4")
            implementation("com.google.mlkit:barcode-scanning:17.3.0")
            // Google Photos avatars (google-photos.md "Avatars"): the bundled face detection model,
            // detection only, to frame a crop.
            implementation("com.google.mlkit:face-detection:16.1.7")
            implementation("com.google.zxing:core:3.5.3")
        }
    }
}

// The git commit the About page shows (views.md "About"); empty outside a git checkout.
val gitCommit: String = runCatching {
    providers.exec {
        commandLine("git", "rev-parse", "--short=7", "HEAD")
        workingDir = rootProject.projectDir
        isIgnoreExitValue = true
    }.standardOutput.asText.get().trim()
}.getOrDefault("")

android {
    namespace = "io.most.shared"
    compileSdk = 36
    defaultConfig {
        minSdk = 29
        buildConfigField("String", "GIT_COMMIT", "\"$gitCommit\"")
    }
    buildFeatures {
        buildConfig = true
    }
    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }
    // The navigation tests run Compose's runtime headless; its tracing calls android.os.Trace.
    testOptions {
        unitTests.isReturnDefaultValues = true
    }
}
