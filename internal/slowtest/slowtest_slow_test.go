//go:build slow

package slowtest_test

import (
	"log"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/andycondon/mc-managed/internal/slowtest"
)

func TestMain(m *testing.M) {
	if err := slowtest.ResticOnPath(); err != nil {
		log.Fatal(err)
	}
	m.Run()
}

func TestTheSlowTestsHaveThePinnedRestic(t *testing.T) {
	t.Parallel()
	pins, err := os.ReadFile("../../tools/restic/go.mod")
	if err != nil {
		t.Fatal(err)
	}
	pin := regexp.MustCompile(`github\.com/restic/restic v([0-9.]+)`).FindSubmatch(pins)
	if pin == nil {
		t.Fatal("tools/restic/go.mod doesn't pin restic")
	}
	want := "restic " + string(pin[1]) + " "
	if out, err := slowtest.Run(t, t.TempDir(), "restic", "version"); err != nil || !strings.HasPrefix(out, want) {
		t.Errorf("got %q, %v, want %q", out, err, want)
	}
}
