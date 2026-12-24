package test

import (
	"path/filepath"
	"regexp"
	"testing"
)

// A design page says what is built, to someone who has only the repo: it has no ID
// of a record, which is kept elsewhere, and nothing that is still to be done.
func TestTheDesignPagesDescribeWhatIsBuilt(t *testing.T) {
	pages, err := filepath.Glob(filepath.Join(root, "docs", "design", "*.md"))
	if err != nil {
		t.Fatal(err)
	}
	if len(pages) == 0 {
		t.Fatal("there is no design page in docs/design")
	}
	unbuilt := []*regexp.Regexp{
		regexp.MustCompile(`(?i)\b(idea|dec|fnd|task|req|prd|ini|q)_[a-z0-9]{6}\b`),
		regexp.MustCompile(`(?i)still to run|target design|when tested`),
	}
	for _, page := range pages {
		name := filepath.Base(page)
		t.Run(name, func(t *testing.T) {
			got := text(t, filepath.Join("docs", "design", name))
			for _, pattern := range unbuilt {
				for _, found := range pattern.FindAllString(got, -1) {
					t.Errorf("%s has %q", name, found)
				}
			}
		})
	}
}
