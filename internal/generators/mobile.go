package generators

import (
	"fmt"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"

	"github.com/fessalonline/garmi/internal/workspace"
)

func init() {
	register(Generator{Name: "mobile-app", Short: "Create a WebView mobile app (iOS + Android shells) sharing .gox pages, optionally a web app's (--web)", Run: genMobileApp})
	register(Generator{Name: "mobile-lib", Short: "Create a Go library for native SwiftUI/Compose apps (gomobile bind)", Run: genMobileLib})
	register(Generator{Name: "mobile-native", Short: "Create an EXPERIMENTAL GOX native UI app (.goxui; needs the goxui compiler)", Run: genMobileNative})
	register(Generator{Name: "interop-flutter", Short: "Create a Go bridge for Flutter (dart:ffi over a C shared library)", Run: genInteropFlutter})
}

var appIDRE = regexp.MustCompile(`^[a-z][a-z0-9_]*(\.[a-z][a-z0-9_]*)+$`)

// newProject is the shared part of the mobile project generators.
func newProject(ctx *Context, o Options, dir string) (string, map[string]any, *Plan, error) {
	if err := validName(o.Name); err != nil {
		return "", nil, nil, err
	}
	name := Kebab(o.Name)
	if _, ok := ctx.Workspace.Project(name); ok {
		return "", nil, nil, fmt.Errorf("project %q already exists", name)
	}
	rel := dir + "/" + name
	modPath := o.ModulePath
	if modPath == "" {
		modPath = PkgName(filepath.Base(ctx.Root)) + "/" + rel
	}
	data := map[string]any{"Name": name, "Pkg": PkgName(name), "Pascal": Pascal(name), "Title": Pascal(name),
		"GoVersion": GoVersion, "ProjectModule": modPath}
	p := &Plan{}
	if err := p.render(rel+"/go.mod", "app/go.mod", data); err != nil {
		return "", nil, nil, err
	}
	work, err := readFile(ctx.Root, workspace.GoWorkFile)
	if err != nil {
		return "", nil, nil, fmt.Errorf("reading go.work: %w", err)
	}
	p.update(workspace.GoWorkFile, AddGoWorkUse(work, rel))
	return rel, data, p, nil
}

func renderAll(p *Plan, data map[string]any, files [][2]string) error {
	for _, f := range files {
		if err := p.render(f[0], f[1], data); err != nil {
			return err
		}
	}
	return nil
}

// --- mobile-app -----------------------------------------------------------------------

func genMobileApp(ctx *Context, o Options) (*Plan, error) {
	rel, data, p, err := newProject(ctx, o, "apps")
	if err != nil {
		return nil, err
	}
	name := data["Name"].(string)
	appID := o.AppID
	if appID == "" {
		appID = "com.example." + PkgName(name)
	}
	if !appIDRE.MatchString(appID) {
		return nil, fmt.Errorf("invalid --app-id %q: use a reverse-DNS ID such as com.example.app (lower-case)", appID)
	}
	data["AppID"] = appID
	data["AppIDPrefix"] = appID[:strings.LastIndex(appID, ".")]
	data["Web"] = o.Web != ""
	if o.Web != "" {
		web, err := ctx.Workspace.MustProject(o.Web)
		if err != nil {
			return nil, err
		}
		if !exists(ctx.Root, web.Rel+"/site.go") || !exists(ctx.Root, web.Rel+"/pages") {
			return nil, fmt.Errorf("--web %s: not a web app (no site.go and pages/)", o.Web)
		}
		from, _ := filepath.Rel(filepath.FromSlash(rel), filepath.FromSlash(web.Rel))
		data["WebName"], data["WebImport"], data["WebFromMobile"] = web.Name, web.GoModule, filepath.ToSlash(from)
		if !exists(ctx.Root, web.Rel+"/layouts/mobile.gox") {
			if err := p.render(web.Rel+"/layouts/mobile.gox", "mobile/layout_mobile.gox", data); err != nil {
				return nil, err
			}
		}
		p.Notes = append(p.Notes, fmt.Sprintf("pages of %s ship to mobile when their frontmatter says `platforms: [web, ios, android]`", web.Name))
	}
	pkgDir := strings.ReplaceAll(appID, ".", "/")
	files := [][2]string{
		{rel + "/project.yaml", "mobile/project.yaml"},
		{rel + "/app.go", "mobile/app.go"},
		{rel + "/app_test.go", "mobile/app_test.go"},
		{rel + "/mobile/mobile.go", "mobile/bind.go"},
		{rel + "/cmd/" + name + "/main.go", "mobile/main.go"},
		{rel + "/README.md", "mobile/README.md"},
		{rel + "/.gitignore", "mobile/gitignore"},
		{rel + "/android/settings.gradle.kts", "mobile/android_settings.gradle.kts"},
		{rel + "/android/build.gradle.kts", "mobile/android_build.gradle.kts"},
		{rel + "/android/gradle.properties", "mobile/android_gradle.properties"},
		{rel + "/android/app/build.gradle.kts", "mobile/android_app_build.gradle.kts"},
		{rel + "/android/app/src/main/AndroidManifest.xml", "mobile/android_AndroidManifest.xml"},
		{rel + "/android/app/src/main/res/xml/network_security_config.xml", "mobile/android_network_security_config.xml"},
		{rel + "/android/app/src/main/java/" + pkgDir + "/MainActivity.kt", "mobile/android_MainActivity.kt"},
		{rel + "/android/app/src/main/java/" + pkgDir + "/GarmiHost.kt", "mobile/android_GarmiHost.kt"},
		{rel + "/ios/project.yml", "mobile/ios_project.yml"},
		{rel + "/ios/Sources/App.swift", "mobile/ios_App.swift"},
		{rel + "/ios/Sources/GarmiHost.swift", "mobile/ios_GarmiHost.swift"},
	}
	if o.Web == "" {
		files = append(files,
			[2]string{rel + "/layouts/mobile.gox", "mobile/layout_mobile.gox"},
			[2]string{rel + "/pages/index.gox", "mobile/page_index.gox"})
	}
	if err := renderAll(p, data, files); err != nil {
		return nil, err
	}
	p.Notes = append(p.Notes,
		fmt.Sprintf("gomobile needs golang.org/x/mobile in the app's go.mod: cd %s && go get -tool golang.org/x/mobile/cmd/gobind", rel),
		"check prerequisites: garmi mobile doctor",
		fmt.Sprintf("preview on the desktop: garmi mobile dev %s; build: garmi mobile build --platform ios|android %s", name, name))
	return p, nil
}

