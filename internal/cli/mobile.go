package cli

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"

	"github.com/fessalonline/garmi/internal/cli/command"
	"github.com/fessalonline/garmi/internal/doctor"
	"github.com/fessalonline/garmi/internal/executors"
	"github.com/fessalonline/garmi/internal/generators"
	"github.com/fessalonline/garmi/internal/scheduler"
	"github.com/fessalonline/garmi/internal/workspace"
)

func newMobileCommand(g *globals) *command.Command {
	cmd := &command.Command{
		Use:   "mobile",
		Short: "Create, build, preview and run iOS/Android apps that share .gox pages and modules",
		Long: `Mobile apps are Go: the same .gox pages and feature modules as the web app,
compiled for GOOS=ios/android with gomobile and served in-process to a native
WebView (the iOS and Android shells in the app's ios/ and android/ folders).`,
	}
	cmd.AddCommand(newMobileInit(g), newMobileBuild(g), newMobileDev(g), newMobileRun(g), newMobileDoctor())
	return cmd
}

func newMobileInit(g *globals) *command.Command {
	var o generators.Options
	var dryRun bool
	c := &command.Command{
		Use:     "init <name>",
		Short:   "Create a mobile app (same as `garmi g mobile-app`)",
		Example: "  garmi mobile init shop --web web --app-id com.acme.shop",
		Args:    command.ExactArgs(1),
		RunE: func(cmd *command.Command, args []string) error {
			ws, err := g.load()
			if err != nil {
				return err
			}
			gen, _ := generators.Lookup("mobile-app")
			o.Name = args[0]
			plan, err := gen.Run(&generators.Context{Root: ws.Root, Workspace: ws, Now: time.Now}, o)
			if err != nil {
				return err
			}
			return applyPlan(cmd, ws.Root, plan, dryRun, false)
		},
	}
	c.Flags().StringVar(&o.Web, "web", "", "share the .gox pages, layouts and page data of this web app")
	c.Flags().StringVar(&o.AppID, "app-id", "", "application / bundle ID (default com.example.<name>)")
	c.Flags().BoolVar(&dryRun, "dry-run", false, "print the files that would be written")
	return c
}

// mobileProject picks the project to act on: the one named, or the only
// project that declares task.
func mobileProject(ws *workspace.Workspace, task string, args []string) (*workspace.Project, error) {
	if len(args) == 1 {
		p, err := ws.MustProject(args[0])
		if err != nil {
			return nil, err
		}
		if _, ok := p.Config.Tasks[task]; !ok {
			return nil, fmt.Errorf("project %s does not declare task %q (create a mobile app with `garmi mobile init <name>`)", p.Name, task)
		}
		return p, nil
	}
	var found []string
	for _, p := range ws.Projects {
		if _, ok := p.Config.Tasks[task]; ok && hasMobileTask(p) {
			found = append(found, p.Name)
		}
	}
	sort.Strings(found)
	switch len(found) {
	case 0:
		return nil, fmt.Errorf("no mobile project declares task %q; create one with `garmi mobile init <name>`", task)
	case 1:
		p, _ := ws.Project(found[0])
		return p, nil
	}
	return nil, fmt.Errorf("several mobile projects declare %q (%s); name one", task, strings.Join(found, ", "))
}

func hasMobileTask(p *workspace.Project) bool {
	for _, n := range []string{"ios", "android"} {
		if t, ok := p.Config.Tasks[n]; ok && (t.Executor == "" || t.Executor == "mobile-build") {
			return true
		}
	}
	return false
}

func platformFlag(c *command.Command, p *string) {
	c.Flags().StringVar(p, "platform", "", "ios or android")
	_ = c.MarkFlagRequired("platform")
}

func checkPlatform(p string) error {
	if p != "ios" && p != "android" {
		return fmt.Errorf("--platform must be ios or android, got %q", p)
	}
	return nil
}

// runTask runs one task of one project through the scheduler, like `garmi run`.
func runTask(cmd *command.Command, g *globals, task, project string) error {
	ws, gr, err := g.loadGraph()
	if err != nil {
		return err
	}
	plan, err := scheduler.BuildPlan(ws, gr, []string{task}, []string{project})
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	cmd.SetContext(ctx)
	return runOnce(cmd, ws, newScheduler(g, ws, cmd, 0, false), plan, g)
}

func newMobileBuild(g *globals) *command.Command {
	var platform string
	c := &command.Command{
		Use:   "build [project]",
		Short: "Build the iOS simulator app or Android APK (checks Xcode / Android SDK, NDK and JDK first)",
		Example: `  garmi mobile build --platform android
  garmi mobile build --platform ios shop`,
		Args: command.MaximumNArgs(1),
		RunE: func(cmd *command.Command, args []string) error {
			if err := checkPlatform(platform); err != nil {
				return err
			}
			ws, err := g.load()
			if err != nil {
				return err
			}
			p, err := mobileProject(ws, platform, args)
			if err != nil {
				return err
			}
			return runTask(cmd, g, platform, p.Name)
		},
	}
	platformFlag(c, &platform)
	return c
}

