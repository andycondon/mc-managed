package test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"unicode"
)

const troubleshooting = "docs/runbooks/troubleshooting.md"

// The names by which the source of a warning or a failure is found. A message
// built in another way isn't seen: one passed to a function under another name,
// one added to with +=, or one only printed. A warning or a failure with a code
// is seen by its code however its message is built.
var (
	codeTypes    = []string{"WarningID", "Failure"}
	messageCalls = []string{"errors.New", "fmt.Errorf"}
	messageFuncs = []string{"refuse", "warn", "note", "Unreached", "Unknown", "Envf", "Warnf"}
	messageLists = []string{"problems"}
	returning    = []string{"why", "Why", "storeText", "Said", "mistakeAt"}
	messageTypes = []string{"wire.Warning", "Waiting", "NotTold", "codeError", "JobError"}
)

// explained lists the folders whose warnings and failures need an entry. A name
// ending in /... takes the folders below it too.
var explained = []string{"cmd/mcs-guard", "cmd/mcplay", "cmd/mcsctl", "internal/guard/...", "internal/mcsctl/...", "internal/mcplay/...", "internal/*"}

// neverShown holds the messages that nobody is shown, each with why.
var neverShown = map[string]string{
	"the store wasn't asked for its backups": "status.ErrStoreNotAsked only keeps the store out of a report",
	"in":                                     "it joins \"there is no world\", which has an entry, to the world's folder",
	"the host can't be reached":              "report.ErrUnreached is only compared with; only why it was is printed",
	"how the job went isn't known":           "job.ErrUnknown is only compared with; only why it isn't known is printed",
	"no answer in time":                      "host's errSlow is always replaced by a message of its own",
	"there is no such job":                   "host's errNoJob is replaced by what RunJob says",
	"no stable version":                      "release.ErrNoVersion is replaced by the plan's own message",
}

// report is a warning or a failure that the source can report.
type report struct {
	text string // a code, or a message in its normal form
	code bool
	file string
	line int
}

// collect returns what one file of Go source can report.
func collect(t *testing.T, name, source string) []report {
	t.Helper()
	set := token.NewFileSet()
	file, err := parser.ParseFile(set, name, source, 0)
	if err != nil {
		t.Fatal(err)
	}
	var found []report
	seen := map[token.Pos]bool{}
	add := func(at token.Pos, value string, code bool) {
		if seen[at] {
			return
		}
		seen[at] = true
		texts := []string{value}
		if !code {
			texts = normal(value)
		}
		for _, one := range texts {
			found = append(found, report{text: one, code: code, file: name, line: set.Position(at).Line})
		}
	}
	// messages adds each message anywhere in a node.
	var messages func(ast.Node)
	messages = func(node ast.Node) {
		ast.Inspect(node, func(n ast.Node) bool {
			expression, ok := n.(ast.Expr)
			if !ok {
				return true
			}
			var value strings.Builder
			var others []ast.Expr
			literal := false
			for _, part := range parts(expression) {
				if s, ok := stringLiteral(part); ok {
					value.WriteString(s)
					literal = true
				} else {
					value.WriteString("…")
					others = append(others, part)
				}
			}
			if !literal {
				return true
			}
			add(expression.Pos(), value.String(), false)
			for _, other := range others {
				messages(other)
			}
			return false
		})
	}
	ast.Inspect(file, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.ValueSpec:
			if n.Type != nil && slices.Contains(codeTypes, last(nameOf(n.Type))) {
				for _, value := range n.Values {
					if s, ok := stringLiteral(value); ok {
						add(value.Pos(), s, true)
					}
				}
			}
		case *ast.CallExpr:
			called := nameOf(n.Fun)
			switch {
			case slices.Contains(messageCalls, called) || slices.Contains(messageFuncs, last(called)):
				for _, argument := range n.Args {
					messages(argument)
				}
			case called == "append" && len(n.Args) > 1 && slices.Contains(messageLists, last(nameOf(n.Args[0]))):
				for _, argument := range n.Args[1:] {
					messages(argument)
				}
			}
		case *ast.FuncDecl:
			if n.Body == nil || !slices.Contains(returning, n.Name.Name) && (n.Recv == nil || n.Name.Name != "Error") {
				return true
			}
			ast.Inspect(n.Body, func(inner ast.Node) bool {
				if returned, ok := inner.(*ast.ReturnStmt); ok {
					for _, result := range returned.Results {
						messages(result)
					}
				}
				return true
			})
		case *ast.CompositeLit:
			kind := n.Type
			if list, ok := kind.(*ast.ArrayType); ok {
				kind = list.Elt
			}
			called := nameOf(kind)
			if file.Name.Name == "wire" && called == "Warning" {
				called = "wire.Warning"
			}
			if slices.Contains(messageTypes, called) || slices.Contains(messageTypes, last(called)) {
				for _, element := range n.Elts {
					messages(element)
				}
			}
		}
		return true
	})
	return found
}

