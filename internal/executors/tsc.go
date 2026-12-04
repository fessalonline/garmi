package executors

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
)

// ToolTsc is the native TypeScript compiler (TypeScript 7.1.0-beta, the Go
// port of tsc), built from source with `go install` on first use (ADR 0008).
// The version is a pseudo-version because the `v7.1-beta` tag of
// microsoft/TypeScript is not a Go module version.
var ToolTsc = Tool{Binary: "tsc", Package: "github.com/microsoft/TypeScript/tsc/cmd/tsc", Version: "v0.0.0-20261019203854-3e9236361fa9"}

// TscVersionLabel is the TypeScript release ToolTsc builds.
const TscVersionLabel = "7.1.0-beta"

// TscEnv names another native TypeScript build to use instead of ToolTsc.
const TscEnv = "GARMI_TSC"

// ErrTscNotAvailable is returned when the native TypeScript compiler can be
// neither found nor built.
var ErrTscNotAvailable = errors.New("TypeScript 7.1 (native compiler) is not available: `garmi run typecheck` and `garmi run ssr` build it on first use with `go install " + ToolTsc.Package + "@" + ToolTsc.Version + "`, which needs the go command and Go 1.27 (downloaded automatically when GOTOOLCHAIN=auto, the default); set " + TscEnv + " to use another build; to skip TypeScript checking, pass --no-typecheck")

// TscCommand returns how to run the native TypeScript compiler: the build
// named by GARMI_TSC (it must report TypeScript 7.1 or later), otherwise the
// pinned build in the tool cache. With install, a missing pinned build is
// built first; without it, ErrTscNotAvailable is returned. A `tsc` on PATH is
// never used: it is usually TypeScript 5 from npm.
func TscCommand(ctx context.Context, out io.Writer, install bool) ([]string, error) {
	if env := os.Getenv(TscEnv); env != "" {
		v, err := TscVersion(ctx, []string{env})
		if err != nil {
			return nil, fmt.Errorf("%w (%s=%s: %v)", ErrTscNotAvailable, TscEnv, env, err)
		}
		if !versionAtLeast(v, "7.1") {
			return nil, fmt.Errorf("%w (%s=%s is TypeScript %s; need 7.1 or later)", ErrTscNotAvailable, TscEnv, env, v)
		}
		return []string{env}, nil
	}
	if p, ok := ToolTsc.cached(); ok {
		return []string{p}, nil
	}
	if !install {
		return nil, ErrTscNotAvailable
	}
	p, err := ToolTsc.install(ctx, out)
	if err != nil {
		var ie *installError
		if errors.As(err, &ie) && goVersionTooOld.MatchString(ie.output) {
			return nil, fmt.Errorf("%w (%s needs Go 1.27; the go command could not switch to it: check GOTOOLCHAIN, which must not be `local`)", ErrTscNotAvailable, ToolTsc.Describe())
		}
		return nil, fmt.Errorf("%w (%w)", ErrTscNotAvailable, err)
	}
	return []string{p}, nil
}

var goVersionTooOld = regexp.MustCompile(`requires go >= 1\.2[7-9]|go\.mod requires go >= `)

var tscVersionRE = regexp.MustCompile(`Version (\d+\.\d+\S*)`)

// TscVersion runs `tsc --version` and returns the version, e.g. "7.1.0-beta".
func TscVersion(ctx context.Context, cmd []string) (string, error) {
	c := exec.CommandContext(ctx, cmd[0], append(append([]string{}, cmd[1:]...), "--version")...)
	b, err := c.Output()
	if err != nil {
		return "", err
	}
	m := tscVersionRE.FindSubmatch(b)
	if m == nil {
		return "", fmt.Errorf("unexpected `--version` output %q", strings.TrimSpace(string(b)))
	}
	return string(m[1]), nil
}

// TscIdentity is the cache-key component of the TypeScript compiler.
func TscIdentity(ctx context.Context) string {
	if env := os.Getenv(TscEnv); env != "" {
		if v, err := TscVersion(ctx, []string{env}); err == nil {
			return "tsc@" + v + " (" + TscEnv + ")"
		}
		return "tsc:" + TscEnv + ":unusable"
	}
	return ToolTsc.Describe()
}

// versionAtLeast compares the numeric major.minor of v with min; prerelease
// builds of the minimum version (7.1.0-beta) qualify.
func versionAtLeast(v, min string) bool {
	parse := func(s string) (int, int) {
		parts := strings.SplitN(s, ".", 3)
		minor := 0
		if len(parts) > 1 {
			minor = leadingInt(parts[1])
		}
		return leadingInt(parts[0]), minor
	}
	am, an := parse(v)
	bm, bn := parse(min)
	if am != bm {
		return am > bm
	}
	return an >= bn
}

func leadingInt(s string) int {
	n := 0
	for n < len(s) && s[n] >= '0' && s[n] <= '9' {
		n++
	}
	v, _ := strconv.Atoi(s[:n])
	return v
}
