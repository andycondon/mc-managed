package cli

import (
	"bytes"
	"errors"
	"flag"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// greet is a small app with a command of each shape: no arguments, one
// argument with a flag that takes a value, and one that fails.
func greet(got *[]string) *App {
	return &App{
		Name:    "greet",
		Version: "1.2.3",
		Summary: "greet says hello.",
		Footer:  "Set GREETING to change the word.",
		Commands: []*Command{
			{
				Name:    "hello",
				Summary: "say hello to someone",
				Args:    []string{"name"},
				Setup: func(fs *flag.FlagSet) Action {
					times := fs.Int("times", 1, "say it `n` times")
					loud := fs.Bool("loud", false, "shout")
					return func(env *Env, args []string) error {
						*got = append(*got, args[0], strconv.Itoa(*times), strconv.FormatBool(*loud))
						return nil
					}
				},
			},
			{
				Name:    "wave",
				Summary: "wave",
				Setup:   func(*flag.FlagSet) Action { return func(*Env, []string) error { return nil } },
			},
			{
				Name:    "fail",
				Summary: "fail in each way",
				Args:    []string{"how"},
				Setup: func(*flag.FlagSet) Action {
					return func(env *Env, args []string) error {
						switch args[0] {
						case "usage":
							return Usagef("that's not how")
						case "note":
							env.Notef("did %s", "it")
							return nil
						case "quiet":
							env.Warnf("about to fail")
							return ErrFailed
						}
						return errors.New("it broke")
					}
				},
			},
		},
	}
}

func run(args ...string) (code int, got []string, stdout, stderr string) {
	var out, errb bytes.Buffer
	code = greet(&got).Run(args, &out, &errb)
	return code, got, out.String(), errb.String()
}

func TestFlagsAnywhere(t *testing.T) {
	for _, args := range [][]string{
		{"hello", "--times", "3", "--loud", "ann"},
		{"hello", "ann", "--times", "3", "--loud"},
		{"hello", "--loud", "ann", "--times=3"},
	} {
		if code, got, _, errOut := run(args...); code != 0 || !slices.Equal(got, []string{"ann", "3", "true"}) {
			t.Errorf("%v: exit %d, got %v, %s", args, code, got, errOut)
		}
	}
}

func TestEverythingAfterDoubleDashIsAnArgument(t *testing.T) {
	if code, got, _, errOut := run("hello", "--", "--loud"); code != 0 || !slices.Equal(got, []string{"--loud", "1", "false"}) {
		t.Errorf("exit %d, got %v, %s", code, got, errOut)
	}
}

func TestMistakes(t *testing.T) {
	for want, args := range map[string][]string{
		"greet: hello takes one name; see `greet hello --help`":                                 {"hello"},
		"greet: hello takes one name (quote a value that has spaces); see `greet hello --help`": {"hello", "ann", "lee"},
		"greet: wave takes no arguments; see `greet wave --help`":                               {"wave", "now"},
		"greet: flag provided but not defined: -nope; see `greet hello --help`":                 {"hello", "ann", "--nope"},
		"greet: flag provided but not defined: -nope; see `greet --help`":                       {"--nope"},
		"greet: unknown command `helo`; did you mean `hello`?; see `greet --help`":              {"helo"},
		"greet: that's not how; see `greet fail --help`":                                        {"fail", "usage"},
	} {
		code, got, out, errOut := run(args...)
		if code != 2 || errOut != want+"\n" || out != "" || got != nil {
			t.Errorf("%v: exit %d, stdout %q, stderr %q", args, code, out, errOut)
		}
	}
}

func TestAnAppThatNeedsACommandRunsTheOneThatIsNamed(t *testing.T) {
	needs := func(args ...string) (code int, got []string, stdout, stderr string) {
		var out, errb bytes.Buffer
		app := greet(&got)
		app.NeedsCommand = true
		code = app.Run(args, &out, &errb)
		return code, got, out.String(), errb.String()
	}
	if code, got, _, errOut := needs("hello", "ann"); code != 0 || !slices.Equal(got, []string{"ann", "1", "false"}) {
		t.Errorf("with a command: exit %d, got %v, %s", code, got, errOut)
	}
	want := "greet: no command was given, so nothing was done; see `greet --help`\n"
	if code, got, out, errOut := needs(); code != 2 || got != nil || out != "" || errOut != want {
		t.Errorf("without a command: exit %d, got %v, stdout %q, stderr %q, want exit 2 and %q", code, got, out, errOut, want)
	}
}

func TestFailures(t *testing.T) {
	if code, _, _, errOut := run("fail", "error"); code != 1 || errOut != "greet: it broke\n" {
		t.Errorf("an error: exit %d, %q", code, errOut)
	}
	if code, _, _, errOut := run("fail", "quiet"); code != 1 || errOut != "greet: warning: about to fail\n" {
		t.Errorf("ErrFailed: exit %d, %q", code, errOut)
	}
}

func TestNotefWritesAfterTheProgramName(t *testing.T) {
	if code, _, out, errOut := run("fail", "note"); code != 0 || out != "" || errOut != "greet: did it\n" {
		t.Errorf("exit %d, stdout %q, stderr %q", code, out, errOut)
	}
}

func TestVersion(t *testing.T) {
	if code, _, out, _ := run("--version"); code != 0 || out != "greet 1.2.3\n" {
		t.Errorf("exit %d, %q", code, out)
	}
}

const appHelp = "greet says hello.\n\nUsage:\n  greet <command> [arguments]\n\nCommands:\n" +
	"  hello   say hello to someone\n" +
	"  wave    wave\n" +
	"  fail    fail in each way\n" +
	"\nRun `greet <command> --help` for a command's arguments and flags.\n" +
	"\nSet GREETING to change the word.\n" +
	"\nFlags:\n" +
	"  --version   print the version and exit\n" +
	"  --help      show this help\n"

const helloHelp = "Usage:\n  greet hello <name> [flags]\n\nsay hello to someone\n" +
	"\nFlags:\n" +
	"  --loud        shout\n" +
	"  --times <n>   say it n times\n" +
	"  --help        show this help\n"

func TestHelp(t *testing.T) {
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"--help"}, appHelp},
		{nil, appHelp},
		{[]string{"hello", "--help"}, helloHelp},
		{[]string{"hello", "ann", "-h"}, helloHelp},
	} {
		if code, got, out, errOut := run(tc.args...); code != 0 || out != tc.want || errOut != "" || got != nil {
			t.Errorf("%v: exit %d, stderr %q, stdout:\n%s", tc.args, code, errOut, out)
		}
	}
}

