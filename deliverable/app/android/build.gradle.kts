plugins {
    id("com.android.application")
    kotlin("android")
    kotlin("plugin.serialization")
    kotlin("plugin.compose")
    id("com.mikepenz.aboutlibraries.plugin")
}

// Keep the two opt-in metadata entry points in Kotlin source and remove their stock class files.
val steamUpstream by configurations.creating {
    isCanBeConsumed = false
    isTransitive = false
}
val steamLibrary by tasks.registering(Jar::class) {
    archiveFileName.set("javasteam-1.8.0-most.jar")
    from({ zipTree(steamUpstream.singleFile) }) {
        exclude("META-INF/MANIFEST.MF")
        exclude("in/dragonbra/javasteam/steam/authentication/AuthSessionDetails*.class")
        exclude("in/dragonbra/javasteam/steam/handlers/steamuser/SteamUser*.class")
    }
}

// libmost.so is built by ../../scripts/build-core-android.sh into deliverable/build/core-android.
val fdroid = providers.gradleProperty("muxFdroid").map(String::toBooleanStrict).getOrElse(false)
val play = providers.gradleProperty("muxPlay").map(String::toBooleanStrict).getOrElse(false)
require(!play || !fdroid) { "muxPlay and muxFdroid are mutually exclusive" }
val coordinatedVersionCode = providers.gradleProperty("muxReleaseVersionCode").orNull
val playVersionCode = if (play) providers.gradleProperty("muxPlayVersionCode").orNull else null
require(coordinatedVersionCode == null || playVersionCode == null || coordinatedVersionCode == playVersionCode) {
    "The Play and coordinated release version codes must agree"
}
val releaseVersionCode = (coordinatedVersionCode ?: playVersionCode ?: if (play) "" else "1")
    .toIntOrNull()?.takeIf { it in 1..2_100_000_000 } ?: error("Set the approved Android version code")
val releaseVersionName = providers.gradleProperty("muxReleaseVersionName").getOrElse("0.1.0")
require(releaseVersionName.matches(Regex("[0-9]+\\.[0-9]+\\.[0-9]+"))) { "Use an Android release version such as 1.0.0" }
val coreDir = rootProject.file(if (fdroid) "../build/core-android-fdroid" else "../build/core-android")
if (fdroid) layout.buildDirectory.set(layout.projectDirectory.dir("build/fdroid"))
if (play) layout.buildDirectory.set(layout.projectDirectory.dir("build/play"))

android {
    namespace = "io.most.app"
    compileSdk = 36

    defaultConfig {
        applicationId = if (play) "app.getmux" else "io.most.app"
        testInstrumentationRunner = providers.gradleProperty("muxTestInstrumentationRunner")
            .getOrElse("io.most.app.ProviderArchiveInstrumentation")
        minSdk = 29
        targetSdk = if (play) 36 else 35
        versionCode = releaseVersionCode
        versionName = releaseVersionName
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
        // The Baseline Profile generator's target: the release build as a separate package
        // (io.most.app.benchmark) with its own data, signed with the debug key, so it never
        // replaces or reads the installed app.
        create("benchmark") {
            initWith(getByName("release"))
            applicationIdSuffix = ".benchmark"
            signingConfig = signingConfigs.getByName("debug")
            matchingFallbacks += listOf("release")
            isDebuggable = false
            isProfileable = true
        }
    }

    externalNativeBuild {
        cmake {
            path = file("src/main/cpp/CMakeLists.txt")
            version = "3.22.1"
            if (fdroid) buildStagingDirectory = layout.projectDirectory.dir(".cxx/fdroid").asFile
            if (play) buildStagingDirectory = layout.projectDirectory.dir(".cxx/play").asFile
        }
    }
    ndkVersion = "27.1.12297006"

    sourceSets["main"].jniLibs.srcDirs(coreDir.resolve("jniLibs"))
    if (play) sourceSets["release"].manifest.srcFile("src/play/AndroidManifest.xml")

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
    steamUpstream("in.dragonbra:javasteam:1.8.0")
    implementation(files(steamLibrary))
    implementation("com.google.protobuf:protobuf-java:4.31.1")
    implementation("com.google.zxing:core:3.5.3")
    implementation("com.squareup.okhttp3:okhttp:5.3.2")
    implementation("com.squareup.okhttp3:okhttp-coroutines:5.3.2")
    implementation("io.ktor:ktor-client-core:3.3.3")
    implementation("io.ktor:ktor-client-cio:3.3.3")
    implementation("io.ktor:ktor-client-websockets:3.3.3")
    implementation("org.apache.commons:commons-lang3:3.20.0")
    implementation("androidx.core:core-ktx:1.16.0")
    implementation("androidx.activity:activity-compose:1.10.1")
    // Installs src/main/baseline-prof.txt on sideloaded installs too (the Baseline Profile).
    implementation("androidx.profileinstaller:profileinstaller:1.4.1")
    implementation("org.jetbrains.kotlinx:kotlinx-serialization-json:1.9.0")
    implementation("org.jetbrains.kotlinx:kotlinx-coroutines-android:1.10.2")
    testImplementation("junit:junit:4.13.2")
}

