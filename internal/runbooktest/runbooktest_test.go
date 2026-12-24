package runbooktest

import (
	"reflect"
	"strings"
	"testing"
)

func TestCalls(t *testing.T) {
	tests := []struct {
		name, page, program string
		want                [][]string
	}{
		{"a plain call", "Run `mcsctl undo <release>`.", "mcsctl", [][]string{{"undo", "<release>"}}},
		{"a span over two lines", "Run `mcsctl\nstatus`.", "mcsctl", [][]string{{"status"}}},
		{"a path first", "```sh\ndist/mcsctl status\n```", "mcsctl", [][]string{{"status"}}},
		{"a path later", "`ls dist/mcsctl now`", "mcsctl", nil},
		{"a joined line", "```sh\nmcsctl release \\\n  <minecraft version> --accept-cut-stop\n```", "mcsctl",
			[][]string{{"release", "<minecraft version>", "--accept-cut-stop"}}},
		{"a message", "```text\nmcsctl can't reach the server\n```", "mcsctl", nil},
		{"settings", "```yaml\nnote: mcsctl sets this\n```", "mcsctl", nil},
		{"an image's name", "`<registry>/mcs-guard:<version>`", "mcs-guard", nil},
		{"a diagram", "```mermaid\nA[mcsctl status]\n```", "mcsctl", nil},
		{"the name alone", "`mcsctl`", "mcsctl", nil},
		{"an image as the program", "```sh\ndocker run --rm <guard-image> restore <backup-ID>\n```", "<guard-image>",
			[][]string{{"restore", "<backup-ID>"}}},
		{"words outside code", "Then mcsctl status shows it.", "mcsctl", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Calls(tt.page, tt.program); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("Calls(%q, %q) = %q, want %q", tt.page, tt.program, got, tt.want)
			}
		})
	}
}

func TestUnfenced(t *testing.T) {
	tests := []struct {
		name, page, want string
	}{
		{"no block", "one\ntwo\n", "one\ntwo\n"},
		{"a block left out", "one\n```sh\nmcsctl status\n```\ntwo\n", "one\ntwo\n"},
		{"an indented block", "one\n   ```\n   x\n   ```\ntwo", "one\ntwo"},
		{"a block never closed", "one\n```\nx\n", "one\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Unfenced(tt.page); got != tt.want {
				t.Errorf("Unfenced(%q) = %q, want %q", tt.page, got, tt.want)
			}
		})
	}
}

func TestSection(t *testing.T) {
	const page = "# Top\n\n```sh\n## Open\nzero\n```\n\n## Open\n\none\n```sh\n## Block\n```\n" +
		"### Deeper\ntwo\n### Last\nthree\n## A much longer heading than the others\nfour\n"
	tests := []struct {
		name, heading, want string
		found               bool
	}{
		{"deeper headings and blocks kept, to a longer heading of its level", "## Open",
			"\none\n```sh\n## Block\n```\n### Deeper\ntwo\n### Last\nthree\n", true},
		{"the last under its heading", "### Last", "three\n", true},
		{"the end of the page", "## A much longer heading than the others", "four\n", true},
		{"a line only in a block", "## Block", "", false},
		{"no such heading", "## Gone", "", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got, found := Section(page, tt.heading); got != tt.want || found != tt.found {
				t.Errorf("Section(%q) = %q, %t, want %q, %t", tt.heading, got, found, tt.want, tt.found)
			}
		})
	}
}

func TestBlocks(t *testing.T) {
	const page = "# Top\n\n```sh\nzero\n```\n\n## Open\n\n```sh\none\n## Next\n```\n\n```text\nmessage\n```\n\n" +
		"### Deeper\n\n```sh\ntwo\n```\n\n## Next\n\n```sh\nthree\n```\n"
	tests := []struct {
		name, heading, lang string
		want                []string
	}{
		{"up to the next of its level, deeper ones included", "## Open", "sh", []string{"one\n## Next\n", "two\n"}},
		{"another language", "## Open", "text", []string{"message\n"}},
		{"up to a heading above", "### Deeper", "sh", []string{"two\n"}},
		{"the last heading", "## Next", "sh", []string{"three\n"}},
		{"no such heading", "## Gone", "sh", nil},
		{"the heading at another level", "### Open", "sh", nil},
		{"no block of the language", "## Next", "yaml", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Blocks(page, tt.heading, tt.lang); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("Blocks(%q, %q) = %q, want %q", tt.heading, tt.lang, got, tt.want)
			}
		})
	}
}

