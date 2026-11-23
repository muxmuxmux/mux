plugins {
    id("com.android.application")
    kotlin("android")
    kotlin("plugin.compose")
}

// libmost.so is built by ../../scripts/build-core-android.sh into deliverable/build/core-android.
val coreDir = rootProject.file("../build/core-android")

android {
    namespace = "io.most.app"
    compileSdk = 36

    defaultConfig {
        applicationId = "io.most.app"
        minSdk = 29
        targetSdk = 35
        versionCode = 1
        versionName = "0.1.0"
        ndk {
            abiFilters += "arm64-v8a"
        }
        externalNativeBuild {
            cmake {
                arguments += "-DMOST_CORE_DIR=${coreDir.absolutePath}"
                arguments += "-DMOST_THIRD_PARTY_DIR=${rootProject.file("../build/third_party").absolutePath}"
            }
        }
    }

    buildTypes {
        release {
            isMinifyEnabled = false
        }
    }

    externalNativeBuild {
        cmake {
            path = file("src/main/cpp/CMakeLists.txt")
            version = "3.22.1"
        }
    }
    ndkVersion = "27.1.12297006"

    sourceSets["main"].jniLibs.srcDirs(coreDir.resolve("jniLibs"))

    packaging {
        jniLibs {
            pickFirsts += "**/libmost.so"
        }
    }

    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }
    kotlin {
        compilerOptions {
            jvmTarget.set(org.jetbrains.kotlin.gradle.dsl.JvmTarget.JVM_17)
        }
    }
    buildFeatures {
        compose = true
    }
}

dependencies {
    implementation(project(":shared"))
    implementation("androidx.core:core-ktx:1.16.0")
    implementation("androidx.activity:activity-compose:1.10.1")
    implementation("org.jetbrains.kotlinx:kotlinx-serialization-json:1.9.0")
    implementation("org.jetbrains.kotlinx:kotlinx-coroutines-android:1.10.2")
}

tasks.register("checkCoreLibrary") {
    doFirst {
        val lib = coreDir.resolve("jniLibs/arm64-v8a/libmost.so")
        if (!lib.exists()) {
            throw GradleException("Missing $lib. Run deliverable/scripts/build-core-android.sh first.")
        }
    }
}
tasks.matching { it.name == "preBuild" }.configureEach { dependsOn("checkCoreLibrary") }
