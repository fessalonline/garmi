package executors

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/fessalonline/garmi/internal/testkit/assert"
	"github.com/fessalonline/garmi/internal/testkit/require"
)

// fakeEnv builds a MobileEnv from a file map, PATH entries and command outputs.
func fakeEnv(goos string, env map[string]string, onPath []string, outputs map[string]string, files fstest.MapFS) MobileEnv {
	return MobileEnv{
		GOOS:   goos,
		Getenv: func(k string) string { return env[k] },
		LookPath: func(n string) (string, error) {
			for _, p := range onPath {
				if p == n {
					return "/usr/bin/" + n, nil
				}
			}
			return "", exec.ErrNotFound
		},
		Output: func(_ context.Context, name string, args ...string) (string, error) {
			if o, ok := outputs[name]; ok {
				return o, nil
			}
			return "", errors.New("not found")
		},
		ReadFile: func(p string) ([]byte, error) { return fs.ReadFile(files, strings.TrimPrefix(p, "/")) },
		ReadDir:  func(p string) ([]os.DirEntry, error) { return fs.ReadDir(files, strings.TrimPrefix(p, "/")) },
	}
}

func TestMobileChecksMissing(t *testing.T) {
	env := fakeEnv("linux", nil, nil, nil, fstest.MapFS{})
	byName := map[string]MobileCheck{}
	for _, c := range env.Checks(context.Background(), "") {
		byName[c.Name] = c
	}
	assert.ErrorIs(t, byName["gomobile"].Err, ErrGomobileNotInstalled)
	assert.ErrorIs(t, byName["Xcode"].Err, ErrXcodeNotAvailable)
	assert.Contains(t, byName["Xcode"].Err.Error(), "this machine runs linux")
	assert.ErrorIs(t, byName["XcodeGen"].Err, ErrXcodeGenNotInstalled)
	assert.NoError(t, byName["iOS signing identities"].Err)
	assert.ErrorIs(t, byName["Android SDK (ANDROID_HOME)"].Err, ErrAndroidSDKNotAvailable)
	assert.ErrorIs(t, byName["Android NDK (ANDROID_NDK_HOME)"].Err, ErrAndroidNDKNotAvailable)
	assert.ErrorIs(t, byName["JDK"].Err, ErrJDKNotAvailable)
}

func TestMobileChecksAvailable(t *testing.T) {
	files := fstest.MapFS{
		"sdk/platforms/android-34/x":              {},
		"sdk/ndk/25.2.9519653/source.properties":  {Data: []byte("Pkg.Revision = 25.2.9519653\n")},
		"sdk/ndk/26.3.11579264/source.properties": {Data: []byte("Pkg.Desc = Android NDK\nPkg.Revision = 26.3.11579264\n")},
	}
	env := fakeEnv("darwin", map[string]string{"ANDROID_HOME": "/sdk"},
		[]string{"gomobile", "gobind", "xcodebuild", "xcodegen", "java"},
		map[string]string{"xcodebuild": "Xcode 16.2\nBuild version 16C5032a", "java": `openjdk version "17.0.10" 2024-01-16`,
			"security": "  1) ABC \"Apple Development: x\"\n     1 valid identities found"}, files)
	for _, c := range env.Checks(context.Background(), "") {
		assert.NoError(t, c.Err, c.Name)
	}
	ndk := env.AndroidNDK("/sdk")
	assert.Equal(t, "26.3.11579264", ndk.Version, "newest NDK is chosen")
	assert.Equal(t, "16.2", env.Xcode(context.Background()).Version)

	old := fakeEnv("linux", map[string]string{"ANDROID_NDK_HOME": "/sdk/ndk/25.2.9519653"}, []string{"java"},
		map[string]string{"java": `java version "1.8.0_392"`}, files)
	assert.ErrorContains(t, old.AndroidNDK("").Err, "found r25")
	jdk := old.JDK(context.Background())
	assert.Equal(t, "8", jdk.Version)
	assert.ErrorIs(t, jdk.Err, ErrJDKNotAvailable)
}

func TestMobileBuildPreflight(t *testing.T) {
	env := fakeEnv("linux", nil, nil, nil, fstest.MapFS{})
	m := MobileBuild{Env: &env}
	_, err := m.Prepare(context.Background(), task(t.TempDir(), map[string]any{"platform": "android"}))
	require.Error(t, err)
	for _, want := range []error{ErrGomobileNotInstalled, ErrAndroidSDKNotAvailable, ErrAndroidNDKNotAvailable, ErrJDKNotAvailable, ErrGradleNotAvailable, ErrGomobileModuleMissing} {
		assert.ErrorIs(t, err, want)
	}
	assert.Contains(t, err.Error(), "run `garmi mobile doctor`")
	_, err = m.Prepare(context.Background(), task(t.TempDir(), map[string]any{"platform": "ios"}))
	assert.ErrorIs(t, err, ErrXcodeNotAvailable)
	_, err = m.Prepare(context.Background(), task(t.TempDir(), map[string]any{"platform": "ios", "mode": "native"}))
	assert.ErrorIs(t, err, ErrGOXNotAvailable)
	_, err = m.Prepare(context.Background(), task(t.TempDir(), map[string]any{"platform": "web"}))
	assert.ErrorContains(t, err, "platform must be ios or android")

	files := fstest.MapFS{"sdk/platforms/a/x": {}, "sdk/ndk/27.0.1/source.properties": {Data: []byte("Pkg.Revision = 27.0.1\n")}}
	ok := fakeEnv("linux", map[string]string{"ANDROID_HOME": "/sdk"}, []string{"gomobile", "gobind", "java", "gradle"},
		map[string]string{"java": `openjdk version "21" 2023-09-19`}, files)
	dir := t.TempDir()
	_, err = MobileBuild{Env: &ok}.Prepare(context.Background(), task(dir, map[string]any{"platform": "android"}))
	require.ErrorIs(t, err, ErrGomobileModuleMissing, "no go.mod requiring golang.org/x/mobile")
	assert.NotErrorIs(t, err, ErrGomobileNotInstalled)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module m\n\ntool golang.org/x/mobile/cmd/gobind\n"), 0o644))
	inv, err := MobileBuild{Env: &ok}.Prepare(context.Background(), task(dir, map[string]any{"platform": "android"}))
	require.NoError(t, err)
	assert.Equal(t, "gomobile bind -target=android -androidapi 24 -o dist/mobile/android/garmi.aar ./mobile", inv.String())
}

func TestGoBuildBuildmode(t *testing.T) {
	tk := task(t.TempDir(), map[string]any{"main": "./ffi", "buildmode": "c-shared", "output": "dist/libx.so"})
	tk.Project.GoModule = "x"
	inv, err := GoBuild{}.Prepare(context.Background(), tk)
	require.NoError(t, err)
	assert.Contains(t, inv.Args, "-buildmode=c-shared")
	assert.Contains(t, inv.Args, "dist/libx.so")
	assert.Contains(t, inv.Args, "-buildvcs=false", "VCS stamps are not part of the cache key")
}
