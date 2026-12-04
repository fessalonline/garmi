package command

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/fessalonline/garmi/internal/testkit/assert"
	"github.com/fessalonline/garmi/internal/testkit/require"
)

type seen struct {
	args    []string
	project string
	dir     string
	dry     bool
	keys    []string
	tags    []string
	seed    int64
	n       int
	ran     string
}

// tree builds: garmi [-C dir] { build <name> [-p x] [--dry-run] ..., group { leaf }, cmd }.
func tree(s *seen) (*Command, *bytes.Buffer) {
	var out bytes.Buffer
	root := &Command{Use: "garmi", Short: "root short", Long: "root long", Version: "1.2.3"}
	root.SetOut(&out)
	root.SetErr(&out)
	root.PersistentFlags().StringVarP(&s.dir, "cwd", "C", ".", "working directory")
	build := &Command{
		Use:     "build <name>",
		Short:   "build things",
		Example: "  garmi build x -p web",
		Aliases: []string{"b"},
		Args:    ExactArgs(1),
		RunE: func(cmd *Command, args []string) error {
			s.ran, s.args = "build", args
			return nil
		},
	}
	build.Flags().StringVarP(&s.project, "project", "p", "", "target project")
	build.Flags().BoolVar(&s.dry, "dry-run", false, "preview")
	build.Flags().StringArrayVar(&s.keys, "key", nil, "a key (repeatable)")
	build.Flags().StringSliceVar(&s.tags, "tags", []string{"d"}, "tags")
	build.Flags().Int64Var(&s.seed, "seed", 1, "seed")
	build.Flags().IntVar(&s.n, "n", 0, "count")
	group := &Command{Use: "group", Short: "a group"}
	group.AddCommand(&Command{Use: "leaf", Short: "a leaf", Args: NoArgs, RunE: func(*Command, []string) error {
		s.ran = "leaf"
		return nil
	}})
	needs := &Command{Use: "needs", Short: "needs a flag", RunE: func(*Command, []string) error {
		s.ran = "needs"
		return nil
	}}
	needs.Flags().StringVar(&s.project, "platform", "", "platform")
	if err := needs.MarkFlagRequired("platform"); err != nil {
		panic(err)
	}
	root.AddCommand(build, group, needs)
	return root, &out
}

func TestExecute(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want seen
	}{
		{"flags after args", []string{"build", "x", "-p", "web", "--dry-run"}, seen{ran: "build", args: []string{"x"}, project: "web", dry: true, dir: ".", tags: []string{"d"}, seed: 1}},
		{"flags before args", []string{"build", "-p", "web", "x"}, seen{ran: "build", args: []string{"x"}, project: "web", dir: ".", tags: []string{"d"}, seed: 1}},
		{"flags between args", []string{"build", "--project=web", "x", "--seed", "-5"}, seen{ran: "build", args: []string{"x"}, project: "web", dir: ".", tags: []string{"d"}, seed: -5}},
		{"shorthand forms", []string{"build", "-pweb", "x"}, seen{ran: "build", args: []string{"x"}, project: "web", dir: ".", tags: []string{"d"}, seed: 1}},
		{"shorthand equals", []string{"build", "-p=web", "x"}, seen{ran: "build", args: []string{"x"}, project: "web", dir: ".", tags: []string{"d"}, seed: 1}},
		{"persistent before subcommand", []string{"-C", "/w", "build", "x"}, seen{ran: "build", args: []string{"x"}, dir: "/w", tags: []string{"d"}, seed: 1}},
		{"persistent after subcommand", []string{"build", "x", "-C/w"}, seen{ran: "build", args: []string{"x"}, dir: "/w", tags: []string{"d"}, seed: 1}},
		{"alias", []string{"b", "x"}, seen{ran: "build", args: []string{"x"}, dir: ".", tags: []string{"d"}, seed: 1}},
		{"double dash", []string{"build", "--", "-p"}, seen{ran: "build", args: []string{"-p"}, dir: ".", tags: []string{"d"}, seed: 1}},
		{"bool with value", []string{"build", "x", "--dry-run=false"}, seen{ran: "build", args: []string{"x"}, dir: ".", tags: []string{"d"}, seed: 1}},
		{"array repeats", []string{"build", "x", "--key", "a,b", "--key=c"}, seen{ran: "build", args: []string{"x"}, dir: ".", keys: []string{"a,b", "c"}, tags: []string{"d"}, seed: 1}},
		{"slice splits and replaces default", []string{"build", "x", "--tags", "a,b", "--tags", "c"}, seen{ran: "build", args: []string{"x"}, dir: ".", tags: []string{"a", "b", "c"}, seed: 1}},
		{"nested", []string{"group", "leaf"}, seen{ran: "leaf", dir: ".", tags: []string{"d"}, seed: 1}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got seen
			root, _ := tree(&got)
			root.SetArgs(tt.args)
			require.NoError(t, root.Execute())
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestExecuteErrors(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want string
	}{
		{"unknown flag", []string{"build", "x", "--nope"}, "unknown flag: --nope"},
		{"unknown shorthand", []string{"build", "x", "-z"}, "unknown shorthand flag: -z"},
		{"missing value", []string{"build", "x", "-p"}, "flag needs an argument: -p"},
		{"missing long value", []string{"build", "x", "--project"}, "flag needs an argument: --project"},
		{"bad int", []string{"build", "x", "--n", "abc"}, `invalid argument "abc" for --n`},
		{"too few args", []string{"build"}, "accepts 1 arg(s), received 0"},
		{"too many args", []string{"build", "a", "b"}, "accepts 1 arg(s), received 2"},
		{"no args allowed", []string{"group", "leaf", "x"}, "unknown command"},
		{"unknown command", []string{"bild"}, `unknown command "bild" for "garmi"`},
		{"suggestion", []string{"bild"}, "Did you mean this?\n\tbuild"},
		{"unknown subcommand", []string{"group", "nope"}, `unknown command "nope" for "garmi group"`},
		{"required flag", []string{"needs"}, `required flag(s) "platform" not set`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got seen
			root, _ := tree(&got)
			root.SetArgs(tt.args)
			assert.ErrorContains(t, root.Execute(), tt.want)
		})
	}
}

