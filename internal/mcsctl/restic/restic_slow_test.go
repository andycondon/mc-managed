//go:build slow

package restic_test

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"syscall"
	"testing"
	"time"

	"github.com/andycondon/mc-managed/internal/mcsctl/offsite"
	"github.com/andycondon/mc-managed/internal/mcsctl/offsite/offsitetest"
	"github.com/andycondon/mc-managed/internal/mcsctl/restic"
	"github.com/andycondon/mc-managed/internal/resticcli"
	"github.com/andycondon/mc-managed/internal/run"
	"github.com/andycondon/mc-managed/internal/slowtest"
)

// The stores that each test gets a copy of, since restic takes seconds to make them: the
// host's, with offsitetest's backups, and an empty one.
var hostMade, awayMade string

func TestMain(m *testing.M) {
	folder, err := os.MkdirTemp("", "stores")
	if err != nil {
		log.Fatal(err)
	}
	hostMade, awayMade = filepath.Join(folder, "backups"), filepath.Join(folder, "away")
	if err := slowtest.ResticOnPath(); err != nil {
		log.Fatal(err)
	}
	away := make(chan error, 1)
	go func() { away <- runRestic(awayMade, "init") }()
	if err := errors.Join(makeHost(folder), <-away); err != nil {
		log.Fatal(err)
	}
	m.Run()
	os.RemoveAll(folder)
}

// makeHost makes the host's store. Each backup is of a file of its own.
func makeHost(folder string) error {
	if err := runRestic(hostMade, "init"); err != nil {
		return err
	}
	for _, b := range offsitetest.Backups() {
		file := filepath.Join(folder, b.ID)
		if err := os.WriteFile(file, []byte("the world on "+b.Time.String()), 0o600); err != nil {
			return err
		}
		args := []string{"backup", "--quiet", "--group-by=", "--time=" + b.Time.Local().Format(time.DateTime), "--tag=" + resticcli.Release + b.Release}
		if b.Protection.On {
			args = append(args, "--tag="+resticcli.Protected, "--tag="+resticcli.ProtectedOn+b.Protection.Since.Format(time.DateOnly))
		}
		if err := runRestic(hostMade, append(args, file)...); err != nil {
			return err
		}
	}
	return nil
}

// runRestic runs restic on the store in folder.
func runRestic(folder string, args ...string) error {
	out, err := exec.Command("restic", append([]string{"--repo=" + folder, "--insecure-no-password", "--no-cache"}, args...)...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("restic %s: %w\n%s", args[0], err, out)
	}
	return nil
}

// lock has another restic keep the store in folder locked until the test ends.
func lock(t *testing.T, folder string) {
	t.Helper()
	pipe := filepath.Join(t.TempDir(), "pipe")
	if err := syscall.Mkfifo(pipe, 0o600); err != nil {
		t.Fatal(err)
	}
	// restic runs cat once it has the lock, and cat reads until the pipe is closed.
	backup := exec.CommandContext(t.Context(), "restic", "--repo="+folder, "--insecure-no-password", "--no-cache", "backup", "--stdin-from-command", "--", "cat", pipe)
	if err := backup.Start(); err != nil {
		t.Fatal(err)
	}
	held, err := os.OpenFile(pipe, os.O_WRONLY, 0) // waits until cat opens it
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		held.Close()
		backup.Wait() // fails when the test's end stopped it first
	})
}

// noCache runs programs as run.Exec does, but has restic keep no cache. It would be the
// owner's own, and the tests' stores would share it, since they have the same IDs.
type noCache struct{ run.Exec }

func (n noCache) Run(ctx context.Context, c run.Command) (run.Result, error) {
	c.Args = append([]string{"--no-cache"}, c.Args...)
	return n.Exec.Run(ctx, c)
}

// real returns two real stores that are missing or in use as the fakes are, and the
// offsite one's ID. The host's has offsitetest's backups, and the offsite one has none.
func real(t *testing.T, host, away *offsitetest.Store) (from restic.Store, to restic.Offsite, id string) {
	t.Helper()
	folder := t.TempDir()
	from = restic.Store{Runner: noCache{}, Location: filepath.Join(folder, "backups")}
	to = restic.Offsite{Store: restic.Store{Runner: noCache{}, Location: filepath.Join(folder, "away")}, From: from}
	for _, one := range []struct {
		is       *offsitetest.Store
		made, at string
	}{{host, hostMade, from.Location}, {away, awayMade, to.Location}} {
		if one.is.StoreID == "" {
			continue
		}
		if err := os.CopyFS(one.at, os.DirFS(one.made)); err != nil {
			t.Fatal(err)
		}
		if one.is.Busy {
			lock(t, one.at)
		}
	}
	return from, to, idOf(t, restic.Store{Runner: noCache{}, Location: awayMade})
}

