plugins {
    kotlin("jvm")
    kotlin("plugin.compose")
    id("org.jetbrains.compose")
}

kotlin { jvmToolchain(21) }

dependencies {
    implementation(project(":shared"))
    implementation(compose.desktop.currentOs)
    implementation(compose.material3)
    implementation("org.jetbrains.kotlinx:kotlinx-serialization-json:1.9.0")
    implementation("org.jetbrains.kotlinx:kotlinx-coroutines-swing:1.10.2")
    testImplementation(kotlin("test"))
}

val macPackageVersion = providers.environmentVariable("MUX_MACOS_VERSION").orElse("1.0.0")

compose.desktop {
    application {
        mainClass = "io.most.desktop.MainKt"
        jvmArgs += "-Dio.most.desktop.packageVersion=${macPackageVersion.get()}"
        nativeDistributions {
            packageName = "mux"
            packageVersion = macPackageVersion.get()
            macOS {
                bundleID = "io.most.desktop"
                iconFile.set(rootProject.projectDir.resolve("../brand/mux-macos.icns"))
            }
        }
    }
}
