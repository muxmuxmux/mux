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
include(":shared")
if (!providers.gradleProperty("muxDesktopOnly").isPresent) include(":android")
if (!providers.gradleProperty("muxFdroid").map(String::toBooleanStrict).getOrElse(false)) {
    include(":desktop")
}
