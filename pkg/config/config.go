package config

import (
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// ErrMissing is wrapped by Reader errors for a required key that is not set.
var ErrMissing = errors.New("required setting is not set")

// ErrInvalid is wrapped by Reader errors for a value that does not parse.
var ErrInvalid = errors.New("invalid setting")

// Reader reads typed values from a Source under an optional key prefix and
// collects every problem, so that Err reports them all at once.
type Reader struct {
	src    Source
	prefix string
	errs   []error
}

// NewReader returns a Reader for src. A non-empty prefix is joined to every
// key with '_': NewReader(src, "PAYMENTS").String("BASE_URL", "") reads
// PAYMENTS_BASE_URL.
func NewReader(src Source, prefix string) *Reader {
	if src == nil {
		src = Map{}
	}
	return &Reader{src: src, prefix: strings.TrimSuffix(prefix, "_")}
}

// Key returns the full key read for key, with the prefix.
func (r *Reader) Key(key string) string {
	if r.prefix == "" {
		return key
	}
	return r.prefix + "_" + key
}

// Require records an ErrMissing error for each key that is not set or is
// empty. It returns r so it can be chained after NewReader.
func (r *Reader) Require(keys ...string) *Reader {
	for _, k := range keys {
		if v, ok := r.src.Lookup(r.Key(k)); !ok || v == "" {
			r.errs = append(r.errs, fmt.Errorf("%s: %w", r.Key(k), ErrMissing))
		}
	}
	return r
}

// Err returns every problem recorded so far, joined, or nil.
func (r *Reader) Err() error { return errors.Join(r.errs...) }

func (r *Reader) raw(key string) (string, bool) {
	v, ok := r.src.Lookup(r.Key(key))
	if !ok || v == "" {
		return "", false
	}
	return v, true
}

func (r *Reader) invalid(key, value, want string) {
	r.errs = append(r.errs, fmt.Errorf("%s: %w: %q is not a valid %s", r.Key(key), ErrInvalid, value, want))
}

// String returns the value of key, or def when it is unset or empty.
func (r *Reader) String(key, def string) string {
	if v, ok := r.raw(key); ok {
		return v
	}
	return def
}

// Int returns the value of key as an int, or def when it is unset.
func (r *Reader) Int(key string, def int) int {
	v, ok := r.raw(key)
	if !ok {
		return def
	}
	n, err := strconv.Atoi(strings.TrimSpace(v))
	if err != nil {
		r.invalid(key, v, "integer")
		return def
	}
	return n
}

// Bool returns the value of key as a bool (1, t, true, 0, f, false, any
// case), or def when it is unset.
func (r *Reader) Bool(key string, def bool) bool {
	v, ok := r.raw(key)
	if !ok {
		return def
	}
	b, err := strconv.ParseBool(strings.TrimSpace(v))
	if err != nil {
		r.invalid(key, v, "boolean")
		return def
	}
	return b
}

// Duration returns the value of key as a time.Duration ("10s", "1m30s"),
// or def when it is unset.
func (r *Reader) Duration(key string, def time.Duration) time.Duration {
	v, ok := r.raw(key)
	if !ok {
		return def
	}
	d, err := time.ParseDuration(strings.TrimSpace(v))
	if err != nil {
		r.invalid(key, v, "duration")
		return def
	}
	return d
}

// URL returns the value of key (or def when it is unset) as an absolute URL
// with a scheme and a host. It returns nil when both are empty or invalid.
func (r *Reader) URL(key, def string) *url.URL {
	v, ok := r.raw(key)
	if !ok {
		v = def
	}
	if v == "" {
		return nil
	}
	u, err := url.Parse(strings.TrimSpace(v))
	if err != nil || u.Scheme == "" || u.Host == "" {
		r.invalid(key, v, "absolute URL")
		return nil
	}
	return u
}

// Secret returns the value of key as a Secret, or def when it is unset.
func (r *Reader) Secret(key string, def Secret) Secret {
	if v, ok := r.raw(key); ok {
		return Secret(v)
	}
	return def
}
