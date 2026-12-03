---
name: garmi-mobile-build
description: Build, run and troubleshoot Garmi iOS and Android apps (garmi mobile doctor|build|run|dev, gomobile, Xcode, XcodeGen, Android SDK, NDK r26+, JDK 11+, Gradle). Use when a mobile build fails or a toolchain is missing.
---

# Building mobile apps

1. `garmi mobile doctor [--platform ios|android]` — gomobile/gobind, Xcode 15+ and XcodeGen
   (macOS), signing identities (advisory), ANDROID_HOME, ANDROID_NDK_HOME (r26+), JDK 11+.
2. `garmi mobile build --platform android [project]` — `gomobile bind` →
   `dist/mobile/android/garmi.aar`, then Gradle `assembleDebug` →
   `android/app/build/outputs/apk/debug/app-debug.apk`.
3. `garmi mobile build --platform ios [project]` — `gomobile bind` →
   `dist/mobile/ios/Garmi.xcframework`, `xcodegen generate`, `xcodebuild` for the simulator
   (unsigned).
4. `garmi mobile run --platform android|ios [project]` — build, then `adb install -r` + `am
   start`, or `xcrun simctl install/launch booted`. `--no-build` reuses the last build.

Rules:

- `gomobile bind` requires `golang.org/x/mobile` in the bound module: once per mobile app or
  library run `go get -tool golang.org/x/mobile/cmd/gobind` in its directory. Without it
  `mobile-build` fails with `ErrGomobileModuleMissing` before invoking gomobile.
- The `mobile-build` executor checks every prerequisite before invoking a toolchain and
  fails with one list of actionable errors (`ErrXcodeNotAvailable`,
  `ErrAndroidNDKNotAvailable`, …). Report that list to the user; never fake build output or
  skip a check. iOS builds need macOS.
- `ios` and `android` tasks are not cached (`cache: false`): toolchains write outside the
  project. Go code is still verified with `garmi run build`, `garmi run test` and
  `GOOS=android GOARCH=arm64 go vet ./...`.
- Release signing is out of scope for the generated shells: configure it in Xcode / Gradle.
