package test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"maps"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"unicode"

	"go.yaml.in/yaml/v3"
)

// A linter can't look inside strings, so this test does. In mcsctl, only package
// infra handles the compose file's text and the names of its settings. A sentence
// for the owner may name one.
func TestOnlySentencesNameASettingOfTheComposeFile(t *testing.T) {
	names := settingNames(t)

	// What it refuses and what it lets by, so that it can't let everything by.
	for literal, want := range map[string]bool{
		"MCS_RELEASE":      true,
		"MCS_RELEASE: old": true,
		"      MCS_UNDO_ID: \"\"\n      MCS_UNDO_TO: \"\"": true,
		"Set MCS_STORE_ID back, and run it again":          false,
		"MCS_RELEASES is another word":                     false,
		"services:\n  minecraft:\n    environment:\n      MCS_RELEASE: old\n    deploy:\n      replicas: 0\n":        true,
		"services:\n  minecraft:\n    environment:\n      - EULA=TRUE\n      - MCS_RELEASE=old\n      - TYPE=FABRIC": true,
		"Put the right store back, and change MCS_STORE_ID only if you mean to change stores: see ":                  false,
	} {
		if got := namesASettingBare(names, literal); got != want {
			t.Errorf("namesASettingBare(%q) = %v, want %v", literal, got, want)
		}
	}

	infra := filepath.Join(root, "internal/mcsctl/infra")
	for _, folder := range []string{"cmd/mcsctl", "internal/mcsctl"} {
		files := 0
		err := filepath.WalkDir(filepath.Join(root, folder), func(path string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if entry.IsDir() || filepath.Dir(path) == infra ||
				!strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			files++
			set := token.NewFileSet()
			file, err := parser.ParseFile(set, path, nil, 0)
			if err != nil {
				return err
			}
			ast.Inspect(file, func(node ast.Node) bool {
				literal, ok := node.(*ast.BasicLit)
				if !ok || literal.Kind != token.STRING {
					return true
				}
				value, err := strconv.Unquote(literal.Value)
				if err != nil {
					t.Fatal(err)
				}
				if namesASettingBare(names, value) {
					t.Errorf("%s: %s names a setting of the compose file and isn't a sentence: only package infra handles those",
						set.Position(literal.Pos()), literal.Value)
				}
				return true
			})
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		if files == 0 {
			t.Errorf("found no Go files in %s", folder)
		}
	}
}

// settingNames finds, as whole words, the settings of the services in the sample
// compose file.
func settingNames(t *testing.T) *regexp.Regexp {
	t.Helper()
	var compose struct {
		Services map[string]struct {
			Environment map[string]string `yaml:"environment"`
		} `yaml:"services"`
	}
	if err := yaml.Unmarshal([]byte(text(t, "internal/mcsctl/infra/testdata/compose.yaml")), &compose); err != nil {
		t.Fatal(err)
	}
	all := map[string]string{}
	for _, service := range compose.Services {
		maps.Copy(all, service.Environment)
	}
	if len(all) == 0 {
		t.Fatal("found no settings in the sample compose file")
	}
	quoted := []string{}
	for _, name := range slices.Sorted(maps.Keys(all)) {
		quoted = append(quoted, regexp.QuoteMeta(name))
	}
	return regexp.MustCompile(`\b(` + strings.Join(quoted, "|") + `)\b`)
}

// namesASettingBare says whether literal names a setting other than in a
// sentence. It refuses a literal with a line that sets one as a compose file does,
// with the name first on the line, after any indent and list dash, quoted or not,
// and then a colon or an equals sign: a piece of the file has enough keys to pass
// for a sentence. It also refuses a name with fewer than three other words.
func namesASettingBare(names *regexp.Regexp, literal string) bool {
	if !names.MatchString(literal) {
		return false
	}
	sets := regexp.MustCompile(`(?m)^\s*(-\s+)?["']?` + names.String() + `["']?\s*[:=]`)
	if sets.MatchString(literal) {
		return true
	}
	words := 0
	for _, word := range strings.Fields(names.ReplaceAllString(literal, " ")) {
		if strings.IndexFunc(word, unicode.IsLetter) >= 0 {
			words++
		}
	}
	return words < 3
}
