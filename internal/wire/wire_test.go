package wire_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/andycondon/mc-managed/internal/versioned"
	"github.com/andycondon/mc-managed/internal/wire"
)

func at(day, hour int) time.Time {
	return time.Date(2026, time.December, day, hour, 30, 0, 0, time.UTC)
}

// arrives writes a message as its sender does, checks it against the message's
// golden file, and returns what its reader gets. The golden file holds the
// message's fields still: when it has to change, so does the format number. It
// shows only the fields that are set, so sent must set each one somewhere.
func arrives[T any](t *testing.T, golden string, format int, sent T) T {
	t.Helper()
	if fields := unset(sent); len(fields) > 0 {
		t.Errorf("the message sent never sets %v, so %s doesn't show them: set each one, and raise the format number if it is new", fields, golden)
	}
	data, err := versioned.Encode(format, sent)
	if err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != string(want) {
		t.Errorf("the message isn't written as in %s; if that is meant, raise its format number. Got:\n%s", golden, data)
	}
	var got T
	if err := versioned.Decode(data, format, &got); err != nil {
		t.Fatal(err)
	}
	return got
}

// unset names the fields of a message, nested ones included, that are zero
// everywhere they appear in it.
func unset(message any) []string {
	isSet := map[string]bool{}
	var walk func(v reflect.Value)
	walk = func(v reflect.Value) {
		switch v.Kind() {
		case reflect.Pointer:
			if !v.IsNil() {
				walk(v.Elem())
			}
		case reflect.Slice:
			for i := range v.Len() {
				walk(v.Index(i))
			}
		case reflect.Map:
			for _, key := range v.MapKeys() {
				walk(v.MapIndex(key))
			}
		case reflect.Struct:
			if v.Type() == reflect.TypeFor[time.Time]() {
				return
			}
			for i := range v.NumField() {
				name := v.Type().Name() + "." + v.Type().Field(i).Name
				isSet[name] = isSet[name] || !v.Field(i).IsZero()
				walk(v.Field(i))
			}
		}
	}
	walk(reflect.ValueOf(message))
	var fields []string
	for name, ok := range isSet {
		if !ok {
			fields = append(fields, name)
		}
	}
	slices.Sort(fields)
	return fields
}

func TestStatusArrivesAsItWasSent(t *testing.T) {
	version := wire.GameVersion{Name: "1.21.11", DataVersion: 4671}
	sent := wire.Status{
		At:    at(22, 9),
		Game:  wire.GameUp,
		World: wire.World{Version: &version, LastStop: wire.StopClean},
		Snapshots: []wire.Snapshot{
			{ID: "1f0c2d3e", Time: at(21, 4), Version: version, Release: "1.21.11-20261201-1530", Protected: true, ProtectedOn: at(21, 0)},
			{ID: "9a8b7c6d", Time: at(22, 4), Version: version, Release: "1.21.11-20261221-1530"},
		},
		LastRun: map[wire.RunKind]wire.Run{
			wire.RunBackup:  {At: at(22, 4), Outcome: wire.OutcomeDone, Backup: "9a8b7c6d"},
			wire.RunProtect: {For: "1.21.11-20261221-1530", At: at(21, 4), Outcome: wire.OutcomeDone, Backup: "1f0c2d3e"},
			wire.RunUndo:    {For: "undo-20261220-1200", At: at(20, 12), Outcome: wire.OutcomeRefused, Failure: wire.FailureNothingToUndo},
		},
		FreeDisk:    125_000_000_000,
		OffsiteCopy: &wire.Copied{At: at(21, 10), BackupAt: at(21, 4)},
		Warnings: []wire.Warning{
			{ID: wire.WarningBackupFailed, Text: "The last undo refused: there is nothing to undo."},
		},
		Terrain: &wire.Terrain{
			LastRun: &wire.Run{At: at(1, 5), Outcome: wire.OutcomeRefused, Failure: wire.FailureNoTerrain},
			Copy:    &wire.Copied{At: at(1, 11), BackupAt: at(1, 5)},
		},
	}
	if got := arrives(t, "testdata/status.json", wire.StatusFormat, sent); !reflect.DeepEqual(got, sent) {
		t.Errorf("got  %+v\nsent %+v", got, sent)
	}
}

func TestCopiedArrivesAsItWasSent(t *testing.T) {
	sent := wire.Copied{At: at(22, 10), BackupAt: at(22, 4)}
	if got := arrives(t, "testdata/copied.json", wire.CopiedFormat, sent); got != sent {
		t.Errorf("got %+v, sent %+v", got, sent)
	}
}

// The golden file lists every word a message may use, read from the package's
// source so that a new one shows too. When it has to change, so does
// StatusFormat, since the words all travel in Status.
func TestTheWordsAreHeldStill(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	var words []string
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(token.NewFileSet(), name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(f, func(n ast.Node) bool {
			spec, ok := n.(*ast.ValueSpec)
			if !ok {
				return true
			}
			for _, value := range spec.Values {
				if lit, ok := value.(*ast.BasicLit); ok && lit.Kind == token.STRING {
					kind, ok := spec.Type.(*ast.Ident)
					if !ok {
						t.Fatalf("%s is a word with no type", spec.Names[0])
					}
					word, err := strconv.Unquote(lit.Value)
					if err != nil {
						t.Fatal(err)
					}
					words = append(words, kind.Name+" "+word+"\n")
				}
			}
			return true
		})
	}
	slices.Sort(words)
	want, err := os.ReadFile("testdata/words.txt")
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(words, ""); got != string(want) {
		t.Errorf("the words aren't those in testdata/words.txt; if that is meant, raise StatusFormat. Got:\n%s", got)
	}
}