// echo has a command that takes one or more words, and one that takes a
// name and then one or more words.
func echo(got *[]string) *App {
	setup := func(*flag.FlagSet) Action {
		return func(_ *Env, args []string) error { *got = append(*got, args...); return nil }
	}
	return &App{
		Name:    "echo",
		Version: "1",
		Summary: "echo repeats.",
		Commands: []*Command{
			{Name: "say", Summary: "say words", Args: []string{"words"}, Variadic: true, Setup: setup},
			{Name: "tell", Summary: "tell someone words", Args: []string{"name", "words"}, Variadic: true, Setup: setup},
		},
	}
}

func runEcho(args ...string) (code int, got []string, stdout, stderr string) {
	var out, errb bytes.Buffer
	code = echo(&got).Run(args, &out, &errb)
	return code, got, out.String(), errb.String()
}

func TestVariadicTakesOneOrMore(t *testing.T) {
	if code, got, _, _ := runEcho("say", "a"); code != 0 || !slices.Equal(got, []string{"a"}) {
		t.Errorf("one word: exit %d, got %v", code, got)
	}
	if code, got, _, _ := runEcho("say", "a", "b", "c"); code != 0 || !slices.Equal(got, []string{"a", "b", "c"}) {
		t.Errorf("exit %d, got %v", code, got)
	}
	if code, got, _, _ := runEcho("tell", "ann", "x", "y"); code != 0 || !slices.Equal(got, []string{"ann", "x", "y"}) {
		t.Errorf("exit %d, got %v", code, got)
	}
}

