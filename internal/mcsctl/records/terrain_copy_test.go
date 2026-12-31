package records_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/andycondon/mc-managed/internal/mcsctl/offsite"
	"github.com/andycondon/mc-managed/internal/mcsctl/offsite/offsitetest"
	"github.com/andycondon/mc-managed/internal/mcsctl/records"
)

func TestTheFileKeepsTheContract(t *testing.T) {
	offsitetest.TestFailedCopies(t, func(t *testing.T) offsite.FailedCopies {
		return records.TerrainCopy(filepath.Join(t.TempDir(), "records", "terrain-copy.json"))
	})
}

func TestAFileThatIsNoRecordCannotBeRead(t *testing.T) {
	path := filepath.Join(t.TempDir(), "terrain-copy.json")
	if err := os.WriteFile(path, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := records.TerrainCopy(path).Last(); err == nil {
		t.Errorf("got %+v, want an error", got)
	}
}