tasks.register("checkCoreLibrary") {
    doFirst {
        val lib = coreDir.resolve("jniLibs/arm64-v8a/libmost.so")
        if (!lib.exists()) {
            throw GradleException("Missing $lib. Run deliverable/scripts/build-core-android.sh${if (fdroid) " fdroid" else ""} first.")
        }
    }
}
tasks.matching { it.name == "preBuild" }.configureEach { dependsOn("checkCoreLibrary") }

// The open-source licences screen (views.md "About"). AboutLibraries reads the Maven metadata of the
// release runtime classpath (offline: no GitHub or SPDX lookups); gen-licenses.py merges it with the
// Go modules linked into libmost.so and the native, data and model entries of deliverable/licenses,
// into one gzipped JSON that ships as a Java resource of the APK.
aboutLibraries {
    offlineMode = true
    collect {
        fetchRemoteLicense = false
        fetchRemoteFunding = false
        includePlatform = false
        filterVariants.add("release")
    }
    export {
        outputFile = layout.buildDirectory.file("generated/aboutlibraries/android.json")
        variant = "release"
        prettyPrint = false
        excludeFields.addAll("developers", "funding", "description", "organization")
    }
}

val licensesDir = layout.buildDirectory.dir("generated/licenses")
val deliverableDir = rootProject.file("..")
val generateLicenses = tasks.register<Exec>("generateLicenses") {
    dependsOn("exportLibraryDefinitions")
    val androidJson = layout.buildDirectory.file("generated/aboutlibraries/android.json")
    inputs.file(androidJson)
    inputs.property("fdroid", fdroid)
    inputs.files(
        deliverableDir.resolve("core/go.mod"), deliverableDir.resolve("core/go.sum"),
        deliverableDir.resolve("deps.lock"), deliverableDir.resolve("scripts/gen-licenses.py"),
        deliverableDir.resolve("NOTICE"), deliverableDir.resolve("LICENSE"),
    )
    inputs.dir(deliverableDir.resolve("licenses"))
    outputs.dir(licensesDir)
    commandLine(
        "python3", deliverableDir.resolve("scripts/gen-licenses.py").absolutePath,
        "--android", androidJson.get().asFile.absolutePath,
        "--out", licensesDir.get().file("most-licenses.json.gz").asFile.absolutePath,
    )
    if (fdroid) args("--fdroid") else args("--notice", deliverableDir.resolve("NOTICE").absolutePath)
}
android.sourceSets["main"].resources.srcDir(licensesDir)
tasks.matching { it.name == "preBuild" }.configureEach { dependsOn(generateLicenses) }
