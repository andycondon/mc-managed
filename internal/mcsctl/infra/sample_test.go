package infra

import (
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/andycondon/mc-managed/internal/mcsctl/offsite"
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

// The sample leaves the ID of the terrain's store for its owner to fill in.
func TestTheSampleInfraReposTerrainJobWantsOnlyItsStoresID(t *testing.T) {
	compose, err := os.ReadFile("../../../samples/infra-repo/server/minecraft/compose.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if got, found, err := terrainStore(compose); !found || err == nil || !strings.Contains(err.Error(), "doesn't set MCS_STORE_ID") {
		t.Errorf("as it is: got %+v, %v, %v, want the job refused for its ID", got, found, err)
	}
	const empty = `MCS_TERRAIN_STORE_ID: &terrain-store-id ""`
	const world = `MCS_STORE_ID: "" # yours: restic cat config`
	if !strings.Contains(string(compose), empty) || !strings.Contains(string(compose), world) {
		t.Fatalf("the sample has no %s, or no %s", empty, world)
	}
	filled := strings.Replace(string(compose), empty, "MCS_TERRAIN_STORE_ID: &terrain-store-id 9e8d", 1)
	want := offsite.TerrainStore{Folder: "/srv/minecraft/terrain-backups", ID: "9e8d"}
	if got, found, err := terrainStore([]byte(filled)); err != nil || !found || got != want {
		t.Errorf("with its ID filled in: got %+v, %v, %v, want %+v", got, found, err, want)
	}
	filled = strings.Replace(filled, world, "MCS_STORE_ID: 4f1c # yours: restic cat config", 1)
	if got, err := hostStore([]byte(filled)); err != nil || got.ID != "4f1c" {
		t.Errorf("the world's store: got %+v, %v, want the ID 4f1c", got, err)
	}
}
