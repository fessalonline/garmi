package command

import (
	"fmt"
	"io"
	"sort"
	"strings"
)

// useLine is "garmi generate app <name> [flags]".
func (c *Command) useLine() string {
	_, args, _ := strings.Cut(strings.TrimSpace(c.Use), " ")
	line := c.CommandPath()
	if args != "" {
		line += " " + args
	}
	if len(c.localFlags()) > 0 || len(c.inheritedFlags()) > 0 {
		line += " [flags]"
	}
	return line
}

func (c *Command) localFlags() []flagLine {
	var out []flagLine
	for _, fs := range []*FlagSet{c.flags, c.pflags} {
		out = append(out, lines(fs)...)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].name < out[j].name })
	return out
}

func (c *Command) inheritedFlags() []flagLine {
	var out []flagLine
	for p := c.parent; p != nil; p = p.parent {
		out = append(out, lines(p.pflags)...)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].name < out[j].name })
	return out
}

type flagLine struct{ name, left, usage string }

func lines(fs *FlagSet) []flagLine {
	if fs == nil {
		return nil
	}
	var out []flagLine
	for _, fl := range fs.sorted() {
		left := "      --" + fl.Name
		if s := fs.shortOf(fl.Name); s != "" {
			left = "  -" + s + ", --" + fl.Name
		}
		if t := typeName(fl); t != "" {
			left += " " + t
		}
		out = append(out, flagLine{fl.Name, left, fl.Usage + defaultText(fl)})
	}
	return out
}

func writeColumns(w io.Writer, heading string, rows [][2]string, indent string) {
	if len(rows) == 0 {
		return
	}
	width := 0
	for _, r := range rows {
		width = max(width, len(r[0]))
	}
	fmt.Fprintf(w, "\n%s:\n", heading)
	for _, r := range rows {
		fmt.Fprintf(w, "%s%-*s   %s\n", indent, width, r[0], r[1])
	}
}

func flagRows(fl []flagLine) [][2]string {
	rows := make([][2]string, len(fl))
	for i, f := range fl {
		rows[i] = [2]string{f.left, f.usage}
	}
	return rows
}

// writeHelp prints usage, subcommands and flags.
func (c *Command) writeHelp(w io.Writer) error {
	var b strings.Builder
	desc := c.Long
	if desc == "" {
		desc = c.Short
	}
	if desc != "" {
		b.WriteString(strings.TrimRight(desc, "\n") + "\n\n")
	}
	b.WriteString("Usage:\n")
	if c.RunE != nil {
		b.WriteString("  " + c.useLine() + "\n")
	}
	if len(c.children) > 0 {
		b.WriteString("  " + c.CommandPath() + " [command]\n")
	}
	if len(c.Aliases) > 0 {
		b.WriteString("\nAliases:\n  " + strings.Join(append([]string{c.Name()}, c.Aliases...), ", ") + "\n")
	}
	if c.Example != "" {
		b.WriteString("\nExamples:\n" + strings.TrimRight(c.Example, "\n") + "\n")
	}
	if len(c.children) > 0 {
		var rows [][2]string
		for _, s := range c.children {
			rows = append(rows, [2]string{s.Name(), s.Short})
		}
		if c.parent == nil {
			rows = append(rows, [2]string{"help", "Help about any command"})
		}
		sort.Slice(rows, func(i, j int) bool { return rows[i][0] < rows[j][0] })
		writeColumns(&b, "Available Commands", rows, "  ")
	}
	writeColumns(&b, "Flags", flagRows(c.localFlags()), "")
	writeColumns(&b, "Global Flags", flagRows(c.inheritedFlags()), "")
	if len(c.children) > 0 {
		fmt.Fprintf(&b, "\nUse \"%s [command] --help\" for more information about a command.\n", c.CommandPath())
	}
	_, err := io.WriteString(w, b.String())
	return err
}