func TestSpans(t *testing.T) {
	tests := []struct {
		name, text string
		want       []string
	}{
		{"two spans", "`one` and `two words`", []string{"one", "two words"}},
		{"a span over two lines", "Run `mcsctl\nstatus`.", []string{"mcsctl status"}},
		{"no code", "mcsctl status", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Spans(tt.text); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("Spans(%q) = %q, want %q", tt.text, got, tt.want)
			}
		})
	}
}

func TestFirstColumn(t *testing.T) {
	const two = "| Word | Meaning |\n|---|---|\n| `a` | x |\n| b c | y |\n\nText.\n\n" +
		"| `Warning` | When |\n|---|---|\n| `d` | z |\n"
	tests := []struct {
		name, page, heading string
		want                []string
	}{
		{"the first of two tables", two, "Word", []string{"a", "b c"}},
		{"a heading in backquotes", two, "Warning", []string{"d"}},
		{"a heading in a later column", two, "Meaning", nil},
		{"a cell under the heading", two, "a", nil},
		{"no such table", two, "Outcome", nil},
		{"a table with no rows", "| Word |\n|---|\n", "Word", []string{}},
		{"a table in a fenced block", "```text\n| Word |\n|---|\n| a |\n```\n", "Word", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := FirstColumn(tt.page, tt.heading); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("FirstColumn(%q, %q) = %#v, want %#v", tt.page, tt.heading, got, tt.want)
			}
		})
	}
}

func TestThereIsARunbookForEachActivity(t *testing.T) {
	pages := Pages(t)
	needs := map[string][]string{
		"release": {
			"mcsctl release <minecraft-version>", "MODRINTH_PROJECTS",
			"not done, so the current release comes back",
		},
		"undo":          {"mcsctl undo", "-before-"},
		"crashing-game": {"--accept-cut-stop", "mcsctl undo", "<world-folder>/logs/latest.log"},
		"stuck-hold":    {"mcsctl status", "replicas", "make check"},
		"restore":       {"snapshots", "restore <backup-ID>", "mcsctl backup"},
		"setup-server": {
			"restic init --insecure-no-password -r <store-folder>",
			"restic init --insecure-no-password -r <offsite-store>", "--copy-chunker-params",
			"age", "sops", "Doco-CD", ".doco-cd.yaml", "cd.doco.job.schedule",
		},
		"setup-mac":           {"mcsctl install", "doco-cd-api-key", "sops", "launchctl bootout"},
		"setup-play-only-mac": {"mcsctl install --play-only", "mcsctl add-set <pack> <set-file>", "mcsctl launch", "client-packs.md"},
		"rolling-secrets":     {"make roll-secret", "RCON_PASSWORD", "DOCO_CD_API_KEY", "doco-cd-api-key", "sops updatekeys"},
		"lost-host":           {"replicas", "restic copy", "MCS_STORE_ID", "restore.md"},
	}
	for name, words := range needs {
		t.Run(name, func(t *testing.T) {
			page, ok := pages[name]
			if !ok {
				t.Fatalf("there is no runbook %s.md", name)
			}
			for _, w := range words {
				if !strings.Contains(page, w) {
					t.Errorf("%s.md says nothing of %q", name, w)
				}
			}
		})
	}
}

func TestPagesHasTheSkills(t *testing.T) {
	pages := Pages(t)
	if pages["skills/propose-set/SKILL"] == "" {
		t.Error("Pages has no skills/propose-set/SKILL")
	}
}

func TestUnknownFlags(t *testing.T) {
	const help = "Usage: mcsctl release <version>\n  --accept-cut-stop  go ahead\n"
	tests := []struct {
		name  string
		words []string
		want  []string
	}{
		{"a known flag", []string{"--accept-cut-stop"}, nil},
		{"a known flag with a value", []string{"--accept-cut-stop=true"}, nil},
		{"a prefix of a known flag", []string{"--accept-cut"}, []string{"--accept-cut"}},
		{"an unknown flag", []string{"--force=yes"}, []string{"--force"}},
		{"no flags", []string{"<version>", "-r", "a=b"}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := UnknownFlags(tt.words, help); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("UnknownFlags(%q) = %q, want %q", tt.words, got, tt.want)
			}
		})
	}
}
