# mobile (mobile)

The mobile app uses Garmi's default mobile path: Go serves the web app's `.gox` pages
in-process, and a native WebView shell shows them. Only pages whose frontmatter lists `ios` or
`android` ship, and they are rendered with `layouts/mobile.gox`.

| Path | What |
|---|---|
| `app.go` | `New(caps, dev)`: the HTTP handler shared by devices and the desktop preview |
| `mobile/` | gomobile-bound entry point (`Start(host)`, `Stop()`) |
| `cmd/mobile/` | Desktop preview (no native capabilities) |
| `android/` | Kotlin WebView shell (Gradle) |
| `ios/` | SwiftUI WKWebView shell (XcodeGen spec) |

```sh
garmi mobile doctor                       # prerequisites
garmi mobile dev mobile                       # desktop preview with live reload on :8090
garmi mobile build --platform android mobile  # gomobile bind + Gradle → android/app/build/outputs/apk/debug
garmi mobile build --platform ios mobile      # gomobile bind + XcodeGen + xcodebuild (macOS)
garmi mobile run --platform android mobile    # build, install with adb, launch
```

Native capabilities go through `pkg/mobile.Capabilities`. The shells implement share, haptics,
battery, network and safe-area insets (iOS). The others report `ErrCapabilityNotAvailable` until
you implement them in `GarmiHost.kt` / `GarmiHost.swift` and list them in `supported()`.
