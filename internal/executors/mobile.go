package executors

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"

	"github.com/fessalonline/garmi/internal/scheduler"
)

// Mobile toolchain errors. Each message says how to fix it.
var (
	ErrGomobileNotInstalled   = errors.New("gomobile is not installed: run `go install golang.org/x/mobile/cmd/gomobile@latest && go install golang.org/x/mobile/cmd/gobind@latest && gomobile init`")
	ErrXcodeNotAvailable      = errors.New("Xcode is not available: iOS builds need macOS with Xcode 15+ (`xcode-select --install`, then install Xcode from the App Store and run `sudo xcodebuild -license accept`)")
	ErrXcodeGenNotInstalled   = errors.New("XcodeGen is not installed: the iOS shell project is generated from ios/project.yml; run `brew install xcodegen`")
	ErrAndroidSDKNotAvailable = errors.New("the Android SDK is not available: install Android Studio or the command-line tools and set ANDROID_HOME to the SDK directory")
	ErrAndroidNDKNotAvailable = errors.New("the Android NDK r26+ is not available: install it with `sdkmanager \"ndk;26.3.11579264\"` and set ANDROID_NDK_HOME (or keep it under $ANDROID_HOME/ndk)")
	ErrJDKNotAvailable        = errors.New("JDK 11+ is not available: install a JDK (17 recommended, e.g. Temurin) and put `java` on PATH or set JAVA_HOME")
	ErrGradleNotAvailable     = errors.New("Gradle is not available: add a Gradle wrapper to android/ (`gradle wrapper` in android/) or put `gradle` on PATH")
	ErrGomobileModuleMissing  = errors.New("gomobile bind needs golang.org/x/mobile in the project's go.mod: run `go get -tool golang.org/x/mobile/cmd/gobind` in the project directory")
	ErrADBNotAvailable        = errors.New("adb is not available: install the Android SDK platform-tools (`sdkmanager platform-tools`) and put $ANDROID_HOME/platform-tools on PATH; start an emulator or connect a device")
	ErrGOXNotAvailable        = errors.New("the GOX native UI compiler (`goxui`) is not available: `.goxui` native UI is experimental and its compiler is not bundled with Garmi; install a `goxui` binary on PATH, or use the default WebView mobile path (`garmi g mobile-app`)")
)

// MinNDK and MinJDK are the oldest supported versions; MinXcode likewise.
const (
	MinNDK   = 26
	MinJDK   = 11
	MinXcode = 15
)

// MobileEnv is the system view used by mobile checks; replaceable in tests.
type MobileEnv struct {
	GOOS     string
	Getenv   func(string) string
	LookPath func(string) (string, error)
	Output   func(ctx context.Context, name string, args ...string) (string, error)
	ReadFile func(string) ([]byte, error)
	ReadDir  func(string) ([]os.DirEntry, error)
}

// SystemMobileEnv is the real system.
func SystemMobileEnv() MobileEnv {
	return MobileEnv{GOOS: runtime.GOOS, Getenv: os.Getenv, LookPath: func(n string) (string, error) { return LookPath(n) },
		Output: func(ctx context.Context, name string, args ...string) (string, error) {
			out, err := exec.CommandContext(ctx, name, args...).CombinedOutput()
			return strings.TrimSpace(string(out)), err
		}, ReadFile: os.ReadFile, ReadDir: os.ReadDir}
}

// MobileCheck is the result of one mobile prerequisite check.
type MobileCheck struct {
	Name    string
	Version string
	Detail  string
	// Err is nil when the prerequisite is met; otherwise one of the Err…
	// values above (wrapped with details).
	Err error
	// Advisory checks (signing identities) never block a build.
	Advisory bool
}

// Gomobile checks gomobile and gobind.
func (e MobileEnv) Gomobile() MobileCheck {
	c := MobileCheck{Name: "gomobile"}
	for _, b := range []string{"gomobile", "gobind"} {
		if _, err := e.LookPath(b); err != nil {
			c.Err = fmt.Errorf("%w (%s not found on PATH)", ErrGomobileNotInstalled, b)
			return c
		}
	}
	return c
}