// nameOf is a name as it is written, such as warn or errors.New.
func nameOf(e ast.Expr) string {
	switch e := e.(type) {
	case *ast.Ident:
		return e.Name
	case *ast.SelectorExpr:
		return nameOf(e.X) + "." + e.Sel.Name
	}
	return ""
}

func last(name string) string {
	return name[strings.LastIndex(name, ".")+1:]
}

// parts splits an expression at each +.
func parts(e ast.Expr) []ast.Expr {
	switch e := e.(type) {
	case *ast.ParenExpr:
		return parts(e.X)
	case *ast.BinaryExpr:
		if e.Op == token.ADD {
			return append(parts(e.X), parts(e.Y)...)
		}
	}
	return []ast.Expr{e}
}

func stringLiteral(e ast.Expr) (string, bool) {
	literal, ok := e.(*ast.BasicLit)
	if !ok || literal.Kind != token.STRING {
		return "", false
	}
	value, err := strconv.Unquote(literal.Value)
	return value, err == nil
}

var verb = regexp.MustCompile(`%[-+# 0]*[0-9*]*(\.[0-9*]+)?[a-zA-Z%]`)

// normal is the form in which messages and the page's lines are compared: what
// changes is …, each line stands alone, and the ends carry no punctuation. What
// has no letters left is dropped.
func normal(message string) []string {
	message = verb.ReplaceAllStringFunc(message, func(v string) string {
		if v == "%%" {
			return "%"
		}
		return "…"
	})
	var lines []string
	for line := range strings.SplitSeq(message, "\n") {
		for {
			cut := strings.TrimPrefix(strings.Trim(line, " …:;."), "- ")
			if cut == line {
				break
			}
			line = cut
		}
		if strings.ContainsFunc(line, unicode.IsLetter) {
			lines = append(lines, line)
		}
	}
	return lines
}