func TestRequiredFlagSatisfied(t *testing.T) {
	var got seen
	root, _ := tree(&got)
	root.SetArgs([]string{"needs", "--platform", "android"})
	require.NoError(t, root.Execute())
	assert.Equal(t, "needs", got.ran)
}

func TestHelp(t *testing.T) {
	tests := []struct {
		name     string
		args     []string
		contains []string
		absent   []string
	}{
		{"root", []string{"--help"}, []string{"root long", "garmi [command]", "build", "build things", "group", "help", "-C, --cwd string", `(default ".")`}, []string{"Global Flags"}},
		{"root -h", []string{"-h"}, []string{"Available Commands:"}, nil},
		{"no args on a group", []string{"group"}, []string{"garmi group [command]", "leaf"}, nil},
		{"command", []string{"build", "--help"}, []string{"garmi build <name> [flags]", "Aliases:\n  build, b", "Examples:\n  garmi build x -p web", "-p, --project string", "--dry-run", "--key stringArray", "--tags strings", "Global Flags:", "-C, --cwd string"}, []string{"Available Commands"}},
		{"help command", []string{"help", "build"}, []string{"garmi build <name> [flags]"}, nil},
		{"help nested", []string{"help", "group", "leaf"}, []string{"garmi group leaf [flags]"}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got seen
			root, out := tree(&got)
			root.SetArgs(tt.args)
			require.NoError(t, root.Execute())
			for _, c := range tt.contains {
				assert.Contains(t, out.String(), c)
			}
			for _, c := range tt.absent {
				assert.NotContains(t, out.String(), c)
			}
			assert.Equal(t, "", got.ran, "help must not run the command")
		})
	}
}

func TestHelpUnknownCommand(t *testing.T) {
	var got seen
	root, _ := tree(&got)
	root.SetArgs([]string{"help", "nope"})
	assert.ErrorContains(t, root.Execute(), `unknown command "nope"`)
}

func TestVersionFlag(t *testing.T) {
	var got seen
	root, out := tree(&got)
	root.SetArgs([]string{"--version"})
	require.NoError(t, root.Execute())
	assert.Equal(t, "garmi 1.2.3\n", out.String())
}

func TestContext(t *testing.T) {
	type key struct{}
	var got seen
	root, _ := tree(&got)
	var seenValue any
	root.child("build").RunE = func(cmd *Command, _ []string) error {
		seenValue = cmd.Context().Value(key{})
		return nil
	}
	root.SetArgs([]string{"build", "x"})
	require.NoError(t, root.ExecuteContext(context.WithValue(context.Background(), key{}, "v")))
	assert.Equal(t, "v", seenValue)
}

func TestOutputWriters(t *testing.T) {
	var got seen
	root, out := tree(&got)
	build := root.child("build")
	assert.Same(t, out, build.OutOrStdout())
	assert.Same(t, out, build.ErrOrStderr())
}

func TestDuplicateShorthandPanics(t *testing.T) {
	c := &Command{Use: "x"}
	var a, b string
	c.Flags().StringVarP(&a, "alpha", "a", "", "")
	assert.PanicsWithValue(t, "command: shorthand -a is used by --alpha and --beta", func() {
		c.Flags().StringVarP(&b, "beta", "a", "", "")
	})
}

func TestDistance(t *testing.T) {
	for _, tt := range []struct {
		a, b string
		want int
	}{{"", "abc", 3}, {"bild", "build", 1}, {"same", "same", 0}, {"kitten", "sitting", 3}} {
		assert.Equal(t, tt.want, distance(tt.a, tt.b), strings.Join([]string{tt.a, tt.b}, "/"))
	}
}
