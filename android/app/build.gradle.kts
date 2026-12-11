plugins {
    id("com.android.application")
    id("org.jetbrains.kotlin.android")
    id("com.google.devtools.ksp")
}

android {
    namespace = "org.gnss.tracking"
    compileSdk = 35
    ndkVersion = "28.2.13676358"
    buildFeatures { buildConfig = true }
    packaging { jniLibs { useLegacyPackaging = false } }
    defaultConfig {
        applicationId = "org.gnss.tracking"
        minSdk = 26
        targetSdk = 35
        versionCode = 3
        versionName = "1.1.1"
        val revision = runCatching {
            providers.exec {
                workingDir(rootDir.parentFile)
                commandLine("git", "rev-parse", "HEAD")
                isIgnoreExitValue = true
            }.standardOutput.asText.get().trim()
        }.getOrNull()?.takeIf { it.matches(Regex("[0-9a-f]{40}")) } ?: "unknown"
        buildConfigField("String", "SOURCE_REVISION", "\"$revision\"")
    }
    // Permanent field signing key (CI secrets) so builds install over each other as updates.
    val fieldKeystore = System.getenv("GNSS_KEYSTORE_FILE")?.let(::file)?.takeIf { it.isFile }
    if (fieldKeystore != null) {
        signingConfigs.create("field") {
            storeFile = fieldKeystore
            storePassword = System.getenv("GNSS_KEYSTORE_PASSWORD")
            keyAlias = System.getenv("GNSS_KEY_ALIAS")
            keyPassword = System.getenv("GNSS_KEY_PASSWORD")
        }
        buildTypes.getByName("debug").signingConfig = signingConfigs.getByName("field")
    }
    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }
    kotlinOptions { jvmTarget = "17" }
    sourceSets["test"].resources.apply {
        srcDir("../../protocol/fixtures")
        srcDir("schemas")
        exclude("**/*.md")
    }
    testOptions { unitTests.isIncludeAndroidResources = true }
    lint { abortOnError = true }
}

ksp { arg("room.schemaLocation", "$projectDir/schemas") }

dependencies {
    implementation("androidx.room:room-runtime:2.7.1")
    implementation("androidx.room:room-ktx:2.7.1")
    ksp("androidx.room:room-compiler:2.7.1")
    implementation("org.jetbrains.kotlinx:kotlinx-coroutines-android:1.10.2")
    implementation("com.google.code.gson:gson:2.12.1")
    implementation("com.squareup.okhttp3:okhttp:4.12.0")
    testImplementation("junit:junit:4.13.2")
    testImplementation("org.robolectric:robolectric:4.14.1")
    testImplementation("androidx.test:core:1.6.1")
}

// Robolectric 4.14's API 35 native loader shares a fonts ZIP filesystem across
// sandboxes. Isolate classes to prevent native initialization in one SDK/shadow
// configuration from contaminating another; retain every API-boundary assertion.
tasks.withType<org.gradle.api.tasks.testing.Test>().configureEach { forkEvery = 1 }

val pairingRoot = rootDir.parentFile
val pairingScript = File(rootDir, "tools/build-pairing.sh")
val pairingAndroid = layout.buildDirectory.dir("generated/pairing/android")
val pairingHost = layout.buildDirectory.dir("generated/pairing/host")
fun registerPairingBuild(name: String, platform: String, output: Provider<Directory>) =
    tasks.register<Exec>(name) {
        inputs.files(pairingScript, File(pairingRoot, "command/go.mod"), File(pairingRoot, "command/go.sum"))
        inputs.dir(File(pairingRoot, "command/internal/pairing"))
        inputs.dir(File(pairingRoot, "command/cmd/pairing-jni"))
        outputs.dir(output)
        commandLine("bash", pairingScript, platform, output.get().asFile)
    }

val buildAndroidPairing = registerPairingBuild("buildAndroidPairing", "android", pairingAndroid)
android.sourceSets["main"].jniLibs.srcDir(pairingAndroid)
tasks.matching { it.name.endsWith("JniLibFolders") }.configureEach { dependsOn(buildAndroidPairing) }

val os = System.getProperty("os.name").lowercase()
if (os.contains("linux") || os.contains("mac")) {
    val buildHostPairing = registerPairingBuild("buildHostPairing", "host", pairingHost)
    val libraryName = if (os.contains("mac")) "libgnss_pairing.dylib" else "libgnss_pairing.so"
    tasks.withType<org.gradle.api.tasks.testing.Test>().configureEach {
        dependsOn(buildHostPairing)
        systemProperty("gnss.pairing.test.library", pairingHost.get().file(libraryName).asFile.absolutePath)
    }
}
