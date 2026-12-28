package backup_test

import (
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/andycondon/mc-managed/internal/guard/backup"
	"github.com/andycondon/mc-managed/internal/guard/backup/backuptest"
	"github.com/andycondon/mc-managed/internal/wire"
)

const lastPlayed = "1.21.11-20261201-1200"

var today = time.Date(2026, 12, 22, 0, 0, 0, 0, time.UTC)

// protection is night's job, asked to protect the world for a release on a newer
// Minecraft.
func protection() (backup.Protection, *backuptest.World, *backuptest.Store) {
	routine, world, store := night()
	return backup.Protection{
		Maker: routine.Maker, NextRelease: "26.3-20261222-1000",
		Next: wire.GameVersion{Name: "26.3", DataVersion: 5000}, Today: today,
	}, world, store
}

// kept is a backup of the world for a release, protected a week ago when it is.
func kept(id, release string, protected bool) wire.Snapshot {
	b := wire.Snapshot{ID: id, Version: version, Release: release, Protected: protected}
	if protected {
		b.ProtectedOn = today.AddDate(0, 0, -7)
	}
	return b
}

// two is an ordinary backup and a protected one.
func two() []wire.Snapshot {
	return []wire.Snapshot{kept("0d1e", lastPlayed, false), kept("9a8b", lastPlayed, true)}
}

func TestProtectRefusesAndBacksNothingUp(t *testing.T) {
	type given = func(*backup.Protection, *backuptest.World, *backuptest.Store)
	newer := func(w *backuptest.World) { w.SavedBy = wire.GameVersion{Name: "26.4", DataVersion: 5100} }
	const noWorld = "there is no world, and the server has had a release, so there should be one"
	for name, tt := range map[string]struct {
		given   given
		failure wire.Failure
		says    string
	}{
		"no release is asked for": {func(p *backup.Protection, _ *backuptest.World, _ *backuptest.Store) { p.NextRelease = "" },
			wire.FailureNotAsked, "nothing was asked for"},
		"the store is missing": {func(_ *backup.Protection, _ *backuptest.World, s *backuptest.Store) { s.StoreID = "" },
			wire.FailureNoStore, "the store is missing"},
		"the store has another ID": {func(_ *backup.Protection, _ *backuptest.World, s *backuptest.Store) { s.StoreID = "9e04" },
			wire.FailureWrongStore, "the store isn't the expected one"},
		"the game is running": {func(_ *backup.Protection, w *backuptest.World, _ *backuptest.Store) { w.Running = true },
			wire.FailureRunning, "the game is still running"},
		"the last stop was cut short": {func(_ *backup.Protection, w *backuptest.World, _ *backuptest.Store) { w.Stop = wire.StopCut },
			wire.FailureCutShort, "the game's log doesn't show the whole world saved"},
		"the game never ran, and there is a world": {func(_ *backup.Protection, w *backuptest.World, _ *backuptest.Store) { w.Stop = "" },
			wire.FailureCutShort, "the game's log doesn't show the whole world saved"},
		"the world's version can't be read": {func(_ *backup.Protection, w *backuptest.World, _ *backuptest.Store) { w.SavedBy = wire.GameVersion{} },
			wire.FailureUnknown, "it can't tell which Minecraft saved the world"},
		"the last stop was cut short, and the world's version can't be read": {func(_ *backup.Protection, w *backuptest.World, _ *backuptest.Store) {
			w.Stop, w.SavedBy = wire.StopCut, wire.GameVersion{}
		}, wire.FailureUnknown, "it can't tell which Minecraft saved the world"},
		"an accepted cut-short stop, and the world's version can't be read": {func(p *backup.Protection, w *backuptest.World, _ *backuptest.Store) {
			p.AcceptCutStop, w.Stop, w.SavedBy = true, wire.StopCut, wire.GameVersion{}
		}, wire.FailureUnknown, "it can't tell which Minecraft saved the world"},
		"the world is missing after a release": {func(_ *backup.Protection, w *backuptest.World, _ *backuptest.Store) { w.Missing = true },
			wire.FailureNoWorld, noWorld},
		"the world is missing, and the last stop was cut short": {func(_ *backup.Protection, w *backuptest.World, _ *backuptest.Store) {
			w.Missing, w.Stop = true, wire.StopCut
		}, wire.FailureNoWorld, noWorld},
		"the world is missing, and a cut-short stop is accepted": {func(p *backup.Protection, w *backuptest.World, _ *backuptest.Store) {
			p.AcceptCutStop, w.Missing, w.Stop = true, true, wire.StopCut
		}, wire.FailureNoWorld, noWorld},
		"the world is missing, and the game has no log": {func(_ *backup.Protection, w *backuptest.World, _ *backuptest.Store) {
			w.Missing, w.Stop = true, ""
		}, wire.FailureNoWorld, noWorld},
		"the world is newer": {func(_ *backup.Protection, w *backuptest.World, _ *backuptest.Store) { newer(w) },
			wire.FailureNewer, "the world is newer than the release: Minecraft 26.4 (data version 5100) saved it, and the release has 26.3 (data version 5000)"},
		"an accepted cut-short stop, and the world is newer": {func(p *backup.Protection, w *backuptest.World, _ *backuptest.Store) {
			p.AcceptCutStop, w.Stop = true, wire.StopCut
			newer(w)
		}, wire.FailureNewer, "the world is newer than the release"},
	} {
		t.Run(name, func(t *testing.T) {
			job, world, store := protection()
			store.Backups = two()
			tt.given(&job, world, store)
			done, err := job.Run(t.Context())
			var problem *backup.Problem
			if !errors.As(err, &problem) || problem.Failure != tt.failure || !strings.HasPrefix(err.Error(), tt.says) {
				t.Errorf("got %v (%+v), want a refusal, %s, that starts %q", err, problem, tt.failure, tt.says)
			}
			if tt.failure == wire.FailureNoWorld && !errors.Is(err, backup.ErrNoWorld) {
				t.Errorf("got %v, want ErrNoWorld in it", err)
			}
			if done != (backup.Protected{}) || len(store.Saved) != 0 || !reflect.DeepEqual(store.Backups, two()) {
				t.Errorf("it went on: got %+v, and the backups %+v", done, store.Backups)
			}
			if world.Locked {
				t.Error("the world's lock is still taken")
			}
		})
	}
}