func TestVariadicNeedsAtLeastOne(t *testing.T) {
	for want, args := range map[string][]string{
		"echo: say takes one or more words; see `echo say --help`":                                        {"say"},
		"echo: tell takes 2 arguments, the last of them one or more: name, words; see `echo tell --help`": {"tell", "ann"},
	} {
		if code, got, out, errOut := runEcho(args...); code != 2 || errOut != want+"\n" || out != "" || got != nil {
			t.Errorf("%v: exit %d, stdout %q, stderr %q", args, code, out, errOut)
		}
	}
}

func TestVariadicHelpShowsTheRepeat(t *testing.T) {
	_, _, out, _ := runEcho("say", "--help")
	if !strings.Contains(out, "echo say <words>...") {
		t.Errorf("help:\n%s", out)
	}
}

// ---- an optional last argument ----

// maybe has a command whose last argument may be left out, and one with two
// arguments where the second may be. The action records what it was given.
func maybe(got *[]string) *App {
	setup := func(*flag.FlagSet) Action {
		return func(_ *Env, args []string) error { *got = append(*got, args...); return nil }
	}
	return &App{
		Name:    "maybe",
		Version: "1",
		Summary: "maybe asks.",
		Commands: []*Command{
			{Name: "nap", Summary: "nap for someone", Args: []string{"name"}, Optional: true, Setup: setup},
			{Name: "call", Summary: "call someone", Args: []string{"who", "when"}, Optional: true, Setup: setup},
		},
	}
}

func runMaybe(args ...string) (code int, got []string, stdout, stderr string) {
	var out, errb bytes.Buffer
	code = maybe(&got).Run(args, &out, &errb)
	return code, got, out.String(), errb.String()
}

func TestOptionalMayBeLeftOut(t *testing.T) {
	if code, got, _, _ := runMaybe("nap"); code != 0 || got != nil {
		t.Errorf("no argument: exit %d, got %v", code, got)
	}
	if code, got, _, _ := runMaybe("nap", "ann"); code != 0 || !slices.Equal(got, []string{"ann"}) {
		t.Errorf("one argument: exit %d, got %v", code, got)
	}
	if code, got, _, _ := runMaybe("call", "bo"); code != 0 || !slices.Equal(got, []string{"bo"}) {
		t.Errorf("first of two: exit %d, got %v", code, got)
	}
	if code, got, _, _ := runMaybe("call", "bo", "noon"); code != 0 || !slices.Equal(got, []string{"bo", "noon"}) {
		t.Errorf("both: exit %d, got %v", code, got)
	}
}

func TestOptionalRefusesAWrongCount(t *testing.T) {
	for want, args := range map[string][]string{
		"maybe: nap takes at most one name; see `maybe nap --help`":              {"nap", "a", "b"},
		"maybe: call takes 1 or 2 arguments: who, when; see `maybe call --help`": {"call"},
	} {
		if code, got, out, errOut := runMaybe(args...); code != 2 || errOut != want+"\n" || out != "" || got != nil {
			t.Errorf("%v: exit %d, stdout %q, stderr %q", args, code, out, errOut)
		}
	}
}

func TestOptionalHelpShowsBrackets(t *testing.T) {
	_, _, out, _ := runMaybe("nap", "--help")
	if !strings.Contains(out, "maybe nap [name] [flags]") {
		t.Errorf("nap help:\n%s", out)
	}
	_, _, out, _ = runMaybe("call", "--help")
	if !strings.Contains(out, "maybe call <who> [when] [flags]") {
		t.Errorf("call help:\n%s", out)
	}
}

