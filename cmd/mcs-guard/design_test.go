package main

import (
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/andycondon/mc-managed/internal/runbooktest"
)

// designPage returns the page about mcs-guard, without its fenced blocks.
func designPage(t *testing.T) string {
	t.Helper()
	page, err := os.ReadFile("../../docs/design/mcs-guard.md")
	if err != nil {
		t.Fatal(err)
	}
	return runbooktest.Unfenced(string(page))
}

func TestTheMcsGuardPageHasEachCommand(t *testing.T) {
	spans := runbooktest.Spans(designPage(t))
	for _, command := range newApp(outside{}).Commands {
		call := "mcs-guard " + command.Name
		if !slices.ContainsFunc(spans, func(span string) bool {
			return span == call || strings.HasPrefix(span, call+" ")
		}) {
			t.Errorf("the page lacks `%s`", call)
		}
	}
}

func TestTheMcsGuardPageHasEachWord(t *testing.T) {
	file, err := os.ReadFile("../../internal/wire/testdata/words.txt")
	if err != nil {
		t.Fatal(err)
	}
	// words holds each kind's words, by the kind.
	words := map[string][]string{}
	for line := range strings.Lines(string(file)) {
		if fields := strings.Fields(line); len(fields) > 1 {
			words[fields[0]] = append(words[fields[0]], fields[1])
		}
	}
	page := designPage(t)

	// These kinds have a table each, under this first heading.
	headings := map[string]string{"Outcome": "Outcome", "Failure": "Failure", "GameState": "GameState", "WarningID": "Warning"}
	spans := runbooktest.Spans(page)
	for kind, of := range words {
		if _, tabled := headings[kind]; tabled {
			continue
		}
		for _, word := range of {
			if !slices.Contains(spans, word) {
				t.Errorf("the page lacks `%s`", word)
			}
		}
	}

	for kind, heading := range headings {
		rows := runbooktest.FirstColumn(page, heading)
		if rows == nil {
			t.Errorf("the page has no %s table", heading)
			continue
		}
		for _, word := range words[kind] {
			if !slices.Contains(rows, word) {
				t.Errorf("the %s table lacks `%s`", heading, word)
			}
		}
		for _, row := range rows {
			if !slices.Contains(words[kind], row) {
				t.Errorf("the %s table has `%s`, which is no %s of the programs", heading, row, kind)
			}
		}
	}
}
