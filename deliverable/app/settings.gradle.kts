pluginManagement {
    repositories {
        google()
        mavenCentral()
        gradlePluginPortal()
    }
}
dependencyResolutionManagement {
    repositoriesMode.set(RepositoriesMode.FAIL_ON_PROJECT_REPOS)
    repositories {
        google()
        mavenCentral()
    }
}
rootProject.name = "most"
if (!providers.gradleProperty("muxDesktopOnly").isPresent) {
    include(":shared", ":android")
}
if (!providers.gradleProperty("muxFdroid").map(String::toBooleanStrict).getOrElse(false)) {
    include(":desktop")
}
