pluginManagement {
    repositories {
        // KSP's plugin marker and implementation are published on Maven Central.
        mavenCentral()
        google()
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

rootProject.name = "GnssTracking"

include(":app")
