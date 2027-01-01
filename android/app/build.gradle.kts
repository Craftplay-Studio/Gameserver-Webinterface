import java.util.Properties

plugins {
    id("com.android.application")
    id("org.jetbrains.kotlin.android")
    id("org.jetbrains.kotlin.plugin.compose")
}

// The version is the one of master and slave, from packaging/build-deb.sh.
val release = Regex("""VERSION="\$\{1:-([0-9.]+)\}"""").find(rootProject.file("../packaging/build-deb.sh").readText())!!.groupValues[1]
val parts = release.split(".").map { it.toInt() }

// Every version has to be signed with the same key, or phones refuse the
// update. The key is not part of this repository, see docs/android.md.
val signing = Properties().apply {
    val file = System.getenv("GSW_SIGNING")?.let { File(it) } ?: rootProject.file("signing.properties")
    if (file.exists()) file.inputStream().use { load(it) }
}

android {
    namespace = "studio.craftplay.gameserver"
    compileSdk = 36
    defaultConfig {
        applicationId = "studio.craftplay.gameserver"
        minSdk = 26
        targetSdk = 36
        versionCode = parts[0] * 1_000_000 + parts[1] * 1_000 + parts[2]
        versionName = release
    }
    signingConfigs {
        if (signing.containsKey("file")) create("own") {
            storeFile = File(signing.getProperty("file"))
            storePassword = signing.getProperty("password")
            keyAlias = signing.getProperty("alias")
            keyPassword = signing.getProperty("password")
        }
    }
    buildTypes {
        release {
            isMinifyEnabled = true
            isShrinkResources = true
            proguardFiles(getDefaultProguardFile("proguard-android-optimize.txt"))
            signingConfig = signingConfigs.findByName("own")
        }
    }
    buildFeatures {
        compose = true
        buildConfig = true
    }
    androidResources.localeFilters += "de"
    dependenciesInfo.includeInApk = false
    lint {
        // Newer libraries are a decision, not an error.
        disable += listOf("GradleDependency", "AndroidGradlePluginVersion", "NewerVersionAvailable", "OldTargetApi")
        warningsAsErrors = true
    }
    testOptions.unitTests.isIncludeAndroidResources = true
}

kotlin.jvmToolchain(21)

dependencies {
    implementation(platform("androidx.compose:compose-bom:2025.12.00"))
    implementation("androidx.compose.material3:material3")
    implementation("androidx.compose.ui:ui")
    implementation("androidx.activity:activity-compose:1.11.0")
    implementation("androidx.lifecycle:lifecycle-runtime-compose:2.9.4")
    implementation("androidx.lifecycle:lifecycle-viewmodel-compose:2.9.4")
    implementation("androidx.core:core-ktx:1.17.0")
    implementation("androidx.biometric:biometric:1.1.0")
    implementation("androidx.fragment:fragment-ktx:1.8.9")

    testImplementation("junit:junit:4.13.2")
    testImplementation("org.robolectric:robolectric:4.16.1")
    testImplementation("androidx.compose.ui:ui-test-junit4")
    debugImplementation("androidx.compose.ui:ui-test-manifest")
}
