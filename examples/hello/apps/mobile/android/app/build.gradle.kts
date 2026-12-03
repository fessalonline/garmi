plugins {
    id("com.android.application")
    id("org.jetbrains.kotlin.android")
}

android {
    namespace = "dev.garmi.hello"
    compileSdk = 34
    defaultConfig {
        applicationId = "dev.garmi.hello"
        minSdk = 24
        targetSdk = 34
        versionCode = 1
        versionName = "0.1.0"
    }
    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }
    kotlinOptions { jvmTarget = "17" }
}

dependencies {
    // Built by `garmi mobile build --platform android` (gomobile bind of ../mobile).
    implementation(files("../../dist/mobile/android/garmi.aar"))
    implementation("androidx.appcompat:appcompat:1.7.0")
}
