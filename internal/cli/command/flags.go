package command

import (
	"flag"
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"
)

// FlagSet holds the flags of one command. It stores them in a standard library flag.FlagSet and
// adds one-letter shorthands and "was this flag set" tracking.
type FlagSet struct {
	set      *flag.FlagSet
	short    map[string]string // shorthand letter -> flag name
	changed  map[string]bool
	required map[string]bool
}

func newFlagSet() *FlagSet {
	set := flag.NewFlagSet("", flag.ContinueOnError)
	set.SetOutput(io.Discard)
	return &FlagSet{
		set:      set,
		short:    map[string]string{},
		changed:  map[string]bool{},
		required: map[string]bool{},
	}
}

// StringVar defines a string flag.
func (f *FlagSet) StringVar(p *string, name, value, usage string) {
	f.StringVarP(p, name, "", value, usage)
}

// StringVarP defines a string flag with a one-letter shorthand ("" for none).
func (f *FlagSet) StringVarP(p *string, name, short, value, usage string) {
	f.set.StringVar(p, name, value, usage)
	f.addShort(name, short)
}

// BoolVar defines a bool flag. It takes no separate value: --name or --name=false.
func (f *FlagSet) BoolVar(p *bool, name string, value bool, usage string) {
	f.set.BoolVar(p, name, value, usage)
}

// IntVar defines an int flag.
func (f *FlagSet) IntVar(p *int, name string, value int, usage string) {
	f.set.IntVar(p, name, value, usage)
}

// Int64Var defines an int64 flag.
func (f *FlagSet) Int64Var(p *int64, name string, value int64, usage string) {
	f.set.Int64Var(p, name, value, usage)
}

// StringArrayVar defines a repeatable string flag: each use adds one value.
func (f *FlagSet) StringArrayVar(p *[]string, name string, value []string, usage string) {
	*p = value
	f.set.Var(&sliceValue{p: p}, name, usage)
}

// StringSliceVar defines a repeatable string flag whose values are also split at commas.
func (f *FlagSet) StringSliceVar(p *[]string, name string, value []string, usage string) {
	*p = value
	f.set.Var(&sliceValue{p: p, split: true}, name, usage)
}

// Changed reports whether the flag was set on the command line.
func (f *FlagSet) Changed(name string) bool { return f.changed[name] }

func (f *FlagSet) addShort(name, short string) {
	if short == "" {
		return
	}
	if len(short) != 1 {
		panic(fmt.Sprintf("command: shorthand %q of flag %q must be one letter", short, name))
	}
	if other, dup := f.short[short]; dup {
		panic(fmt.Sprintf("command: shorthand -%s is used by --%s and --%s", short, other, name))
	}
	f.short[short] = name
}

func (f *FlagSet) lookup(name string) *flag.Flag { return f.set.Lookup(name) }

func (f *FlagSet) lookupShort(letter string) *flag.Flag {
	if name, ok := f.short[letter]; ok {
		return f.set.Lookup(name)
	}
	return nil
}

func (f *FlagSet) shortOf(name string) string {
	for s, n := range f.short {
		if n == name {
			return s
		}
	}
	return ""
}

func (f *FlagSet) assign(fl *flag.Flag, value string) error {
	if err := fl.Value.Set(value); err != nil {
		return fmt.Errorf("invalid argument %q for --%s: %w", value, fl.Name, err)
	}
	f.changed[fl.Name] = true
	return nil
}

// sorted returns the flags by name.
func (f *FlagSet) sorted() []*flag.Flag {
	var all []*flag.Flag
	f.set.VisitAll(func(fl *flag.Flag) { all = append(all, fl) })
	sort.Slice(all, func(i, j int) bool { return all[i].Name < all[j].Name })
	return all
}

func isBool(fl *flag.Flag) bool {
	b, ok := fl.Value.(interface{ IsBoolFlag() bool })
	return ok && b.IsBoolFlag()
}

// sliceValue is a repeatable string flag. The first use replaces the default.
type sliceValue struct {
	p       *[]string
	split   bool
	changed bool
}

func (v *sliceValue) String() string {
	if v == nil || v.p == nil {
		return ""
	}
	return strings.Join(*v.p, ",")
}

func (v *sliceValue) Set(s string) error {
	if !v.changed {
		*v.p = nil
		v.changed = true
	}
	if v.split {
		for _, part := range strings.Split(s, ",") {
			if part = strings.TrimSpace(part); part != "" {
				*v.p = append(*v.p, part)
			}
		}
		return nil
	}
	*v.p = append(*v.p, s)
	return nil
}

// typeName is the placeholder shown after a flag in help.
func typeName(fl *flag.Flag) string {
	switch fl.Value.(type) {
	case *sliceValue:
		if fl.Value.(*sliceValue).split {
			return "strings"
		}
		return "stringArray"
	}
	name, _ := flag.UnquoteUsage(fl)
	return name
}

// defaultText is the "(default …)" suffix, empty for zero values.
func defaultText(fl *flag.Flag) string {
	switch fl.DefValue {
	case "", "0", "false":
		return ""
	}
	if _, err := strconv.ParseInt(fl.DefValue, 10, 64); err == nil || isBool(fl) {
		return " (default " + fl.DefValue + ")"
	}
	return " (default " + strconv.Quote(fl.DefValue) + ")"
}