var xcodeVersion = regexp.MustCompile(`Xcode (\d+)(\.\d+)*`)

// Xcode checks for macOS and Xcode 15+.
func (e MobileEnv) Xcode(ctx context.Context) MobileCheck {
	c := MobileCheck{Name: "Xcode"}
	if e.GOOS != "darwin" {
		c.Err = fmt.Errorf("%w (this machine runs %s)", ErrXcodeNotAvailable, e.GOOS)
		return c
	}
	if _, err := e.LookPath("xcodebuild"); err != nil {
		c.Err = fmt.Errorf("%w (xcodebuild not found)", ErrXcodeNotAvailable)
		return c
	}
	out, err := e.Output(ctx, "xcodebuild", "-version")
	m := xcodeVersion.FindStringSubmatch(out)
	if err != nil || m == nil {
		c.Err = fmt.Errorf("%w (`xcodebuild -version`: %s)", ErrXcodeNotAvailable, firstLineOf(out))
		return c
	}
	c.Version = strings.TrimPrefix(m[0], "Xcode ")
	if major, _ := strconv.Atoi(m[1]); major < MinXcode {
		c.Err = fmt.Errorf("%w (found Xcode %s)", ErrXcodeNotAvailable, c.Version)
	}
	return c
}

// XcodeGen checks for xcodegen.
func (e MobileEnv) XcodeGen() MobileCheck {
	c := MobileCheck{Name: "XcodeGen"}
	if _, err := e.LookPath("xcodegen"); err != nil {
		c.Err = ErrXcodeGenNotInstalled
	}
	return c
}

var identities = regexp.MustCompile(`(\d+) valid identit`)

// SigningIdentities reports code-signing identities (advisory: simulator
// builds do not need one, device builds do).
func (e MobileEnv) SigningIdentities(ctx context.Context) MobileCheck {
	c := MobileCheck{Name: "iOS signing identities", Advisory: true}
	if e.GOOS != "darwin" {
		c.Detail = "not applicable on " + e.GOOS
		return c
	}
	out, _ := e.Output(ctx, "security", "find-identity", "-v", "-p", "codesigning")
	m := identities.FindStringSubmatch(out)
	if m == nil || m[1] == "0" {
		c.Err = errors.New("no code-signing identity: simulator builds work; for devices add an Apple Development certificate in Xcode > Settings > Accounts")
		return c
	}
	c.Version = m[1] + " identity(ies)"
	return c
}

// AndroidSDK checks ANDROID_HOME (or ANDROID_SDK_ROOT).
func (e MobileEnv) AndroidSDK() (MobileCheck, string) {
	c := MobileCheck{Name: "Android SDK (ANDROID_HOME)"}
	home := e.Getenv("ANDROID_HOME")
	if home == "" {
		home = e.Getenv("ANDROID_SDK_ROOT")
	}
	if home == "" {
		c.Err = fmt.Errorf("%w (ANDROID_HOME is not set)", ErrAndroidSDKNotAvailable)
		return c, ""
	}
	if _, err := e.ReadDir(filepath.Join(home, "platforms")); err != nil {
		c.Err = fmt.Errorf("%w (%s has no platforms/ directory)", ErrAndroidSDKNotAvailable, home)
		return c, ""
	}
	c.Detail = home
	return c, home
}

var ndkRevision = regexp.MustCompile(`(?m)^Pkg\.Revision\s*=\s*(\d+)\.(\d+)\.(\d+)`)

