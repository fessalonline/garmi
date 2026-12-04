package mobile

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/cookiejar"
	"strings"
	"testing"

	"github.com/fessalonline/garmi/internal/testkit/assert"
	"github.com/fessalonline/garmi/internal/testkit/require"
)

type fakeHost struct {
	supported string
	calls     []string
	reply     map[string]string
	err       map[string]error
}

func (h *fakeHost) Supported() string { return h.supported }
func (h *fakeHost) Call(c, m, p string) (string, error) {
	h.calls = append(h.calls, c+"."+m+" "+p)
	if err := h.err[c]; err != nil {
		return "", err
	}
	return h.reply[c], nil
}

func TestPlatformIsDesktopOutsideMobileBuilds(t *testing.T) {
	assert.Equal(t, Desktop, Current())
}

func TestUnavailable(t *testing.T) {
	caps := Unavailable(Desktop, "desktop preview")
	_, err := caps.CurrentPosition(context.Background())
	require.ErrorIs(t, err, ErrCapabilityNotAvailable)
	assert.EqualError(t, err, "mobile: geolocation is not available on desktop: desktop preview")
	_, _, err = caps.SecureStorage().Get(context.Background(), "k")
	assert.ErrorIs(t, err, ErrCapabilityNotAvailable)
	assert.False(t, caps.Available(CapCamera))
}

func TestBridge(t *testing.T) {
	h := &fakeHost{supported: "geolocation, secureStorage,biometrics,battery",
		reply: map[string]string{CapGeolocation: `{"latitude":1.5,"longitude":2,"accuracy":3}`,
			CapSecureStorage: `{"value":"v","found":true}`, CapBiometrics: `{"ok":false}`},
		err: map[string]error{CapBattery: errors.New("unavailable: no battery API on this device")}}
	caps := NewBridge(h)
	ctx := context.Background()

	pos, err := caps.CurrentPosition(ctx)
	require.NoError(t, err)
	assert.Equal(t, 1.5, pos.Latitude)
	v, found, err := caps.SecureStorage().Get(ctx, "token")
	require.NoError(t, err)
	assert.True(t, found)
	assert.Equal(t, "v", v)
	assert.Contains(t, h.calls, `secureStorage.get {"key":"token"}`)
	assert.ErrorIs(t, caps.Authenticate(ctx, "pay"), ErrAuthenticationFailed)

	err = caps.Share(ctx, ShareRequest{Text: "x"})
	require.ErrorIs(t, err, ErrCapabilityNotAvailable, "not in Supported: never reaches the host")
	assert.Contains(t, err.Error(), "share is not available on desktop: the app shell does not implement it")
	_, err = caps.Battery(ctx)
	require.ErrorIs(t, err, ErrCapabilityNotAvailable)
	assert.Contains(t, err.Error(), "no battery API on this device")

	h.err = map[string]error{CapGeolocation: errors.New("permission denied")}
	_, err = caps.CurrentPosition(ctx)
	assert.EqualError(t, err, "mobile: geolocation.current: permission denied")
	assert.NotErrorIs(t, err, ErrCapabilityNotAvailable)
}

func TestServeRequiresToken(t *testing.T) {
	_, err := Serve(http.NotFoundHandler(), "short")
	require.Error(t, err)
	s, err := Serve(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "page "+r.URL.Path) }), "0123456789abcdef0123")
	require.NoError(t, err)
	defer s.Close()

	res, err := http.Get("http://" + s.Addr() + "/")
	require.NoError(t, err)
	res.Body.Close()
	assert.Equal(t, http.StatusForbidden, res.StatusCode)

	jar, _ := cookiejar.New(nil)
	c := &http.Client{Jar: jar}
	res, err = c.Get(s.URL)
	require.NoError(t, err)
	b, _ := io.ReadAll(res.Body)
	res.Body.Close()
	assert.Equal(t, "page /", string(b))
	res, err = c.Get("http://" + s.Addr() + "/about")
	require.NoError(t, err)
	b, _ = io.ReadAll(res.Body)
	res.Body.Close()
	assert.Equal(t, "page /about", string(b))
	assert.False(t, strings.Contains(res.Request.URL.String(), "garmi-token"))
}
