package infra

import (
	"os"
	"reflect"
	"testing"

	"github.com/andycondon/mc-managed/internal/mcsctl/release"
)

// The sample infra repo is what a new owner starts from, so mcsctl has to be able
// to make its first release there.
func TestTheSampleInfraRepoTakesAFirstRelease(t *testing.T) {
	compose, err := os.ReadFile("../../../samples/infra-repo/server/minecraft/compose.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if held, err := held(compose); err != nil || !held {
		t.Errorf("the game is held: %v, %v, want it held until the first release", held, err)
	}
	if got, err := pinned(compose); err != nil || got.ID != "" || !reflect.DeepEqual(got.Mods, []release.ModPin{{Project: "fabric-api"}}) {
		t.Errorf("before the first release it pins %+v, %v", got, err)
	}
	after, err := Pin(next)(compose)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := pinned(after); err != nil || !reflect.DeepEqual(got, next) {
		t.Errorf("after it, it pins %+v, %v\nwant %+v", got, err, next)
	}
}
