---
name: garmi-mobile-capabilities
description: Use device capabilities (share, secure storage, biometrics, geolocation, haptics, camera, notifications, battery, network, safe-area insets) from Go through pkg/mobile, and extend the native host bridge. Use when a mobile feature needs a native API.
---

# Device capabilities (`pkg/mobile`)

```go
import gmobile "github.com/fessalonline/garmi/pkg/mobile"

func NewShareService(caps gmobile.Capabilities) *ShareService { … } // constructor injection

if err := s.caps.Share(ctx, gmobile.ShareRequest{Text: "Hi", URL: u}); errors.Is(err, gmobile.ErrCapabilityNotAvailable) {
	// degrade: show a copy-link button instead
}
```

- `gmobile.Capabilities` is an interface: inject it into constructors. On devices it is
  `gmobile.NewBridge(host)` (the native shell's `Host`), in the desktop preview and tests
  `gmobile.Unavailable(platform, reason)` or a fake.
- Check `caps.Available(gmobile.CapHaptics)` before optional UI; every method returns an
  error wrapping `ErrCapabilityNotAvailable` (a `*CapabilityError` naming the capability and
  platform) when the device or shell lacks it. Never panic or fake a result.
- Pages can ask `GET /_garmi/capabilities` (JSON) to adapt their markup.
- Platform-only Go code goes in files with `//go:build ios` or `//go:build android`;
  `gmobile.Current()` reports the compile target (`desktop` elsewhere).
- New capability: add the constant and method in `pkg/mobile/capabilities.go`, the JSON call
  in `bridge.go`, then implement `call(capability, method, payload)` in the shells
  (`android/.../GarmiHost.kt`, `ios/Sources/GarmiHost.swift`). Unsupported calls must answer
  an error starting with `unavailable` so Go maps it to `CapabilityError`.