func TestAnAcceptedCutStopTakesNoBackup(t *testing.T) {
	job, world, store := protection()
	store.Backups = two()
	job.AcceptCutStop, world.Stop = true, wire.StopCut
	done, err := job.Run(t.Context())
	if err != nil || done.None == "" || done.Saved != (backup.Saved{}) {
		t.Errorf("got %+v, %v, want no backup, and why", done, err)
	}
	if len(store.Saved) != 0 || !reflect.DeepEqual(store.Backups, two()) || world.Locked {
		t.Errorf("got the backups %+v and the lock taken: %t", store.Backups, world.Locked)
	}
}

func TestNoWorldBeforeTheFirstReleaseIsNothingToBackUp(t *testing.T) {
	for name, stop := range map[string]wire.StopKind{
		"the game never ran":          "",
		"the last stop was clean":     wire.StopClean,
		"the last stop was cut short": wire.StopCut,
	} {
		t.Run(name, func(t *testing.T) {
			job, world, store := protection()
			job.Maker.Release, world.Missing, world.Stop = "", true, stop
			done, err := job.Run(t.Context())
			if err != nil || done.None == "" || done.Saved != (backup.Saved{}) || len(store.Backups) != 0 || world.Locked {
				t.Errorf("got %+v, %v, the backups %+v and the lock taken: %t, want no backup, and why", done, err, store.Backups, world.Locked)
			}
		})
	}
}