// --- mobile-lib -------------------------------------------------------------------------

func genMobileLib(ctx *Context, o Options) (*Plan, error) {
	rel, data, p, err := newProject(ctx, o, "libs")
	if err != nil {
		return nil, err
	}
	pkg := data["Pkg"].(string)
	err = renderAll(p, data, [][2]string{
		{rel + "/project.yaml", "mobilelib/project.yaml"},
		{rel + "/" + pkg + ".go", "mobilelib/lib.go"},
		{rel + "/" + pkg + "_test.go", "mobilelib/lib_test.go"},
		{rel + "/README.md", "mobilelib/README.md"},
	})
	if err != nil {
		return nil, err
	}
	p.Notes = append(p.Notes,
		fmt.Sprintf("gomobile needs golang.org/x/mobile in the library's go.mod: cd %s && go get -tool golang.org/x/mobile/cmd/gobind", rel),
		fmt.Sprintf("bind it: garmi mobile build --platform ios|android %s", data["Name"]))
	return p, nil
}

// --- mobile-native ------------------------------------------------------------------------

func genMobileNative(ctx *Context, o Options) (*Plan, error) {
	rel, data, p, err := newProject(ctx, o, "apps")
	if err != nil {
		return nil, err
	}
	err = renderAll(p, data, [][2]string{
		{rel + "/project.yaml", "mobilenative/project.yaml"},
		{rel + "/state.go", "mobilenative/state.go"},
		{rel + "/state_test.go", "mobilenative/state_test.go"},
		{rel + "/ui/app.goxui", "mobilenative/app.goxui"},
	})
	if err != nil {
		return nil, err
	}
	p.Notes = append(p.Notes, "EXPERIMENTAL: .goxui is compiled by the external `goxui` compiler, which Garmi does not bundle; builds fail with ErrGOXNotAvailable until it is on PATH. The WebView path (`garmi g mobile-app`) is the supported default.")
	return p, nil
}

// --- interop-flutter ------------------------------------------------------------------------

func genInteropFlutter(ctx *Context, o Options) (*Plan, error) {
	switch o.Bridge {
	case "", "ffi":
	case "synurang", "bridra":
		return nil, fmt.Errorf("--bridge=%s: Garmi does not bundle %s scaffolds (their APIs are not pinned by Garmi); use --bridge=ffi, whose method + JSON message shape a %s bridge can wrap", o.Bridge, o.Bridge, o.Bridge)
	default:
		return nil, fmt.Errorf("--bridge must be ffi, got %q", o.Bridge)
	}
	rel, data, p, err := newProject(ctx, o, "libs")
	if err != nil {
		return nil, err
	}
	ext := ".so"
	switch runtime.GOOS {
	case "darwin":
		ext = ".dylib"
	case "windows":
		ext = ".dll"
	}
	data["SharedExt"] = ext
	pkg := data["Pkg"].(string)
	err = renderAll(p, data, [][2]string{
		{rel + "/project.yaml", "flutter/project.yaml"},
		{rel + "/" + pkg + ".go", "flutter/bridge.go"},
		{rel + "/" + pkg + "_test.go", "flutter/bridge_test.go"},
		{rel + "/ffi/main.go", "flutter/ffi_main.go"},
		{path.Join(rel, "flutter/lib", pkg+"_bridge.dart"), "flutter/bridge.dart"},
	})
	if err != nil {
		return nil, err
	}
	p.Notes = append(p.Notes, fmt.Sprintf("build the shared library (needs cgo): garmi run ffi %s; copy flutter/lib/%s_bridge.dart into your Flutter app", data["Name"], pkg))
	return p, nil
}