func newMobileDev(g *globals) *command.Command {
	return &command.Command{
		Use:   "dev [project]",
		Short: "Preview the mobile app in a desktop browser with live reload (GARMI_MOBILE_PLATFORM=android for Android pages)",
		Args:  command.MaximumNArgs(1),
		RunE: func(cmd *command.Command, args []string) error {
			ws, err := g.load()
			if err != nil {
				return err
			}
			p, err := mobileProject(ws, "serve", args)
			if err != nil {
				return err
			}
			return runTask(cmd, g, "serve", p.Name)
		},
	}
}

// launcher installs and starts a built app; tests replace it.
var launcher = func(ctx context.Context, w func(string, ...any), name string, args ...string) error {
	c := exec.CommandContext(ctx, name, args...)
	out, err := c.CombinedOutput()
	if len(out) > 0 {
		w("%s", out)
	}
	if err != nil {
		return fmt.Errorf("%s %s: %w", filepath.Base(name), strings.Join(args, " "), err)
	}
	return nil
}

func newMobileRun(g *globals) *command.Command {
	var platform string
	var noBuild bool
	c := &command.Command{
		Use:   "run [project]",
		Short: "Build, install and launch on a booted iOS simulator or a connected Android device/emulator",
		Args:  command.MaximumNArgs(1),
		RunE: func(cmd *command.Command, args []string) error {
			if err := checkPlatform(platform); err != nil {
				return err
			}
			ws, err := g.load()
			if err != nil {
				return err
			}
			p, err := mobileProject(ws, platform, args)
			if err != nil {
				return err
			}
			appID, _ := p.Config.Tasks[platform].Options["appId"].(string)
			if appID == "" {
				return fmt.Errorf("%s: task %s has no appId option", p.Name, platform)
			}
			env := doctor.MobileEnv()
			// Find the installer before a long build.
			var tool string
			if platform == "android" {
				if tool, err = env.ADB(); err != nil {
					return err
				}
			} else if tool, err = env.LookPath("xcrun"); err != nil {
				return executors.ErrXcodeNotAvailable
			}
			if !noBuild {
				if err := runTask(cmd, g, platform, p.Name); err != nil {
					return err
				}
			}
			say := func(f string, a ...any) { fmt.Fprintf(out(cmd), f, a...) }
			ctx := cmd.Context()
			if platform == "android" {
				apk := filepath.Join(p.Dir, filepath.FromSlash(executors.AndroidAPK))
				if _, err := os.Stat(apk); err != nil {
					return fmt.Errorf("%s not found: build it with `garmi mobile build --platform android %s`", apk, p.Name)
				}
				if err := launcher(ctx, say, tool, "install", "-r", apk); err != nil {
					return withHint(err, "is an emulator running or a device connected? check `adb devices`")
				}
				return launcher(ctx, say, tool, "shell", "am", "start", "-n", appID+"/.MainActivity")
			}
			app := executors.IOSAppPath(p.Dir, p.Name)
			if _, err := os.Stat(app); err != nil {
				return fmt.Errorf("%s not found: build it with `garmi mobile build --platform ios %s`", app, p.Name)
			}
			if err := launcher(ctx, say, tool, "simctl", "install", "booted", app); err != nil {
				return withHint(err, "boot a simulator first: `open -a Simulator` or `xcrun simctl boot \"iPhone 15\"`")
			}
			return launcher(ctx, say, tool, "simctl", "launch", "booted", appID)
		},
	}
	platformFlag(c, &platform)
	c.Flags().BoolVar(&noBuild, "no-build", false, "install the last build without rebuilding")
	return c
}

func withHint(err error, hint string) error { return fmt.Errorf("%w\n  hint: %s", err, hint) }

func newMobileDoctor() *command.Command {
	var platform string
	c := &command.Command{
		Use:   "doctor",
		Short: "Check mobile prerequisites: gomobile, Xcode, XcodeGen, signing, Android SDK, NDK r26+, JDK 11+",
		Args:  command.NoArgs,
		RunE: func(cmd *command.Command, _ []string) error {
			if platform != "" {
				if err := checkPlatform(platform); err != nil {
					return err
				}
			}
			res := doctor.Mobile(cmd.Context(), doctor.MobileEnv(), platform)
			doctor.Print(out(cmd), res)
			for _, r := range res {
				if r.Status == doctor.Missing {
					return failf("mobile prerequisites are missing")
				}
			}
			return nil
		},
	}
	c.Flags().StringVar(&platform, "platform", "", "check only ios or android")
	return c
}
