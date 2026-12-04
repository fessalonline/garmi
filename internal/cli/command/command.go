// Package command is a small command-line layer on the standard flag package. It provides
// subcommands, flags before or after arguments, one-letter shorthands, persistent and required
// flags, argument checks, generated help and "did you mean" suggestions.
package command

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
)

// PositionalArgs checks the arguments left after flags are removed.
type PositionalArgs func(cmd *Command, args []string) error

// Command is one command of a command tree.
type Command struct {
	// Use is the name followed by the argument synopsis: "app <name>".
	Use     string
	Short   string
	Long    string
	Example string
	Aliases []string
	// Version, set on the root command, enables the --version flag.
	Version string
	// Args validates positional arguments; nil accepts any.
	Args PositionalArgs
	// RunE runs the command. A command without RunE prints its help.
	RunE func(cmd *Command, args []string) error

	parent   *Command
	children []*Command
	flags    *FlagSet
	pflags   *FlagSet
	out      io.Writer
	errOut   io.Writer
	args     []string
	argsSet  bool
	ctx      context.Context
}

// Name is the first word of Use.
func (c *Command) Name() string {
	name, _, _ := strings.Cut(strings.TrimSpace(c.Use), " ")
	return name
}

// CommandPath is the names from the root to this command.
func (c *Command) CommandPath() string {
	if c.parent == nil {
		return c.Name()
	}
	return c.parent.CommandPath() + " " + c.Name()
}

// Root returns the root of the tree.
func (c *Command) Root() *Command {
	for c.parent != nil {
		c = c.parent
	}
	return c
}

// AddCommand adds subcommands.
func (c *Command) AddCommand(subs ...*Command) {
	for _, s := range subs {
		s.parent = c
		c.children = append(c.children, s)
	}
}

// Flags returns the flags of this command only.
func (c *Command) Flags() *FlagSet {
	if c.flags == nil {
		c.flags = newFlagSet()
	}
	return c.flags
}

// PersistentFlags returns flags of this command that its subcommands also accept.
func (c *Command) PersistentFlags() *FlagSet {
	if c.pflags == nil {
		c.pflags = newFlagSet()
	}
	return c.pflags
}

// MarkFlagRequired makes the named local flag required.
func (c *Command) MarkFlagRequired(name string) error {
	for _, fs := range []*FlagSet{c.Flags(), c.PersistentFlags()} {
		if fs.lookup(name) != nil {
			fs.required[name] = true
			return nil
		}
	}
	return fmt.Errorf("no such flag --%s", name)
}

// SetOut and SetErr set where help and diagnostics are written.
func (c *Command) SetOut(w io.Writer) { c.out = w }
func (c *Command) SetErr(w io.Writer) { c.errOut = w }

// SetArgs sets the arguments to parse instead of os.Args[1:].
func (c *Command) SetArgs(args []string) { c.args, c.argsSet = args, true }

// SetContext sets the context returned by Context.
func (c *Command) SetContext(ctx context.Context) { c.ctx = ctx }

// Context returns the context set by ExecuteContext or SetContext, or context.Background.
func (c *Command) Context() context.Context {
	if c.ctx == nil {
		return context.Background()
	}
	return c.ctx
}

// OutOrStdout returns the writer set with SetOut on this command or the nearest parent.
func (c *Command) OutOrStdout() io.Writer {
	for p := c; p != nil; p = p.parent {
		if p.out != nil {
			return p.out
		}
	}
	return os.Stdout
}

// ErrOrStderr returns the writer set with SetErr on this command or the nearest parent.
func (c *Command) ErrOrStderr() io.Writer {
	for p := c; p != nil; p = p.parent {
		if p.errOut != nil {
			return p.errOut
		}
	}
	return os.Stderr
}

// Positional-argument checks.

// NoArgs accepts no arguments.
func NoArgs(cmd *Command, args []string) error {
	if len(args) > 0 {
		return fmt.Errorf("unknown command %q for %q", args[0], cmd.CommandPath())
	}
	return nil
}

// ArbitraryArgs accepts any arguments.
func ArbitraryArgs(*Command, []string) error { return nil }

// ExactArgs accepts exactly n arguments.
func ExactArgs(n int) PositionalArgs {
	return func(cmd *Command, args []string) error {
		if len(args) != n {
			return fmt.Errorf("accepts %d arg(s), received %d", n, len(args))
		}
		return nil
	}
}

// MinimumNArgs accepts at least n arguments.
func MinimumNArgs(n int) PositionalArgs {
	return func(cmd *Command, args []string) error {
		if len(args) < n {
			return fmt.Errorf("requires at least %d arg(s), only received %d", n, len(args))
		}
		return nil
	}
}

// MaximumNArgs accepts at most n arguments.
func MaximumNArgs(n int) PositionalArgs {
	return func(cmd *Command, args []string) error {
		if len(args) > n {
			return fmt.Errorf("accepts at most %d arg(s), received %d", n, len(args))
		}
		return nil
	}
}

// ExecuteContext runs the tree with ctx available to commands through Context.
func (c *Command) ExecuteContext(ctx context.Context) error {
	c.ctx = ctx
	return c.Execute()
}

