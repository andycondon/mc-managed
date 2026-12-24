// Package cli runs a program made of commands, and of a main thing it may do
// without one: it parses flags and
// arguments, prints help generated from the commands' definitions, and turns
// a command's error into a message and an exit code.
//
// This module's programs use it. It knows nothing about any of them, and
// imports only the standard library and package suggest. If a program ever needs nested
// commands, shell completion or flags read from the environment, use
// github.com/urfave/cli rather than grow this.
//
// What it may import is a rule in .golangci.yml.
package cli

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/andycondon/mc-managed/internal/suggest"
)

// App is a program and its commands.
type App struct {
	Name     string // the program's name, such as mcsctl
	Version  string // printed by --version
	Summary  string // what the program does, shown at the top of its help
	Footer   string // shown after the list of commands, such as notes on configuration
	Commands []*Command
	// Main is what the program does when no command is named: it runs with all
	// the arguments unless the first one is a command's name, --version or
	// --help. It has no Name. nil means the program does nothing without a
	// command.
	Main *Command
	// NeedsCommand makes a run without a command a mistake, not a call for help. It
	// is for a program that other programs start, which read only its exit code.
	NeedsCommand bool
}

// Command is one of an app's commands.
type Command struct {
	Name    string
	Summary string   // one line, shown in the app's help and the command's
	Args    []string // the arguments it takes, by name, such as "record ID"
	// Variadic makes the last of Args take one or more values, such as
	// "words", instead of exactly one. Without it or Optional the command takes
	// exactly the arguments in Args. The action gets all the values in args.
	Variadic bool
	// Optional makes the last of Args one that may be left out. The action gets
	// the values given, so len(args) may be one less than len(Args). With
	// Variadic too, the last of Args takes any number of values, none included;
	// the ones before it are still required. Use it only when Args isn't empty;
	// nothing checks this.
	Optional bool
	// FlagsFirst stops reading flags at the first argument, so that a later one
	// may start with -, as a value to store may. Only -h and --help still ask for
	// help anywhere. A -- after the first argument is an argument like any other.
	FlagsFirst bool
	// Setup declares the command's flags and returns what it does. The
	// action reads the flags' values through the variables Setup made.
	Setup func(fs *flag.FlagSet) Action
}

// Action runs a command. args are the arguments that aren't flags, already
// checked against Command.Args.
type Action func(env *Env, args []string) error

// Env is where a command writes.
type Env struct {
	Stdout, Stderr io.Writer
	app            string
}

// Warnf writes a warning to Stderr, after the program's name.
func (e *Env) Warnf(format string, args ...any) {
	fmt.Fprintf(e.Stderr, "%s: warning: %s\n", e.app, fmt.Sprintf(format, args...))
}

// Notef writes a note to Stderr, after the program's name: something a command
// did that isn't a warning.
func (e *Env) Notef(format string, args ...any) {
	fmt.Fprintf(e.Stderr, "%s: %s\n", e.app, fmt.Sprintf(format, args...))
}

// ErrFailed makes Run exit with code 1 without printing anything more, for a
// command that has already said what went wrong.
var ErrFailed = errors.New("failed")

type usageError struct {
	msg string
	env bool // the mistake is in the environment, not the command line
}

func (e *usageError) Error() string { return e.msg }

// Usagef returns an error for a mistake in how the command was called. Run
// prints it with a pointer to the command's help, and exits with code 2.
func Usagef(format string, args ...any) error {
	return &usageError{msg: fmt.Sprintf(format, args...)}
}

// Envf returns an error for a mistake in the environment the command ran in,
// such as a bad variable. It exits with code 2 like Usagef, but doesn't point
// at the command's help, since nothing on the command line was wrong.
func Envf(format string, args ...any) error {
	return &usageError{msg: fmt.Sprintf(format, args...), env: true}
}

// Run runs the app with args (without the program's name) and returns the
// exit code: 0 for success, 1 when the command failed, 2 for a mistake in
// the arguments. Help asked for is written to stdout; mistakes and errors to
// stderr.
func (a *App) Run(args []string, stdout, stderr io.Writer) int {
	env := &Env{Stdout: stdout, Stderr: stderr, app: a.Name}
	if a.runsMain(args) {
		return a.exit(env, "", a.Main.run(a, env, args))
	}
	fs := quietFlags(a.Name)
	version := fs.Bool("version", false, "print the version and exit")
	switch err := fs.Parse(args); {
	case errors.Is(err, flag.ErrHelp):
		a.help(stdout, fs)
		return 0
	case err != nil:
		return a.exit(env, "", &usageError{msg: err.Error()})
	case *version:
		fmt.Fprintf(stdout, "%s %s\n", a.Name, a.Version)
		return 0
	case fs.NArg() == 0 && a.NeedsCommand:
		return a.exit(env, "", &usageError{msg: "no command was given, so nothing was done"})
	case fs.NArg() == 0:
		a.help(stdout, fs)
		return 0
	}
	name := fs.Arg(0)
	c := a.command(name)
	if c == nil {
		return a.exit(env, "", &usageError{msg: fmt.Sprintf("unknown command `%s`%s", name, suggest.Hint(suggest.Near(name, a.names())))})
	}
	return a.exit(env, c.Name, c.run(a, env, fs.Args()[1:]))
}

// runsMain reports whether args are for Main: it is set, and the first of
// them is neither a command's name nor one of the app's own flags.
func (a *App) runsMain(args []string) bool {
	if a.Main == nil {
		return false
	}
	if len(args) == 0 {
		return true
	}
	own := []string{"--version", "-version", "--help", "-help", "-h"}
	return a.command(args[0]) == nil && !slices.Contains(own, args[0])
}