func TestUnknownFlagSuggestsTheNearestOne(t *testing.T) {
	code, _, _, stderr := run("hello", "ann", "--tiems", "2")
	if code != 2 || !strings.Contains(stderr, "did you mean") {
		t.Errorf("exit %d, stderr %q", code, stderr)
	}
}

func TestOptionalAndVariadicTakesAnyNumber(t *testing.T) {
	var got []string
	app := &App{Name: "bag", Version: "1", Summary: "bag holds things.", Commands: []*Command{{
		Name: "put", Summary: "put things in", Args: []string{"things"}, Optional: true, Variadic: true,
		Setup: func(*flag.FlagSet) Action {
			return func(_ *Env, args []string) error { got = args; return nil }
		},
	}}}
	for _, want := range [][]string{nil, {"a"}, {"a", "b", "c"}} {
		var out, errb bytes.Buffer
		if code := app.Run(append([]string{"put"}, want...), &out, &errb); code != 0 || !slices.Equal(got, want) {
			t.Errorf("%v: exit %d, got %v, stderr %q", want, code, got, errb.String())
		}
	}
}

func TestOptionalAndVariadicAfterARequiredArgument(t *testing.T) {
	var got []string
	app := &App{Name: "bag", Version: "1", Summary: "bag holds things.", Commands: []*Command{{
		Name: "put", Summary: "put things in a box", Args: []string{"box", "things"}, Optional: true, Variadic: true,
		Setup: func(*flag.FlagSet) Action {
			return func(_ *Env, args []string) error { got = args; return nil }
		},
	}}}
	for _, want := range [][]string{{"b"}, {"b", "1"}, {"b", "1", "2", "3"}} {
		var out, errb bytes.Buffer
		if code := app.Run(append([]string{"put"}, want...), &out, &errb); code != 0 || !slices.Equal(got, want) {
			t.Errorf("%v: exit %d, got %v, stderr %q", want, code, got, errb.String())
		}
	}
	var out, errb bytes.Buffer
	want := "bag: put takes 1 or more arguments: box, things; see `bag put --help`\n"
	if code := app.Run([]string{"put"}, &out, &errb); code != 2 || out.String() != "" || errb.String() != want {
		t.Errorf("no box: exit %d, stdout %q, stderr %q, want %q", code, out.String(), errb.String(), want)
	}
	out.Reset()
	if app.Run([]string{"put", "--help"}, &out, &errb); !strings.Contains(out.String(), "bag put <box> [things]... [flags]") {
		t.Errorf("help:\n%s", out.String())
	}
}

func TestFlagsFirstLeavesLaterDashesToTheArguments(t *testing.T) {
	var got []string
	var loud *bool
	app := &App{Name: "bag", Version: "1", Summary: "bag holds things.", Commands: []*Command{{
		Name: "put", Summary: "put things in", Args: []string{"things"}, Variadic: true, FlagsFirst: true,
		Setup: func(fs *flag.FlagSet) Action {
			loud = fs.Bool("loud", false, "shout")
			return func(_ *Env, args []string) error { got = args; return nil }
		},
	}}}
	var out, errb bytes.Buffer
	if code := app.Run([]string{"put", "--loud", "a", "-1d", "--loud"}, &out, &errb); code != 0 || !*loud || !slices.Equal(got, []string{"a", "-1d", "--loud"}) {
		t.Errorf("exit %d, loud %v, got %v, stderr %q", code, *loud, got, errb.String())
	}
	if code := app.Run([]string{"put", "--nope", "a"}, &out, &errb); code != 2 {
		t.Errorf("an unknown flag first: exit %d", code)
	}
	for _, help := range []string{"-h", "--help"} {
		got = nil
		out.Reset()
		if code := app.Run([]string{"put", "a", help}, &out, &errb); code != 0 || got != nil || !strings.Contains(out.String(), "bag put <things>...") {
			t.Errorf("%s: exit %d, got %v, stdout %q", help, code, got, out.String())
		}
	}
}