// AndroidNDK checks ANDROID_NDK_HOME (or the newest NDK under sdk/ndk) for r26+.
func (e MobileEnv) AndroidNDK(sdk string) MobileCheck {
	c := MobileCheck{Name: "Android NDK (ANDROID_NDK_HOME)"}
	dir := e.Getenv("ANDROID_NDK_HOME")
	if dir == "" && sdk != "" {
		if ents, err := e.ReadDir(filepath.Join(sdk, "ndk")); err == nil {
			var names []string
			for _, en := range ents {
				if en.IsDir() {
					names = append(names, en.Name())
				}
			}
			sort.Slice(names, func(i, j int) bool { return versionLess(names[i], names[j]) })
			if len(names) > 0 {
				dir = filepath.Join(sdk, "ndk", names[len(names)-1])
			}
		}
	}
	if dir == "" {
		c.Err = fmt.Errorf("%w (ANDROID_NDK_HOME is not set and no NDK was found under ANDROID_HOME/ndk)", ErrAndroidNDKNotAvailable)
		return c
	}
	b, err := e.ReadFile(filepath.Join(dir, "source.properties"))
	m := ndkRevision.FindStringSubmatch(string(b))
	if err != nil || m == nil {
		c.Err = fmt.Errorf("%w (%s has no readable source.properties)", ErrAndroidNDKNotAvailable, dir)
		return c
	}
	c.Version = m[1] + "." + m[2] + "." + m[3]
	c.Detail = dir
	if major, _ := strconv.Atoi(m[1]); major < MinNDK {
		c.Err = fmt.Errorf("%w (found r%s at %s)", ErrAndroidNDKNotAvailable, m[1], dir)
	}
	return c
}

var javaVersion = regexp.MustCompile(`version "(\d+)(?:\.(\d+))?[^"]*"`)

// JDK checks for JDK 11+ (JAVA_HOME/bin/java, else java on PATH).
func (e MobileEnv) JDK(ctx context.Context) MobileCheck {
	c := MobileCheck{Name: "JDK"}
	java := "java"
	if jh := e.Getenv("JAVA_HOME"); jh != "" {
		java = filepath.Join(jh, "bin", "java")
	} else if _, err := e.LookPath("java"); err != nil {
		c.Err = fmt.Errorf("%w (java not found)", ErrJDKNotAvailable)
		return c
	}
	out, err := e.Output(ctx, java, "-version")
	m := javaVersion.FindStringSubmatch(out)
	if err != nil || m == nil {
		c.Err = fmt.Errorf("%w (`java -version`: %s)", ErrJDKNotAvailable, firstLineOf(out))
		return c
	}
	major, _ := strconv.Atoi(m[1])
	if major == 1 && m[2] != "" { // 1.8 -> 8
		major, _ = strconv.Atoi(m[2])
	}
	c.Version = strconv.Itoa(major)
	if major < MinJDK {
		c.Err = fmt.Errorf("%w (found Java %d)", ErrJDKNotAvailable, major)
	}
	return c
}

// Gradle checks for android/gradlew or gradle on PATH.
func (e MobileEnv) Gradle(androidDir string) MobileCheck {
	c := MobileCheck{Name: "Gradle"}
	if _, err := e.ReadFile(filepath.Join(androidDir, "gradlew")); err == nil {
		c.Detail = "android/gradlew"
		return c
	}
	if _, err := e.LookPath("gradle"); err != nil {
		c.Err = ErrGradleNotAvailable
	}
	return c
}

// Checks returns every mobile check for a platform ("ios", "android", or
// "" for both), for `garmi doctor` and `garmi mobile doctor`.
func (e MobileEnv) Checks(ctx context.Context, platform string) []MobileCheck {
	out := []MobileCheck{e.Gomobile()}
	if platform == "" || platform == "ios" {
		out = append(out, e.Xcode(ctx), e.XcodeGen(), e.SigningIdentities(ctx))
	}
	if platform == "" || platform == "android" {
		sdk, home := e.AndroidSDK()
		out = append(out, sdk, e.AndroidNDK(home), e.JDK(ctx))
	}
	return out
}

func versionLess(a, b string) bool {
	as, bs := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < len(as) && i < len(bs); i++ {
		x, y := leadingNum(as[i]), leadingNum(bs[i])
		if x != y {
			return x < y
		}
	}
	return len(as) < len(bs)
}

func leadingNum(s string) int {
	n := 0
	for n < len(s) && s[n] >= '0' && s[n] <= '9' {
		n++
	}
	v, _ := strconv.Atoi(s[:n])
	return v
}