func (c *Command) run(a *App, env *Env, args []string) error {
	fs := quietFlags(a.Name + " " + c.Name)
	action := c.Setup(fs)
	rest, err := c.parse(fs, args)
	if errors.Is(err, flag.ErrHelp) {
		if c == a.Main {
			a.help(env.Stdout, fs)
		} else {
			c.help(a, env.Stdout, fs)
		}
		return nil
	}
	if err != nil {
		return &usageError{msg: unknownFlagHint(fs, err)}
	}
	least := len(c.Args)
	if c.Optional {
		least--
	}
	if len(rest) < least || (len(rest) > len(c.Args) && !c.Variadic) {
		name, hint := c.Name, ""
		if c == a.Main {
			name = a.Name
			// A mistyped command is taken for Main's first argument.
			if len(rest) > len(c.Args) {
				hint = suggest.Hint(suggest.Near(rest[0], a.names()))
			}
		}
		return c.wrongCount(name, fs, len(rest), hint)
	}
	return action(env, rest)
}

// unknownFlagHint words a parse error. A flag nobody declared gets a
// suggestion when it is close to one that was.
func unknownFlagHint(fs *flag.FlagSet, err error) string {
	msg := err.Error()
	name, ok := strings.CutPrefix(msg, "flag provided but not defined: -")
	if !ok {
		return msg
	}
	names := []string{"--help"}
	fs.VisitAll(func(f *flag.Flag) { names = append(names, "--"+f.Name) })
	return msg + suggest.Hint(suggest.Near("--"+strings.TrimLeft(name, "-"), names))
}

// parse parses the command's flags, and returns its other arguments.
func (c *Command) parse(fs *flag.FlagSet, args []string) ([]string, error) {
	if !c.FlagsFirst {
		return parseInterspersed(fs, args)
	}
	if err := fs.Parse(args); err != nil {
		return nil, err
	}
	if slices.Contains(fs.Args(), "-h") || slices.Contains(fs.Args(), "--help") {
		return nil, flag.ErrHelp
	}
	return fs.Args(), nil
}

// parseInterspersed parses flags that may come before, between or after the
// other arguments, and returns the others. Everything after -- is an
// argument.
func parseInterspersed(fs *flag.FlagSet, args []string) ([]string, error) {
	var rest []string
	for {
		if err := fs.Parse(args); err != nil {
			return nil, err
		}
		left := fs.Args()
		if len(left) == 0 {
			return rest, nil
		}
		if used := len(args) - len(left); used > 0 && args[used-1] == "--" {
			return append(rest, left...), nil
		}
		rest, args = append(rest, left[0]), left[1:]
	}
}

// wrongCount says how many arguments the command takes, and ends with hint.
func (c *Command) wrongCount(name string, fs *flag.FlagSet, got int, hint string) error {
	var msg string
	switch {
	case len(c.Args) == 0:
		msg = name + " takes no arguments"
	case c.Optional && c.Variadic:
		msg = fmt.Sprintf("%s takes %d or more arguments: %s", name, len(c.Args)-1, strings.Join(c.Args, ", "))
	case c.Optional && len(c.Args) == 1:
		msg = name + " takes at most one " + c.Args[0]
	case c.Optional:
		msg = fmt.Sprintf("%s takes %d or %d arguments: %s", name, len(c.Args)-1, len(c.Args), strings.Join(c.Args, ", "))
	case c.Variadic && len(c.Args) == 1:
		msg = name + " takes one or more " + c.Args[0]
	case c.Variadic:
		msg = fmt.Sprintf("%s takes %d arguments, the last of them one or more: %s", name, len(c.Args), strings.Join(c.Args, ", "))
	case len(c.Args) == 1:
		msg = name + " takes one " + c.Args[0]
	default:
		msg = fmt.Sprintf("%s takes %d arguments: %s", name, len(c.Args), strings.Join(c.Args, ", "))
	}
	if got > len(c.Args) && !c.Variadic && takesValues(fs) {
		msg += " (quote a value that has spaces)"
	}
	return &usageError{msg: msg + hint}
}

// exit prints what err says, and returns the exit code for it. command is
// the command that ran, or "" for the app itself.
func (a *App) exit(env *Env, command string, err error) int {
	var usage *usageError
	switch {
	case err == nil:
		return 0
	case errors.As(err, &usage) && usage.env:
		fmt.Fprintf(env.Stderr, "%s: %s\n", a.Name, usage.msg)
		return 2
	case errors.As(err, &usage):
		see := a.Name
		if command != "" {
			see += " " + command
		}
		fmt.Fprintf(env.Stderr, "%s: %s; see `%s --help`\n", a.Name, usage.msg, see)
		return 2
	case errors.Is(err, ErrFailed):
		return 1
	default:
		fmt.Fprintf(env.Stderr, "%s: %v\n", a.Name, err)
		return 1
	}
}

func (a *App) command(name string) *Command {
	for _, c := range a.Commands {
		if c.Name == name {
			return c
		}
	}
	return nil
}

func (a *App) names() []string {
	var names []string
	for _, c := range a.Commands {
		names = append(names, c.Name)
	}
	return names
}

// quietFlags makes a flag set that reports errors only by returning them, so
// Run can word them.
func quietFlags(name string) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.Usage = func() {}
	return fs
}

func takesValues(fs *flag.FlagSet) bool {
	values := false
	fs.VisitAll(func(f *flag.Flag) {
		if name, _ := flag.UnquoteUsage(f); name != "" {
			values = true
		}
	})
	return values
}