func idOf(t *testing.T, s restic.Store) string {
	t.Helper()
	id, err := s.ID(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func TestRealStoresKeepTheContract(t *testing.T) {
	t.Parallel()
	offsitetest.TestStores(t, func(t *testing.T, host, away *offsitetest.Store) (offsite.Store, offsite.Offsite, string) {
		return real(t, host, away)
	})
}

// The contract covers only the daily count.
func TestRealResticKeepsByTheWeeklyAndMonthlyCountsToo(t *testing.T) {
	t.Parallel()
	folder := filepath.Join(t.TempDir(), "away")
	if err := os.CopyFS(folder, os.DirFS(awayMade)); err != nil {
		t.Fatal(err)
	}
	store := restic.Offsite{Store: restic.Store{Runner: noCache{}, Location: folder}}
	// The oldest first: one of the month before, one of the week before in the newest
	// one's month, and the newest. Each is at noon in the middle of its week, so that no
	// time zone changes the answer.
	days := []string{"2026-11-18", "2026-12-09", "2026-12-16"}
	for _, day := range days {
		file := filepath.Join(t.TempDir(), day)
		if err := os.WriteFile(file, []byte("the world on "+day), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := runRestic(folder, "backup", "--quiet", "--group-by=", "--time="+day+" 12:00:00", file); err != nil {
			t.Fatal(err)
		}
	}
	all, err := store.Backups(t.Context())
	if err != nil || len(all) != len(days) {
		t.Fatalf("got the backups %+v, %v, want %d", all, err, len(days))
	}
	slices.SortFunc(all, func(a, b offsite.Backup) int { return a.Time.Compare(b.Time) })
	for name, tt := range map[string]struct {
		keep offsite.Retention
		want []string
	}{
		"weekly":  {offsite.Retention{Daily: 1, Weekly: 2}, []string{all[1].ID, all[2].ID}},
		"monthly": {offsite.Retention{Daily: 1, Monthly: 2}, []string{all[0].ID, all[2].ID}},
	} {
		got, err := store.KeptByCounts(t.Context(), tt.keep)
		slices.Sort(got)
		slices.Sort(tt.want)
		if err != nil || !slices.Equal(got, tt.want) {
			t.Errorf("%s: got %q, %v, want %q", name, got, err, tt.want)
		}
	}
}

// An empty store is the one that restic answers with nothing at all.
func TestRealResticKeepsNothingOfAnEmptyStore(t *testing.T) {
	t.Parallel()
	_, to, _ := real(t, &offsitetest.Store{StoreID: "any"}, &offsitetest.Store{StoreID: "any"})
	if got, err := to.KeptByCounts(t.Context(), offsite.Retention{Daily: 1}); err != nil || len(got) != 0 {
		t.Errorf("got %q, %v, want none", got, err)
	}
}

// tags returns the tags of every backup in the store, by the day it was made.
func tags(t *testing.T, folder string) map[int][]string {
	t.Helper()
	out, err := slowtest.Run(t, folder, "restic", "--repo="+folder, "--insecure-no-password", "--no-cache", "--json", "snapshots")
	var all []struct {
		Time time.Time
		Tags []string
	}
	if err := errors.Join(err, json.Unmarshal([]byte(out), &all)); err != nil {
		t.Fatalf("restic snapshots: %v\n%s", err, out)
	}
	by := map[int][]string{}
	for _, one := range all {
		by[one.Time.UTC().Day()] = one.Tags
	}
	if len(by) != len(all) {
		t.Errorf("the store has a backup twice: %+v", all)
	}
	return by
}

// copier copies between two real stores.
func copier(t *testing.T, from restic.Store, to restic.Offsite, id string, daily int) offsite.Copier {
	t.Helper()
	return offsite.Copier{
		Stores:    offsite.Stores{Host: from, Offsite: to},
		From:      offsite.HostStore{ID: idOf(t, from), Keep: offsite.Retention{Daily: daily}},
		OffsiteID: id,
	}
}

func TestARealCopyKeepsTheTagsAndTrims(t *testing.T) {
	t.Parallel()
	from, to, id := real(t, &offsitetest.Store{StoreID: "any"}, &offsitetest.Store{StoreID: "any"})
	if made, err := copier(t, from, to, id, 1).Copy(t.Context()); err != nil || made.Added != 4 || !made.Newest.Equal(offsitetest.Night(22)) {
		t.Errorf("got %+v, %v, want 4 more, the newest from %s", made, err, offsitetest.Night(22))
	}
	want := tags(t, from.Location)
	delete(want, 21) // the trim keeps the newest and the two that are protected
	if got := tags(t, to.Location); len(got) != 3 || !reflect.DeepEqual(got, want) {
		t.Errorf("the offsite store has the tags %v, want the host's %v", got, want)
	}
}

func TestARealCopyThatMeetsALockIsLeftForTheNextRun(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct{ host, away bool }{
		"the host's store":  {host: true},
		"the offsite store": {away: true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			from, to, id := real(t, &offsitetest.Store{StoreID: "any", Busy: tt.host}, &offsitetest.Store{StoreID: "any", Busy: tt.away})
			_, err := copier(t, from, to, id, 4).Copy(t.Context())
			var waiting *offsite.Waiting
			if !errors.As(err, &waiting) || waiting.Why != name+" is in use" {
				t.Errorf("got %v, want to wait since %s is in use", err, name)
			}
			if there, err := to.Backups(t.Context()); err != nil || len(there) != 0 {
				t.Errorf("the offsite store has %+v, %v, want none", there, err)
			}
		})
	}
}

// backUpNoise backs up a file of its own into the store in folder, with those flags. The
// file has that many bytes, which don't compress.
func backUpNoise(t *testing.T, folder string, size int, flags ...string) {
	t.Helper()
	data := make([]byte, size)
	_, _ = rand.Read(data) // it never fails
	file := filepath.Join(t.TempDir(), "noise")
	if err := os.WriteFile(file, data, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := runRestic(folder, append(append([]string{"backup", "--quiet", "--group-by="}, flags...), file)...); err != nil {
		t.Fatal(err)
	}
}

// bytesIn returns how many bytes the files of the store in folder have together.
func bytesIn(t *testing.T, folder string) int64 {
	t.Helper()
	var all int64
	err := filepath.WalkDir(folder, func(_ string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		all += info.Size()
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return all
}

// terrain returns the store's backups that are read as terrain, and fails the test when it
// doesn't have that many backups in all.
func terrain(t *testing.T, s offsite.Store, all int) []offsite.Backup {
	t.Helper()
	got, err := s.Backups(t.Context())
	if err != nil || len(got) != all {
		t.Fatalf("got the backups %+v, %v, want %d", got, err, all)
	}
	return slices.DeleteFunc(got, func(b offsite.Backup) bool { return !b.Terrain })
}

func TestARealTerrainBackupIsReadCopiedAndRemoved(t *testing.T) {
	t.Parallel()
	const size = 1 << 20
	from, to, _ := real(t, &offsitetest.Store{StoreID: "any"}, &offsitetest.Store{StoreID: "any"})
	backUpNoise(t, from.Location, size, "--tag="+resticcli.Terrain)
	marked := terrain(t, from, 5)
	if len(marked) != 1 {
		t.Fatalf("the host's store has the terrain backups %+v, want one", marked)
	}
	all, err := from.Backups(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	other := all[slices.IndexFunc(all, func(b offsite.Backup) bool { return !b.Terrain })]
	if err := to.Copy(t.Context(), []string{marked[0].ID, other.ID}); err != nil {
		t.Fatal(err)
	}
	copied := terrain(t, to, 2)
	if len(copied) != 1 || copied[0].Origin != marked[0].ID {
		t.Fatalf("the offsite store has the terrain backups %+v, want the copy of %+v", copied, marked[0])
	}

	before := bytesIn(t, to.Location)
	if err := to.Remove(t.Context(), []string{copied[0].ID}); err != nil {
		t.Fatal(err)
	}
	if left := terrain(t, to, 1); len(left) != 0 {
		t.Errorf("the offsite store still has %+v", left)
	}
	if after := bytesIn(t, to.Location); before-after < size {
		t.Errorf("removing it took the store from %d bytes to %d, want %d less", before, after, size)
	}

	// Forgetting a backup without pruning leaves its data used by none.
	backUpNoise(t, to.Location, size, "--tag=unused")
	all, err = to.Backups(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	// The one just made is the only one that wasn't copied.
	unused := all[slices.IndexFunc(all, func(b offsite.Backup) bool { return b.Origin == b.ID })]
	if err := runRestic(to.Location, "forget", "--quiet", unused.ID); err != nil {
		t.Fatal(err)
	}
	before = bytesIn(t, to.Location)
	if err := to.Prune(t.Context()); err != nil {
		t.Fatal(err)
	}
	if after := bytesIn(t, to.Location); before-after < size {
		t.Errorf("pruning took the store from %d bytes to %d, want %d less", before, after, size)
	}
	if err := to.Check(t.Context()); err != nil {
		t.Errorf("checking it: %v", err)
	}
}
