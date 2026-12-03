package config

import "log/slog"

const redacted = "***"

// Secret is a setting that must not be printed. fmt, %#v and log/slog all
// show "***"; call Reveal to get the value.
type Secret string

// String implements fmt.Stringer and prints "***".
func (Secret) String() string { return redacted }

// GoString implements fmt.GoStringer and prints "***".
func (Secret) GoString() string { return redacted }

// LogValue implements slog.LogValuer and logs "***".
func (Secret) LogValue() slog.Value { return slog.StringValue(redacted) }

// MarshalText implements encoding.TextMarshaler and writes "***", so a
// Config encoded as JSON for diagnostics stays redacted.
func (Secret) MarshalText() ([]byte, error) { return []byte(redacted), nil }

// Reveal returns the secret value.
func (s Secret) Reveal() string { return string(s) }

// IsZero reports whether the secret is empty.
func (s Secret) IsZero() bool { return s == "" }
