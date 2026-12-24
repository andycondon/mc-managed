package packtest_test

import (
	"errors"
	"io"
	"testing"

	"github.com/andycondon/mc-managed/internal/mcsctl/pack"
	"github.com/andycondon/mc-managed/internal/mcsctl/pack/packtest"
)

func TestTheFakeKeepsTheContract(t *testing.T) {
	packtest.TestModrinth(t, func(known *packtest.Modrinth) pack.Modrinth { return known })
}

func TestAModrinthThatIsDownFailsEveryQuestion(t *testing.T) {
	down := errors.New("made-up outage")
	known := packtest.Known()
	file := known.Versions["apiNew01"][0]
	known.Down = down
	_, files := known.Files(t.Context(), "apiNew01")
	_, mods := known.Mods(t.Context(), []string{"apiNew01"})
	download := known.Download(t.Context(), file, io.Discard)
	for name, err := range map[string]error{"Files": files, "Mods": mods, "Download": download} {
		if !errors.Is(err, down) {
			t.Errorf("%s gave %v", name, err)
		}
	}
}