// Execute parses the arguments, finds the command they name and runs it. It never prints an
// error: the caller reports the returned error.
func (c *Command) Execute() error {
	args := c.args
	if !c.argsSet {
		args = os.Args[1:]
	}
	st := &parseState{cur: c}
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--":
			st.pos = append(st.pos, args[i+1:]...)
			i = len(args)
		case len(a) > 1 && a[0] == '-':
			n, err := st.flag(a, args[i+1:])
			if err != nil {
				return err
			}
			i += n
		default:
			if len(st.pos) == 0 && len(st.cur.children) > 0 {
				if child := st.cur.child(a); child != nil {
					st.cur = child
					continue
				}
				if a == "help" && st.cur == c {
					return c.helpFor(args[i+1:])
				}
				if st.cur.RunE == nil {
					return st.cur.unknownCommand(a)
				}
			}
			st.pos = append(st.pos, a)
		}
	}
	cur := st.cur
	switch {
	case st.version:
		_, err := fmt.Fprintf(c.OutOrStdout(), "%s %s\n", c.Name(), c.Version)
		return err
	case st.help || cur.RunE == nil:
		return cur.writeHelp(cur.OutOrStdout())
	}
	check := cur.Args
	if check == nil {
		check = ArbitraryArgs
	}
	if err := check(cur, st.pos); err != nil {
		return err
	}
	if err := cur.checkRequired(); err != nil {
		return err
	}
	if cur != c {
		cur.ctx = c.ctx
	}
	return cur.RunE(cur, st.pos)
}

type parseState struct {
	cur     *Command
	pos     []string
	help    bool
	version bool
}

// flag handles one flag argument and returns how many following arguments it consumed.
func (st *parseState) flag(a string, rest []string) (int, error) {
	if strings.HasPrefix(a, "--") {
		name, val, hasVal := strings.Cut(a[2:], "=")
		fs, fl := st.cur.lookup(name)
		if fl == nil {
			switch {
			case name == "help":
				st.help = true
				return 0, nil
			case name == "version" && st.cur.Root().Version != "":
				st.version = true
				return 0, nil
			}
			return 0, fmt.Errorf("unknown flag: --%s", name)
		}
		switch {
		case hasVal:
			return 0, fs.assign(fl, val)
		case isBool(fl):
			return 0, fs.assign(fl, "true")
		case len(rest) == 0:
			return 0, fmt.Errorf("flag needs an argument: --%s", name)
		}
		return 1, fs.assign(fl, rest[0])
	}
	// Shorthands: -p value, -pvalue, -p=value, and clusters of bool flags such as -ab.
	body := a[1:]
	for body != "" {
		letter := body[:1]
		body = body[1:]
		fs, fl := st.cur.lookupShort(letter)
		if fl == nil {
			if letter == "h" {
				st.help = true
				continue
			}
			return 0, fmt.Errorf("unknown shorthand flag: -%s in %s", letter, a)
		}
		if isBool(fl) {
			val := "true"
			if strings.HasPrefix(body, "=") {
				val, body = body[1:], ""
			}
			if err := fs.assign(fl, val); err != nil {
				return 0, err
			}
			continue
		}
		switch {
		case strings.HasPrefix(body, "="):
			return 0, fs.assign(fl, body[1:])
		case body != "":
			return 0, fs.assign(fl, body)
		case len(rest) == 0:
			return 0, fmt.Errorf("flag needs an argument: -%s", letter)
		}
		return 1, fs.assign(fl, rest[0])
	}
	return 0, nil
}

// lookup finds a long flag on this command, then on each parent's persistent flags.
func (c *Command) lookup(name string) (*FlagSet, *flag.Flag) {
	for p := c; p != nil; p = p.parent {
		sets := []*FlagSet{p.pflags}
		if p == c {
			sets = []*FlagSet{p.flags, p.pflags}
		}
		for _, fs := range sets {
			if fs != nil {
				if fl := fs.lookup(name); fl != nil {
					return fs, fl
				}
			}
		}
	}
	return nil, nil
}

func (c *Command) lookupShort(letter string) (*FlagSet, *flag.Flag) {
	for p := c; p != nil; p = p.parent {
		sets := []*FlagSet{p.pflags}
		if p == c {
			sets = []*FlagSet{p.flags, p.pflags}
		}
		for _, fs := range sets {
			if fs != nil {
				if fl := fs.lookupShort(letter); fl != nil {
					return fs, fl
				}
			}
		}
	}
	return nil, nil
}

func (c *Command) checkRequired() error {
	var missing []string
	for p := c; p != nil; p = p.parent {
		for _, fs := range []*FlagSet{p.flags, p.pflags} {
			if fs == nil {
				continue
			}
			for name := range fs.required {
				if !fs.changed[name] {
					missing = append(missing, name)
				}
			}
		}
	}
	if len(missing) == 0 {
		return nil
	}
	sort.Strings(missing)
	return fmt.Errorf("required flag(s) %q not set", strings.Join(missing, `", "`))
}

func (c *Command) child(name string) *Command {
	for _, s := range c.children {
		if s.Name() == name {
			return s
		}
		for _, a := range s.Aliases {
			if a == name {
				return s
			}
		}
	}
	return nil
}

func (c *Command) unknownCommand(name string) error {
	msg := fmt.Sprintf("unknown command %q for %q", name, c.CommandPath())
	var near []string
	for _, s := range c.children {
		if distance(name, s.Name()) <= 2 || strings.HasPrefix(s.Name(), name) {
			near = append(near, s.Name())
		}
	}
	if len(near) > 0 {
		msg += "\n\nDid you mean this?\n\t" + strings.Join(near, "\n\t")
	}
	return errors.New(msg)
}

// helpFor prints the help of the command named by words, for `garmi help <command>`.
func (c *Command) helpFor(words []string) error {
	cur := c
	for _, w := range words {
		if strings.HasPrefix(w, "-") {
			continue
		}
		next := cur.child(w)
		if next == nil {
			return cur.unknownCommand(w)
		}
		cur = next
	}
	return cur.writeHelp(c.OutOrStdout())
}

// distance is the Levenshtein distance between a and b.
func distance(a, b string) int {
	prev := make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(a); i++ {
		cur := make([]int, len(b)+1)
		cur[0] = i
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
		}
		prev = cur
	}
	return prev[len(b)]
}