func TestAWorldThatTheReleaseCanTakeIsBackedUpAndProtected(t *testing.T) {
	for name, next := range map[string]wire.GameVersion{
		"an older version": {Name: "26.3", DataVersion: 5000},
		"the same version": version,
	} {
		t.Run(name, func(t *testing.T) {
			job, world, store := protection()
			job.Next = next
			job.Maker.Store = lockedStore{Store: store, t: t, world: world}
			done, err := job.Run(t.Context())
			if err != nil || done.None != "" || !done.Saved.New {
				t.Fatalf("got %+v, %v, want a new backup", done, err)
			}
			want := []wire.Snapshot{{ID: done.Saved.ID, Version: version, Release: lastPlayed, Protected: true, ProtectedOn: today}}
			if !reflect.DeepEqual(store.Backups, want) {
				t.Errorf("got the backups %+v, want %+v", store.Backups, want)
			}
			if world.Locked {
				t.Error("the world's lock is still taken")
			}
		})
	}
}

func TestAnUnchangedWorldsBackupBecomesTheProtectedOne(t *testing.T) {
	for name, tt := range map[string]struct{ release, want string }{
		// It was made for an earlier release, which nobody has played the world since.
		"it keeps its own release":                     {"1.21.10-20261101-1200", "1.21.10-20261101-1200"},
		"with no release, it gets the one last played": {"", lastPlayed},
	} {
		t.Run(name, func(t *testing.T) {
			job, _, store := protection()
			store.Backups, store.Newest = []wire.Snapshot{kept("1f0c", tt.release, false)}, "1f0c"
			done, err := job.Run(t.Context())
			if err != nil || done.Saved.New || len(store.Saved) != 0 || len(store.Backups) != 1 {
				t.Fatalf("got %+v, %v and the backups %+v, want only the earlier one", done, err, store.Backups)
			}
			if got := store.Backups[0]; got.ID != done.Saved.ID || !got.Protected || got.Release != tt.want || !got.ProtectedOn.Equal(today) {
				t.Errorf("got %+v, want %s, protected today, of release %s", got, done.Saved.ID, tt.want)
			}
		})
	}
}

func TestOnlyAReleasesNewestBackupIsProtected(t *testing.T) {
	job, _, store := protection()
	other := kept("77aa", "1.21.10-20261101-1200", true)
	store.Backups = append(two(), other)
	done, err := job.Run(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	var protected []string
	for _, b := range store.Backups {
		if b.Protected {
			protected = append(protected, b.ID)
		}
	}
	if want := []string{other.ID, done.Saved.ID}; !slices.Equal(protected, want) || len(store.Backups) != 4 {
		t.Errorf("got %v protected of %+v, want %v", protected, store.Backups, want)
	}
}

func TestAFailureToProtectKeepsTheBackupsID(t *testing.T) {
	job, world, store := protection()
	store.ProtectErr = errors.New("restic tag: exit 1")
	done, err := job.Run(t.Context())
	if !errors.Is(err, store.ProtectErr) || done.Saved != (backup.Saved{ID: backuptest.NewID, New: true}) || world.Locked {
		t.Errorf("got %+v, %v, want the backup, and why it isn't protected", done, err)
	}
}

// What ends a protection is internal/protection's to prove. Here the settings aren't
// the defaults, so that each of them, and the day, has to reach it.
func TestAProtectedBackupLosesItsProtection(t *testing.T) {
	routine, _, store := night()
	routine.Retention.KeepReleases, routine.Retention.ProtectFor = 5, 10*24*time.Hour
	on := func(id, release string, days int) wire.Snapshot {
		one := kept(id, release, true)
		one.ProtectedOn = today.AddDate(0, 0, -days)
		return one
	}
	// "one" has had its time. "two" is a fourth release, which stays.
	store.Backups = []wire.Snapshot{on("a", "one", 11), on("b", "two", 4), on("c", "three", 3), on("d", "four", 2), on("e", "five", 1)}
	if _, err := routine.Run(t.Context()); err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, one := range store.Backups {
		if one.Protected {
			got = append(got, one.Release)
		}
	}
	if want := []string{"two", "three", "four", "five"}; !slices.Equal(got, want) {
		t.Errorf("the protected releases are %q, want %q", got, want)
	}
	if len(store.Backups) != 6 { // the night's own too
		t.Errorf("the store has %d backups, want 6", len(store.Backups))
	}
}
