package cli

import (
	"flag"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"
)

// help writes the app's help: its summary, how to call it, its commands and
// its own flags. With Main set, how to call Main, what it does and its flags
// come before the commands. fs holds the app's own flags.
func (a *App) help(w io.Writer, fs *flag.FlagSet) {
	fmt.Fprintf(w, "%s\n\nUsage:\n", a.Summary)
	if a.Main != nil {
		fmt.Fprintf(w, "  %s [flags]\n", a.Main.call(a.Name))
	}
	fmt.Fprintf(w, "  %s <command> [arguments]\n", a.Name)
	if a.Main != nil {
		// fs may be the app's flags or Main's, so make one that has both.
		all := quietFlags(a.Name)
		a.Main.Setup(all)
		all.Bool("version", false, "print the version and exit")
		fmt.Fprintf(w, "\n%s\n", a.Main.Summary)
		writeFlags(w, all)
	}
	fmt.Fprint(w, "\nCommands:\n")
	tw := table(w)
	for _, c := range a.Commands {
		fmt.Fprintf(tw, "  %s\t%s\n", c.Name, c.Summary)
	}
	tw.Flush()
	fmt.Fprintf(w, "\nRun `%s <command> --help` for a command's arguments and flags.\n", a.Name)
	if a.Footer != "" {
		fmt.Fprintf(w, "\n%s\n", strings.TrimRight(a.Footer, "\n"))
	}
	if a.Main == nil {
		writeFlags(w, fs)
	}
}

// help writes a command's help: how to call it, what it does, and its flags.
func (c *Command) help(a *App, w io.Writer, fs *flag.FlagSet) {
	fmt.Fprintf(w, "Usage:\n  %s [flags]\n\n%s\n", c.call(a.Name+" "+c.Name), c.Summary)
	writeFlags(w, fs)
}

// call is how the command is called: name, then its arguments.
func (c *Command) call(name string) string {
	for i, arg := range c.Args {
		last := i == len(c.Args)-1
		if c.Optional && last {
			name += " [" + arg + "]"
		} else {
			name += " <" + arg + ">"
		}
		if c.Variadic && last {
			name += "..."
		}
	}
	return name
}

// writeFlags lists a flag set's flags, and --help, which every flag set has.
// A flag that takes a value shows the value's name, taken from a word in
// backquotes in its usage, as package flag does. A flag with no usage text is
// hidden: it works but isn't listed.
func writeFlags(w io.Writer, fs *flag.FlagSet) {
	fmt.Fprint(w, "\nFlags:\n")
	tw := table(w)
	fs.VisitAll(func(f *flag.Flag) {
		if f.Usage == "" {
			return
		}
		name, usage := flag.UnquoteUsage(f)
		if name != "" {
			name = " <" + name + ">"
		}
		fmt.Fprintf(tw, "  --%s%s\t%s\n", f.Name, name, usage)
	})
	fmt.Fprint(tw, "  --help\tshow this help\n")
	tw.Flush()
}

func table(w io.Writer) *tabwriter.Writer { return tabwriter.NewWriter(w, 0, 0, 3, ' ', 0) }
