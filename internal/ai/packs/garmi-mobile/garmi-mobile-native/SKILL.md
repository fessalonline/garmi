---
name: garmi-mobile-native
description: Choose and scaffold non-WebView mobile options - gomobile bind libraries for SwiftUI/Compose (garmi g mobile-lib), experimental GOX native UI (.goxui, garmi g mobile-native) and Flutter FFI bridges (garmi g interop-flutter). Use when the WebView app is not the right fit.
---

# Native mobile options

The WebView app (`garmi g mobile-app`) is the default. Pick another path only for a reason:

| Need | Generator | Status |
|---|---|---|
| Existing SwiftUI/Compose app calls Go logic | `garmi g mobile-lib <name>` | supported (gomobile bind) |
| Fully native widgets described in Go | `garmi g mobile-native <name>` | EXPERIMENTAL |
| Existing Flutter app calls Go | `garmi g interop-flutter <name>` | supported (dart:ffi) |

- **mobile-lib**: export only gomobile-compatible types (ints, floats, bool, string,
  []byte, error, structs/interfaces of those); pass anything richer as JSON strings.
  `garmi mobile build --platform ios|android <lib>` produces an xcframework / AAR.
- **mobile-native**: `.goxui` files (never `.gox`) under `ui/`, state in Go. They are
  compiled by an external `goxui` compiler that Garmi does not bundle; without it builds
  fail with `ErrGOXNotAvailable`. Say so; don't emulate it.
- **interop-flutter**: Go `Call(method, jsonPayload) string` exported from a C shared
  library (`garmi run ffi <lib>`, needs cgo) plus `flutter/lib/<pkg>_bridge.dart`. Synurang
  and Bridra bridges are not scaffolded; their APIs are not pinned by Garmi, but they can wrap
  the same method + JSON message shape.