// ---- a main thing, done without a command's name ----

// play has a Main that takes an optional pack and a --try flag, and a command.
func play(got *[]string) *App {
	return &App{
		Name:    "play",
		Version: "1",
		Summary: "play plays.",
		Main: &Command{
			Summary:  "Start a pack's game.",
			Args:     []string{"pack"},
			Optional: true,
			Setup: func(fs *flag.FlagSet) Action {
				try := fs.String("try", "", "try `file`")
				return func(_ *Env, args []string) error {
					*got = append(append(*got, "main", *try), args...)
					return nil
				}
			},
		},
		Commands: []*Command{{
			Name: "add", Summary: "add a file", Args: []string{"file"},
			Setup: func(*flag.FlagSet) Action {
				return func(_ *Env, args []string) error { *got = append(append(*got, "add"), args...); return nil }
			},
		}},
	}
}

func runPlay(args ...string) (code int, got []string, stdout, stderr string) {
	var out, errb bytes.Buffer
	code = play(&got).Run(args, &out, &errb)
	return code, got, out.String(), errb.String()
}

func TestMainRunsWhenNoCommandIsNamed(t *testing.T) {
	for _, tc := range []struct{ args, want []string }{
		{nil, []string{"main", ""}},
		{[]string{"shaders"}, []string{"main", "", "shaders"}},
		{[]string{"--try", "f", "shaders"}, []string{"main", "f", "shaders"}},
		{[]string{"shaders", "--try", "f"}, []string{"main", "f", "shaders"}},
		{[]string{"--", "add"}, []string{"main", "", "add"}},
		{[]string{"add", "f"}, []string{"add", "f"}},
	} {
		if code, got, _, errOut := runPlay(tc.args...); code != 0 || !slices.Equal(got, tc.want) {
			t.Errorf("%v: exit %d, got %v, %s", tc.args, code, got, errOut)
		}
	}
}

func TestMainMistakesPointAtTheAppsHelp(t *testing.T) {
	for want, args := range map[string][]string{
		"play: play takes at most one pack (quote a value that has spaces); see `play --help`":                      {"a", "b"},
		"play: play takes at most one pack (quote a value that has spaces); did you mean `add`?; see `play --help`": {"ad", "x"},
		"play: flag provided but not defined: -nope; see `play --help`":                                             {"--nope"},
		"play: flag provided but not defined: -nope; see `play add --help`":                                         {"add", "--nope"},
	} {
		if code, got, out, errOut := runPlay(args...); code != 2 || errOut != want+"\n" || out != "" || got != nil {
			t.Errorf("%v: exit %d, stdout %q, stderr %q", args, code, out, errOut)
		}
	}
}

func TestHelpWithMain(t *testing.T) {
	const want = "play plays.\n\nUsage:\n  play [pack] [flags]\n  play <command> [arguments]\n" +
		"\nStart a pack's game.\n" +
		"\nFlags:\n" +
		"  --try <file>   try file\n" +
		"  --version      print the version and exit\n" +
		"  --help         show this help\n" +
		"\nCommands:\n" +
		"  add   add a file\n" +
		"\nRun `play <command> --help` for a command's arguments and flags.\n"
	for _, args := range [][]string{{"--help"}, {"-h"}, {"shaders", "--help"}, {"--try", "f", "-h"}} {
		if code, got, out, errOut := runPlay(args...); code != 0 || out != want || errOut != "" || got != nil {
			t.Errorf("%v: exit %d, stderr %q, stdout:\n%s", args, code, errOut, out)
		}
	}
	if code, got, out, _ := runPlay("--version"); code != 0 || out != "play 1\n" || got != nil {
		t.Errorf("--version: exit %d, %q", code, out)
	}
}