// sources returns what the Go files of the folders can report. Tests, the
// packages that help them and internal/cli, whose mistakes on the command line
// point at the command's help, are left out unless everything is asked for.
func sources(t *testing.T, folders []string, everything bool) []report {
	t.Helper()
	var found []report
	for _, folder := range folders {
		folder, deep := strings.CutSuffix(folder, "/...")
		tops := []string{folder}
		if parent, each := strings.CutSuffix(folder, "/*"); each {
			matched, err := filepath.Glob(filepath.Join(root, parent, "*"))
			if err != nil {
				t.Fatal(err)
			}
			tops = tops[:0]
			for _, m := range matched {
				tops = append(tops, strings.TrimPrefix(filepath.ToSlash(m), root+"/"))
			}
		}
		for _, top := range tops {
			start := filepath.Join(root, top)
			err := filepath.WalkDir(start, func(path string, entry fs.DirEntry, err error) error {
				if err != nil {
					return err
				}
				name := strings.TrimPrefix(filepath.ToSlash(path), root+"/")
				if entry.IsDir() {
					left := !everything && (name == "internal/cli" || strings.HasSuffix(name, "test"))
					if left || path != start && !deep {
						return filepath.SkipDir
					}
					return nil
				}
				if strings.HasSuffix(name, ".go") && !strings.HasSuffix(name, "_test.go") {
					found = append(found, collect(t, name, text(t, name))...)
				}
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
		}
	}
	return found
}

// entry is one ### entry of the runbook.
type entry struct {
	heading string
	group   string   // the ## heading it is under
	body    []string // the lines under the heading
}

func entries(page string) []entry {
	var all []entry
	group, open := "", false
	for line := range strings.SplitSeq(page, "\n") {
		if title, ok := strings.CutPrefix(line, "## "); ok {
			group, open = title, false
		} else if title, ok := strings.CutPrefix(line, "### "); ok {
			all, open = append(all, entry{heading: title, group: group}), true
		} else if open {
			all[len(all)-1].body = append(all[len(all)-1].body, line)
		}
	}
	return all
}

var backquoted = regexp.MustCompile("`([^`]+)`")

// codes are the codes an entry's heading names.
func (e entry) codes() []string {
	var codes []string
	for _, found := range backquoted.FindAllStringSubmatch(e.heading, -1) {
		codes = append(codes, found[1])
	}
	return codes
}

// messages are the lines of the entry's text block.
func (e entry) messages() []string {
	var lines []string
	in := false
	for _, line := range e.body {
		switch {
		case !in && line == "```text":
			in = true
		case in && line == "```":
			return lines
		case in:
			lines = append(lines, line)
		}
	}
	return lines
}

// unexplained names each code that no heading of the page has, and each message
// that no text block has.
func unexplained(found []report, page string) []string {
	codes, messages := map[string]bool{}, map[string]bool{}
	for _, e := range entries(page) {
		for _, code := range e.codes() {
			codes[code] = true
		}
		for _, line := range e.messages() {
			for _, one := range normal(line) {
				messages[one] = true
			}
		}
	}
	var missing []string
	for _, r := range found {
		at := r.file + ":" + strconv.Itoa(r.line)
		switch {
		case r.code && !codes[r.text]:
			missing = append(missing, at+": no heading has the code `"+r.text+"`")
		case !r.code && !messages[r.text] && neverShown[r.text] == "":
			missing = append(missing, at+": no entry has the message "+strconv.Quote(r.text))
		}
	}
	return missing
}

// byHand lists the files whose printed lines have entries although no rule
// collects them, so any literal of theirs may stand on the page.
var byHand = []string{"cmd/mcsctl/status.go", "internal/mcsctl/report/report.go"}

func TestEachWarningAndFailureHasAnEntry(t *testing.T) {
	page := text(t, troubleshooting)
	for _, missing := range unexplained(sources(t, explained, false), page) {
		t.Errorf("%s: %s", troubleshooting, missing)
	}
	reported := map[string]bool{}
	for _, r := range sources(t, []string{"cmd/...", "internal/..."}, true) {
		if !r.code {
			reported[r.text] = true
		}
	}
	for _, name := range byHand {
		file, err := parser.ParseFile(token.NewFileSet(), name, text(t, name), 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(file, func(n ast.Node) bool {
			if e, ok := n.(ast.Expr); ok {
				if s, ok := stringLiteral(e); ok {
					for _, one := range normal(s) {
						reported[one] = true
					}
				}
			}
			return true
		})
	}
	for _, e := range entries(page) {
		for _, line := range e.messages() {
			if got := normal(line); len(got) != 1 || !reported[got[0]] {
				t.Errorf("%s: under %q, no program says %q", troubleshooting, e.heading, line)
			}
		}
	}
}

func TestEachEntrySaysWhatItMeansAndWhatToDo(t *testing.T) {
	all := entries(text(t, troubleshooting))
	if len(all) == 0 {
		t.Fatalf("%s has no entries", troubleshooting)
	}
	// An entry's blocks, in order, each known by how it starts.
	order := []string{"```text", "**Means:** ", "**Do:**"}
	for _, e := range all {
		if e.group == "" {
			t.Errorf("%q is under no ## group", e.heading)
		}
		next, starts, fenced := 0, true, false
		for _, line := range e.body {
			if starts && line != "" && next < len(order) {
				if !strings.HasPrefix(line, order[next]) {
					break
				}
				next++
			}
			if strings.HasPrefix(line, "```") {
				fenced = !fenced
			}
			starts = !fenced && (line == "" || line == "```")
		}
		if next < len(order) {
			t.Errorf("%q has no %q where it belongs", e.heading, order[next])
		}
		if len(e.messages()) == 0 {
			t.Errorf("%q lists no message", e.heading)
		}
	}
}

func TestAWarningOrFailureWithoutAnEntryIsNamed(t *testing.T) {
	source := `package made

const WarningNew WarningID = "made-up-warning"

const FailureNew Failure = "made-up-failure"

func f(kind string) error {
	warn(WarningNew, "the last "+kind+" wasn't made up")
	return errors.New("the made up thing broke")
}
`
	got := unexplained(collect(t, "made.go", source), "")
	want := []string{
		"made.go:3: no heading has the code `made-up-warning`",
		"made.go:5: no heading has the code `made-up-failure`",
		`made.go:8: no entry has the message "the last … wasn't made up"`,
		`made.go:9: no entry has the message "the made up thing broke"`,
	}
	if !slices.Equal(got, want) {
		t.Errorf("named %q, want %q", got, want)
	}
}

func TestTheEntryOfAMissingStoreSaysWhatPlayersSee(t *testing.T) {
	for _, e := range entries(text(t, troubleshooting)) {
		if !slices.Contains(e.codes(), "store-missing") {
			continue
		}
		body := strings.Join(strings.Fields(strings.Join(e.body, " ")), " ")
		for _, said := range []string{
			"The backup job can't start without the store",
			"the join message can't show it and keeps its old dates",
			"`mcsctl status` shows it",
			"Never make a new store in its place before you have looked for the old one",
		} {
			if !strings.Contains(body, said) {
				t.Errorf("the entry of the missing store doesn't say %q", said)
			}
		}
		return
	}
	t.Error("no entry has the code `store-missing`")
}
