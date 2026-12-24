// Package runbooktest has what tests need to hold the runbooks, the design pages
// and the skills to the programs: the pages themselves, and the calls of a
// program that a page shows. It also reads the pages' Markdown: their sections,
// their inline code, their fenced blocks and their tables.
package runbooktest

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// docsDir and skillsDir are where the docs and the skills are, from a package two
// folders below the module's root, as every caller's is.
const (
	docsDir   = "../../docs"
	skillsDir = "../../.claude/skills"
)

// Pages returns the text of each runbook by its file name without .md, of each
// design page by design/ and that name, and of each page of a skill by skills/,
// the skill's name, / and that name. It reads from the working folder, so call it
// before anything changes that.
func Pages(t *testing.T) map[string]string {
	t.Helper()
	pages := map[string]string{}
	read := func(pattern string, key func(file string) string) {
		t.Helper()
		files, err := filepath.Glob(pattern)
		if err != nil {
			t.Fatal(err)
		}
		if len(files) == 0 {
			t.Fatalf("there is no page at %s", pattern)
		}
		for _, file := range files {
			text, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			pages[key(file)] = string(text)
		}
	}
	name := func(file string) string { return strings.TrimSuffix(filepath.Base(file), ".md") }
	read(filepath.Join(docsDir, "runbooks", "*.md"), name)
	read(filepath.Join(docsDir, "design", "*.md"), func(file string) string { return "design/" + name(file) })
	read(filepath.Join(skillsDir, "*", "*.md"), func(file string) string {
		return "skills/" + filepath.Base(filepath.Dir(file)) + "/" + name(file)
	})
	return pages
}

var (
	span = regexp.MustCompile("`([^`]+)`")
	// A placeholder such as <world folder> is part of one word, spaces and all.
	word = regexp.MustCompile(`(?:<[^<>\n]*>|[^\s<])+`)
)

// Calls returns each call of program in the page's inline code and fenced
// blocks, as the words after the program's name up to the end of the span or
// line. Lines that end in \ are joined first. Blocks fenced as text, yaml or
// mermaid hold messages, settings and diagrams, so they are skipped. The name counts as a whole word,
// or as the end of a path that begins the span or line. With nothing after it,
// it is no call.
func Calls(page, program string) [][]string {
	var calls [][]string
	for _, line := range code(page) {
		words := word.FindAllString(line, -1)
		for i, w := range words {
			named := w == program || i == 0 && strings.HasSuffix(w, "/"+program)
			if named && i+1 < len(words) {
				calls = append(calls, words[i+1:])
			}
		}
	}
	return calls
}

// UnknownFlags returns each of words that starts with --, cut at any =, and is
// not a whole word of help.
func UnknownFlags(words []string, help string) []string {
	known := strings.Fields(help)
	var unknown []string
	for _, w := range words {
		flag, _, _ := strings.Cut(w, "=")
		if strings.HasPrefix(flag, "--") && !slices.Contains(known, flag) {
			unknown = append(unknown, flag)
		}
	}
	return unknown
}

// Unfenced returns the page without its fenced blocks.
func Unfenced(page string) string {
	var prose strings.Builder
	for _, p := range parts(page) {
		if !p.fenced {
			prose.WriteString(p.text)
		}
	}
	return prose.String()
}

// Section returns the page's text under the first line that is heading, which is
// given as its whole line, up to the next heading of its level or above. found is
// false when the page has no such heading.
func Section(page, heading string) (text string, found bool) {
	text, _, found = cutSection(page, heading)
	return text, found
}

// cutSection is Section that also returns the page from the heading that ends the
// section.
func cutSection(page, heading string) (text, rest string, found bool) {
	level, fenced := headingLevel(heading), false
	start, end := 0, 0
	for line := range strings.Lines(page) {
		begin := end
		end += len(line)
		if _, fence := cutFence(line); fence {
			fenced = !fenced
			continue
		}
		if fenced {
			continue
		}
		bare := strings.TrimRight(line, "\n")
		if !found {
			start, found = end, bare == heading
		} else if l := headingLevel(bare); l > 0 && l <= level {
			return page[start:begin], page[begin:], true
		}
	}
	if !found {
		return "", "", false
	}
	return page[start:], "", true
}

// Blocks returns what each block fenced as lang holds under heading, which is
// given as its whole line, up to the next heading of its level or above. A page
// with the heading more than once gives the blocks under each.
func Blocks(page, heading, lang string) []string {
	var blocks []string
	for text, rest, found := cutSection(page, heading); found; text, rest, found = cutSection(rest, heading) {
		for _, p := range parts(text) {
			if p.fenced && p.lang == lang {
				blocks = append(blocks, p.text)
			}
		}
	}
	return blocks
}

// headingLevel returns how many #s head the line, or 0 when it is no heading.
func headingLevel(line string) int {
	rest := strings.TrimLeft(line, "#")
	if !strings.HasPrefix(rest, " ") {
		return 0
	}
	return len(line) - len(rest)
}

// Spans returns what each piece of inline code in the text holds, a line break
// in it read as a space. The text has no fenced blocks.
func Spans(text string) []string {
	var spans []string
	for _, m := range span.FindAllStringSubmatch(text, -1) {
		spans = append(spans, strings.ReplaceAll(m[1], "\n", " "))
	}
	return spans
}

// FirstColumn returns the first cell of each row of the table whose first
// heading is heading, without the heading and the rule under it, and with the
// backquotes around a cell or heading taken off. It returns nil when the page
// has no such table.
func FirstColumn(page, heading string) []string {
	var cells []string
	// row counts the lines of the table being read, from its heading.
	row, wanted := 0, false
	for line := range strings.Lines(Unfenced(page)) {
		rest, isRow := strings.CutPrefix(line, "|")
		if !isRow {
			row, wanted = 0, false
			continue
		}
		cell, _, _ := strings.Cut(rest, "|")
		cell = strings.Trim(strings.TrimSpace(cell), "`")
		switch {
		case row == 0 && cell == heading:
			wanted = true
			if cells == nil {
				cells = []string{}
			}
		case row > 1 && wanted:
			cells = append(cells, cell)
		}
		row++
	}
	return cells
}

// code returns each inline code span and each line of a fenced block that may
// hold a command.
func code(page string) []string {
	var found []string
	for _, p := range parts(page) {
		switch {
		case !p.fenced:
			found = append(found, Spans(p.text)...)
		case p.lang != "text" && p.lang != "yaml" && p.lang != "mermaid":
			joined := strings.ReplaceAll(p.text, "\\\n", " ")
			found = append(found, strings.Split(joined, "\n")...)
		}
	}
	return found
}

// part is a stretch of a page: the prose between fenced blocks, or what one
// block holds.
type part struct {
	text, lang string
	fenced     bool
}

// cutFence returns what follows the ``` of a line that opens or closes a block.
func cutFence(line string) (after string, fence bool) {
	return strings.CutPrefix(strings.TrimSpace(line), "```")
}

// parts cuts the page at its fences, which are in neither kind of part. A block
// that is never closed is left out.
func parts(page string) []part {
	var found []part
	var text strings.Builder
	fenced, lang := false, ""
	for line := range strings.Lines(page) {
		after, fence := cutFence(line)
		if !fence {
			text.WriteString(line)
			continue
		}
		found = append(found, part{text: text.String(), lang: lang, fenced: fenced})
		text.Reset()
		fenced, lang = !fenced, ""
		if fenced {
			lang = after
		}
	}
	if !fenced {
		found = append(found, part{text: text.String()})
	}
	return found
}
