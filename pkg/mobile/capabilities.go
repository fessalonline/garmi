// Package mobile is Garmi's mobile runtime: the same modules and .gox pages
// that serve the web app run inside a native WebView shell (iOS: WKWebView,
// Android: android.webkit.WebView). The Go side serves pages in-process on a
// loopback address (Serve); the shell loads that URL and implements Host,
// the bridge through which Go reaches native APIs (Capabilities).
//
// The platform is chosen at compile time: ios.go and android.go carry the
// `ios` and `android` build tags (GOOS=ios / GOOS=android, as set by
// `gomobile bind`); any other GOOS is Desktop, used for desktop
// previews (`garmi mobile dev`), where no capability is available.
package mobile

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// Platform is the mobile platform the code was compiled for.
type Platform string

// Platforms.
const (
	IOS     Platform = "ios"
	Android Platform = "android"
	// Desktop is any non-mobile GOOS (desktop preview, tests).
	Desktop Platform = "desktop"
)

// Current is the platform this binary was compiled for.
func Current() Platform { return currentPlatform }

// Capability names, as used in errors and on the Host bridge.
const (
	CapShare          = "share"
	CapSecureStorage  = "secureStorage"
	CapBiometrics     = "biometrics"
	CapGeolocation    = "geolocation"
	CapHaptics        = "haptics"
	CapCamera         = "camera"
	CapNotifications  = "notifications"
	CapBattery        = "battery"
	CapNetwork        = "network"
	CapSafeAreaInsets = "safeAreaInsets"
)

// AllCapabilities lists every capability.
var AllCapabilities = []string{CapShare, CapSecureStorage, CapBiometrics, CapGeolocation, CapHaptics,
	CapCamera, CapNotifications, CapBattery, CapNetwork, CapSafeAreaInsets}

// ErrCapabilityNotAvailable is matched (errors.Is) by every error for a
// capability the platform or its shell does not provide.
var ErrCapabilityNotAvailable = errors.New("capability not available")

// CapabilityError names the capability and the platform.
type CapabilityError struct {
	Capability string
	Platform   Platform
	Reason     string
}

func (e *CapabilityError) Error() string {
	msg := fmt.Sprintf("mobile: %s is not available on %s", e.Capability, e.Platform)
	if e.Reason != "" {
		msg += ": " + e.Reason
	}
	return msg
}

// Is makes errors.Is(err, ErrCapabilityNotAvailable) true.
func (e *CapabilityError) Is(target error) bool { return target == ErrCapabilityNotAvailable }

// ShareRequest is content for the system share sheet.
type ShareRequest struct {
	Title string `json:"title,omitempty"`
	Text  string `json:"text,omitempty"`
	URL   string `json:"url,omitempty"`
}

// Position is a geolocation fix.
type Position struct {
	Latitude  float64   `json:"latitude"`
	Longitude float64   `json:"longitude"`
	Accuracy  float64   `json:"accuracy"` // meters
	Timestamp time.Time `json:"timestamp"`
}

// HapticStyle is the strength of a haptic impact.
type HapticStyle string

// Haptic styles.
const (
	HapticLight   HapticStyle = "light"
	HapticMedium  HapticStyle = "medium"
	HapticHeavy   HapticStyle = "heavy"
	HapticSuccess HapticStyle = "success"
	HapticError   HapticStyle = "error"
)

// Notification is a local notification.
type Notification struct {
	ID    string        `json:"id"`
	Title string        `json:"title"`
	Body  string        `json:"body"`
	After time.Duration `json:"after"` // delay; 0 shows it now
}

// BatteryStatus is the device battery state.
type BatteryStatus struct {
	Level    float64 `json:"level"` // 0..1
	Charging bool    `json:"charging"`
}

// NetworkStatus is the device connectivity.
type NetworkStatus struct {
	Connected bool   `json:"connected"`
	Type      string `json:"type"` // wifi | cellular | ethernet | none | unknown
	Metered   bool   `json:"metered"`
}

// Insets are safe-area insets in CSS pixels.
type Insets struct {
	Top    float64 `json:"top"`
	Right  float64 `json:"right"`
	Bottom float64 `json:"bottom"`
	Left   float64 `json:"left"`
}

// SecureStorage is the platform keychain (iOS Keychain, Android Keystore-
// backed EncryptedSharedPreferences).
type SecureStorage interface {
	Get(ctx context.Context, key string) (value string, found bool, err error)
	Set(ctx context.Context, key, value string) error
	Delete(ctx context.Context, key string) error
}

// Capabilities is the cross-platform native API. Every method returns an
// error matching ErrCapabilityNotAvailable when the platform or the shell
// does not provide the capability.
type Capabilities interface {
	Platform() Platform
	// Available reports whether a capability is provided (see AllCapabilities).
	Available(capability string) bool
	Share(ctx context.Context, r ShareRequest) error
	SecureStorage() SecureStorage
	// Authenticate prompts for Face ID / Touch ID / BiometricPrompt.
	Authenticate(ctx context.Context, reason string) error
	CurrentPosition(ctx context.Context) (Position, error)
	Haptic(ctx context.Context, style HapticStyle) error
	// CapturePhoto opens the camera and returns a JPEG.
	CapturePhoto(ctx context.Context) ([]byte, error)
	Notify(ctx context.Context, n Notification) error
	Battery(ctx context.Context) (BatteryStatus, error)
	Network(ctx context.Context) (NetworkStatus, error)
	SafeAreaInsets(ctx context.Context) (Insets, error)
}

// Unavailable returns Capabilities for which every capability is missing,
// e.g. desktop previews.
func Unavailable(p Platform, reason string) Capabilities { return unavailable{p: p, reason: reason} }

type unavailable struct {
	p      Platform
	reason string
}

func (u unavailable) err(c string) error {
	return &CapabilityError{Capability: c, Platform: u.p, Reason: u.reason}
}

func (u unavailable) Platform() Platform                         { return u.p }
func (u unavailable) Available(string) bool                      { return false }
func (u unavailable) Share(context.Context, ShareRequest) error  { return u.err(CapShare) }
func (u unavailable) SecureStorage() SecureStorage               { return unavailableStorage{u} }
func (u unavailable) Authenticate(context.Context, string) error { return u.err(CapBiometrics) }
func (u unavailable) CurrentPosition(context.Context) (Position, error) {
	return Position{}, u.err(CapGeolocation)
}
func (u unavailable) Haptic(context.Context, HapticStyle) error { return u.err(CapHaptics) }
func (u unavailable) CapturePhoto(context.Context) ([]byte, error) {
	return nil, u.err(CapCamera)
}
func (u unavailable) Notify(context.Context, Notification) error { return u.err(CapNotifications) }
func (u unavailable) Battery(context.Context) (BatteryStatus, error) {
	return BatteryStatus{}, u.err(CapBattery)
}
func (u unavailable) Network(context.Context) (NetworkStatus, error) {
	return NetworkStatus{}, u.err(CapNetwork)
}
func (u unavailable) SafeAreaInsets(context.Context) (Insets, error) {
	return Insets{}, u.err(CapSafeAreaInsets)
}

type unavailableStorage struct{ u unavailable }

func (s unavailableStorage) Get(context.Context, string) (string, bool, error) {
	return "", false, s.u.err(CapSecureStorage)
}
func (s unavailableStorage) Set(context.Context, string, string) error {
	return s.u.err(CapSecureStorage)
}
func (s unavailableStorage) Delete(context.Context, string) error { return s.u.err(CapSecureStorage) }