func firstLineOf(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	if s == "" {
		return "no output"
	}
	return s
}

// --- mobile-build executor ----------------------------------------------------------

// MobileBuild builds a mobile app or library.
//
// Options:
//   - platform: ios | android (required)
//   - mode: app (default; gomobile bind of ./mobile, then the native shell:
//     Gradle for android/, XcodeGen + xcodebuild for ios/), bind (gomobile
//     bind of `pkg`, default "."), native (experimental .goxui UI; needs the
//     goxui compiler)
//   - appId: application / bundle ID (app mode)
//
// Every prerequisite is checked in Prepare, before any toolchain runs.
type MobileBuild struct {
	// Env overrides the system (tests).
	Env *MobileEnv
}

// Name implements scheduler.Executor.
func (MobileBuild) Name() string { return "mobile-build" }

func (m MobileBuild) env() MobileEnv {
	if m.Env != nil {
		return *m.Env
	}
	return SystemMobileEnv()
}

// Mobile output locations, relative to the project.
const (
	MobileOutDir   = "dist/mobile"
	AndroidAAR     = "dist/mobile/android/garmi.aar"
	IOSFramework   = "dist/mobile/ios/Garmi.xcframework"
	AndroidAPK     = "android/app/build/outputs/apk/debug/app-debug.apk"
	IOSDerivedData = "dist/mobile/ios/build"
)

// Prepare implements scheduler.Executor.
func (m MobileBuild) Prepare(ctx context.Context, t *scheduler.Task) (scheduler.Invocation, error) {
	platform, mode := t.Option("platform", ""), t.Option("mode", "app")
	if platform != "ios" && platform != "android" {
		return scheduler.Invocation{}, fmt.Errorf("mobile-build: option platform must be ios or android, got %q", platform)
	}
	env := m.env()
	var checks []MobileCheck
	switch mode {
	case "native":
		if _, err := env.LookPath("goxui"); err != nil {
			return scheduler.Invocation{}, ErrGOXNotAvailable
		}
		return scheduler.Invocation{Command: "goxui", Args: []string{"build", "-platform", platform, "./ui"}, Dir: t.Project.Rel}, nil
	case "app", "bind":
		checks = []MobileCheck{env.Gomobile()}
		if platform == "ios" {
			checks = append(checks, env.Xcode(ctx))
			if mode == "app" {
				checks = append(checks, env.XcodeGen())
			}
		} else {
			sdk, home := env.AndroidSDK()
			checks = append(checks, sdk, env.AndroidNDK(home), env.JDK(ctx))
			if mode == "app" {
				checks = append(checks, env.Gradle(filepath.Join(t.Project.Dir, "android")))
			}
		}
	default:
		return scheduler.Invocation{}, fmt.Errorf("mobile-build: option mode must be app, bind or native, got %q", mode)
	}
	var errs []error
	for _, c := range checks {
		if c.Err != nil && !c.Advisory {
			errs = append(errs, c.Err)
		}
	}
	if !requiresXMobile(t.Project.Dir) {
		errs = append(errs, fmt.Errorf("%w (%s)", ErrGomobileModuleMissing, t.Project.Rel))
	}
	if len(errs) > 0 {
		return scheduler.Invocation{}, fmt.Errorf("mobile-build %s: missing prerequisites (run `garmi mobile doctor`):\n  - %w", platform,
			joinIndented(errs))
	}
	args := m.bindArgs(t, platform, mode)
	return scheduler.Invocation{Command: "gomobile", Args: args, Dir: t.Project.Rel}, nil
}

type multiErr []error

func (m multiErr) Error() string {
	s := make([]string, len(m))
	for i, e := range m {
		s[i] = e.Error()
	}
	return strings.Join(s, "\n  - ")
}

func (m multiErr) Unwrap() []error { return m }

func joinIndented(errs []error) error { return multiErr(errs) }

