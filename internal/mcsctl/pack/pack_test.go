package pack_test

import (
	"fmt"
	"slices"
	"testing"

	"github.com/andycondon/mc-managed/internal/mcsctl/pack"
)

func TestAPackWithASetForTheVersionPasses(t *testing.T) {
	if err := (pack.Packs{"shaders": {"1.21.10", "1.21.11"}}).Check("shaders", "1.21.11"); err != nil {
		t.Error(err)
	}
}

func TestAPackWithoutASetToUseSaysWhy(t *testing.T) {
	packs := pack.Packs{"shaders": {"1.21.10", "1.21.11"}}
	const noPack = `this Mac has no pack called %q: add a set's file that you were sent with ` + "`mcsctl add-set`" +
		", or make one as docs/runbooks/client-packs.md in the mc-managed repo says"
	for name, c := range map[string]struct {
		packs         pack.Packs
		pack, version string
		want          string
	}{
		"a near name": {packs, "shader", "1.21.11", fmt.Sprintf(noPack, "shader") + "; did you mean `shaders`?"},
		"no packs":    {nil, "light", "1.21.11", fmt.Sprintf(noPack, "light")},
		"no set for the version": {packs, "shaders", "1.21.12",
			"shaders has no set for Minecraft 1.21.12, which the server runs, so the game wasn't started. It is time to make one: follow docs/runbooks/client-packs.md in the mc-managed repo"},
	} {
		t.Run(name, func(t *testing.T) {
			err := c.packs.Check(c.pack, c.version)
			if err == nil || err.Error() != c.want {
				t.Errorf("got %v, want %q", err, c.want)
			}
		})
	}
}

func TestWithoutNamesThePacksWithNoSetForTheVersion(t *testing.T) {
	for name, c := range map[string]struct {
		packs pack.Packs
		want  []string
	}{
		"some without": {pack.Packs{"shaders": {"1.21.11"}, "plain": {"1.21.11", "1.21.12"}, "light": {"1.21.10", "1.21.11"}}, []string{"light", "shaders"}},
		"all with it":  {pack.Packs{"plain": {"1.21.12"}}, nil},
		"no packs":     {nil, nil},
	} {
		t.Run(name, func(t *testing.T) {
			if got := c.packs.Without("1.21.12"); !slices.Equal(got, c.want) {
				t.Errorf("got %q, want %q", got, c.want)
			}
		})
	}
}

func TestAPacksNameIsAPlainFoldersName(t *testing.T) {
	for _, name := range []string{"light", "Shaders 1.21 (heavy)", "a.b-c"} {
		if !pack.IsName(name) {
			t.Errorf("%q: got false, want it a name", name)
		}
	}
	for _, name := range []string{"", ".", "..", ".light", "-light", "a/b", " light", "light ", "li\tght"} {
		if pack.IsName(name) {
			t.Errorf("%q: got true, want it refused", name)
		}
	}
}
