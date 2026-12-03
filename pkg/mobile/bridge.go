package mobile

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// Host is implemented by the native shell and passed to the Go side at
// startup (through the gomobile-bound package the generator writes). Its
// signature uses only strings so `gomobile bind` can export it to Swift and
// Kotlin.
//
// Call performs capability.method with a JSON payload and returns a JSON
// result. A shell that does not implement a capability returns an error
// whose message starts with "unavailable" (optionally followed by ": reason").
// Supported reports the capabilities the shell implements (comma-separated).
type Host interface {
	Call(capability, method, payload string) (string, error)
	Supported() string
}

// unavailablePrefix marks Host errors for unimplemented capabilities.
const unavailablePrefix = "unavailable"

// NewBridge returns Capabilities backed by a native Host. Calls are
// synchronous on the Host side; ctx is checked before each call.
func NewBridge(h Host) Capabilities {
	b := &bridge{h: h, p: currentPlatform, supported: map[string]bool{}}
	for _, c := range strings.Split(h.Supported(), ",") {
		if c = strings.TrimSpace(c); c != "" {
			b.supported[c] = true
		}
	}
	return b
}

type bridge struct {
	h         Host
	p         Platform
	supported map[string]bool
}

func (b *bridge) Platform() Platform           { return b.p }
func (b *bridge) Available(cap string) bool    { return b.supported[cap] }
func (b *bridge) SecureStorage() SecureStorage { return bridgeStorage{b} }

// call invokes the host; in and out are JSON-encoded (out may be nil).
func (b *bridge) call(ctx context.Context, cap, method string, in, out any) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if !b.supported[cap] {
		return &CapabilityError{Capability: cap, Platform: b.p, Reason: "the app shell does not implement it"}
	}
	payload := "{}"
	if in != nil {
		p, err := json.Marshal(in)
		if err != nil {
			return err
		}
		payload = string(p)
	}
	res, err := b.h.Call(cap, method, payload)
	if err != nil {
		if msg := err.Error(); strings.HasPrefix(msg, unavailablePrefix) {
			return &CapabilityError{Capability: cap, Platform: b.p, Reason: strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(msg, unavailablePrefix), ":"))}
		}
		return fmt.Errorf("mobile: %s.%s: %w", cap, method, err)
	}
	if out == nil || res == "" {
		return nil
	}
	if err := json.Unmarshal([]byte(res), out); err != nil {
		return fmt.Errorf("mobile: %s.%s: bad result %q: %w", cap, method, res, err)
	}
	return nil
}

func (b *bridge) Share(ctx context.Context, r ShareRequest) error {
	return b.call(ctx, CapShare, "share", r, nil)
}

func (b *bridge) Authenticate(ctx context.Context, reason string) error {
	var res struct{ OK bool }
	if err := b.call(ctx, CapBiometrics, "authenticate", map[string]string{"reason": reason}, &res); err != nil {
		return err
	}
	if !res.OK {
		return ErrAuthenticationFailed
	}
	return nil
}

// ErrAuthenticationFailed is returned when the user fails or cancels
// biometric authentication.
var ErrAuthenticationFailed = errors.New("mobile: biometric authentication failed or was cancelled")

func (b *bridge) CurrentPosition(ctx context.Context) (Position, error) {
	var p Position
	err := b.call(ctx, CapGeolocation, "current", nil, &p)
	return p, err
}

func (b *bridge) Haptic(ctx context.Context, s HapticStyle) error {
	return b.call(ctx, CapHaptics, "impact", map[string]HapticStyle{"style": s}, nil)
}

func (b *bridge) CapturePhoto(ctx context.Context) ([]byte, error) {
	var res struct{ JPEG []byte } // base64 in JSON
	err := b.call(ctx, CapCamera, "capture", nil, &res)
	return res.JPEG, err
}

func (b *bridge) Notify(ctx context.Context, n Notification) error {
	return b.call(ctx, CapNotifications, "schedule", map[string]any{"id": n.ID, "title": n.Title, "body": n.Body,
		"afterMs": n.After.Milliseconds()}, nil)
}

func (b *bridge) Battery(ctx context.Context) (BatteryStatus, error) {
	var s BatteryStatus
	err := b.call(ctx, CapBattery, "status", nil, &s)
	return s, err
}

func (b *bridge) Network(ctx context.Context) (NetworkStatus, error) {
	var s NetworkStatus
	err := b.call(ctx, CapNetwork, "status", nil, &s)
	return s, err
}

func (b *bridge) SafeAreaInsets(ctx context.Context) (Insets, error) {
	var in Insets
	err := b.call(ctx, CapSafeAreaInsets, "insets", nil, &in)
	return in, err
}

type bridgeStorage struct{ b *bridge }

func (s bridgeStorage) Get(ctx context.Context, key string) (string, bool, error) {
	var res struct {
		Value string `json:"value"`
		Found bool   `json:"found"`
	}
	err := s.b.call(ctx, CapSecureStorage, "get", map[string]string{"key": key}, &res)
	return res.Value, res.Found, err
}

func (s bridgeStorage) Set(ctx context.Context, key, value string) error {
	return s.b.call(ctx, CapSecureStorage, "set", map[string]string{"key": key, "value": value}, nil)
}

func (s bridgeStorage) Delete(ctx context.Context, key string) error {
	return s.b.call(ctx, CapSecureStorage, "delete", map[string]string{"key": key}, nil)
}