func (MobileBuild) bindArgs(t *scheduler.Task, platform, mode string) []string {
	pkg, out := t.Option("pkg", "."), ""
	if mode == "app" {
		pkg = "./mobile"
	}
	if platform == "ios" {
		out = IOSFramework
		if mode == "bind" {
			out = filepath.ToSlash(filepath.Join(MobileOutDir, "ios", pascalCase(t.Project.Name)+".xcframework"))
		}
		return []string{"bind", "-target=ios,iossimulator", "-o", out, pkg}
	}
	out = AndroidAAR
	if mode == "bind" {
		out = filepath.ToSlash(filepath.Join(MobileOutDir, "android", t.Project.Name+".aar"))
	}
	return []string{"bind", "-target=android", "-androidapi", "24", "-o", out, pkg}
}

func pascalCase(s string) string {
	var b strings.Builder
	up := true
	for _, r := range s {
		if r == '-' || r == '_' {
			up = true
			continue
		}
		if up {
			b.WriteString(strings.ToUpper(string(r)))
			up = false
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// Execute implements scheduler.Executor.
func (m MobileBuild) Execute(ctx context.Context, t *scheduler.Task, inv scheduler.Invocation, out io.Writer) error {
	dir := t.Project.Dir
	if inv.Command == "goxui" {
		return runCmd(ctx, dir, out, append([]string{"goxui"}, inv.Args...)...)
	}
	if err := os.MkdirAll(filepath.Join(dir, MobileOutDir, t.Option("platform", "")), 0o755); err != nil {
		return err
	}
	if err := runCmd(ctx, dir, out, append([]string{"gomobile"}, inv.Args...)...); err != nil {
		return err
	}
	if t.Option("mode", "app") != "app" {
		return nil
	}
	if t.Option("platform", "") == "android" {
		android := filepath.Join(dir, "android")
		gradle := []string{"gradle"}
		if _, err := os.Stat(filepath.Join(android, "gradlew")); err == nil {
			gradle = []string{"./gradlew"}
		}
		if err := runCmd(ctx, android, out, append(gradle, "assembleDebug")...); err != nil {
			return err
		}
		fmt.Fprintf(out, "android app: %s/%s\n", t.Project.Rel, AndroidAPK)
		return nil
	}
	ios := filepath.Join(dir, "ios")
	if err := runCmd(ctx, ios, out, "xcodegen", "generate", "--spec", "project.yml"); err != nil {
		return err
	}
	name := pascalCase(t.Project.Name)
	if err := runCmd(ctx, ios, out, "xcodebuild", "-project", name+".xcodeproj", "-scheme", name, "-sdk", "iphonesimulator",
		"-configuration", "Debug", "-derivedDataPath", filepath.Join("..", IOSDerivedData), "CODE_SIGNING_ALLOWED=NO", "build"); err != nil {
		return err
	}
	fmt.Fprintf(out, "ios app: %s/%s/Build/Products/Debug-iphonesimulator/%s.app\n", t.Project.Rel, IOSDerivedData, name)
	return nil
}

// IOSAppPath is the simulator .app the ios build produces.
func IOSAppPath(projectDir, project string) string {
	return filepath.Join(projectDir, IOSDerivedData, "Build", "Products", "Debug-iphonesimulator", pascalCase(project)+".app")
}

// ADB returns the adb binary: PATH, then $ANDROID_HOME/platform-tools.
func (e MobileEnv) ADB() (string, error) {
	if p, err := e.LookPath("adb"); err == nil {
		return p, nil
	}
	for _, k := range []string{"ANDROID_HOME", "ANDROID_SDK_ROOT"} {
		if home := e.Getenv(k); home != "" {
			p := filepath.Join(home, "platform-tools", "adb")
			if found, err := e.LookPath(p); err == nil { // a path with a separator is checked directly
				return found, nil
			}
		}
	}
	return "", ErrADBNotAvailable
}

// requiresXMobile reports whether the project's go.mod depends on
// golang.org/x/mobile, which `gomobile bind` requires in the bound module.
func requiresXMobile(dir string) bool {
	b, err := os.ReadFile(filepath.Join(dir, "go.mod"))
	return err == nil && bytes.Contains(b, []byte("golang.org/x/mobile"))
}
