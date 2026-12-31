// Package offsitetest has what tests need in place of real stores and a real host: a
// fake of each, and the contracts that a fake and the real one both keep.
package offsitetest

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/andycondon/mc-managed/internal/mcsctl/offsite"
	"github.com/andycondon/mc-managed/internal/wire"
)

// Store is a fake offsite.Offsite. As the host's store, it is used only as an
// offsite.Store.
type Store struct {
	StoreID string // "" when the store is missing
	Busy    bool   // another program has it locked
	All     []offsite.Backup
	Each    int64  // how many bytes each backup takes up
	From    *Store // the store that Copy copies from
	CopyErr error  // what Copy fails with, or nil
	Damage  error  // what Check finds, or nil
	KeptErr error  // what KeptByCounts fails with, or nil
	// RemoveErr is what Remove fails with when it has IDs, or nil.
	RemoveErr error

	Trims   []offsite.Retention // what each trim was to keep
	Checked int                 // how often it was checked
	// Calls are the calls of Copy, Check, Remove and Prune, in order, as "copy", "check",
	// "remove" and "prune". A Remove with no IDs is none.
	Calls []string
}

// ID is offsite.Store's.
func (s *Store) ID(context.Context) (string, error) {
	if s.StoreID == "" {
		return "", offsite.ErrNoStore
	}
	return s.StoreID, nil
}

// InUse is offsite.Store's.
func (s *Store) InUse(context.Context) (bool, error) { return s.Busy, nil }

// Backups is offsite.Store's.
func (s *Store) Backups(context.Context) ([]offsite.Backup, error) { return slices.Clone(s.All), nil }

// Size is offsite.Store's.
func (s *Store) Size(_ context.Context, ids []string) (int64, error) {
	return s.Each * int64(len(ids)), nil
}

// Copy is offsite.Offsite's. A copy gets an ID of its own.
func (s *Store) Copy(_ context.Context, ids []string) error {
	s.Calls = append(s.Calls, "copy")
	if s.CopyErr != nil {
		return s.CopyErr
	}
	for _, b := range s.From.All {
		if slices.Contains(ids, b.ID) {
			b.ID = "copy-of-" + b.ID
			s.All = append(s.All, b)
		}
	}
	return nil
}

// Protect is offsite.Offsite's.
func (s *Store) Protect(_ context.Context, b offsite.Backup, as offsite.Protection) error {
	for i := range s.All {
		if s.All[i].ID == b.ID {
			s.All[i].ID, s.All[i].Protection = b.ID+"-changed", as
			return nil
		}
	}
	return errors.New("there is no such backup")
}

// Trim is offsite.Offsite's. It removes what KeptByCounts doesn't keep and isn't
// protected.
func (s *Store) Trim(ctx context.Context, keep offsite.Retention) error {
	s.Trims = append(s.Trims, keep)
	kept, err := s.KeptByCounts(ctx, keep)
	if err != nil {
		return err
	}
	s.All = slices.DeleteFunc(slices.Clone(s.All), func(b offsite.Backup) bool {
		return !slices.Contains(kept, b.ID) && !b.Protection.On
	})
	return nil
}

// KeptByCounts is offsite.Offsite's. It goes by the Daily count alone, for stores with
// at most one backup a day: the Weekly and Monthly counts keep nothing here.
func (s *Store) KeptByCounts(_ context.Context, keep offsite.Retention) ([]string, error) {
	if s.KeptErr != nil {
		return nil, s.KeptErr
	}
	newest := slices.Clone(s.All)
	slices.SortFunc(newest, func(a, b offsite.Backup) int { return b.Time.Compare(a.Time) })
	var ids []string
	for _, b := range newest[:min(keep.Daily, len(newest))] {
		ids = append(ids, b.ID)
	}
	return ids, nil
}

// Check is offsite.Offsite's.
func (s *Store) Check(context.Context) error {
	s.Checked++
	s.Calls = append(s.Calls, "check")
	return s.Damage
}

// Remove is offsite.Offsite's.
func (s *Store) Remove(_ context.Context, ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	s.Calls = append(s.Calls, "remove")
	if s.RemoveErr != nil {
		return s.RemoveErr
	}
	s.All = slices.DeleteFunc(slices.Clone(s.All), func(b offsite.Backup) bool {
		return slices.Contains(ids, b.ID)
	})
	return nil
}

// Prune is offsite.Offsite's. The fake has no data that no backup uses.
func (s *Store) Prune(context.Context) error {
	s.Calls = append(s.Calls, "prune")
	return nil
}

// Protection is the Protection of a backup that was protected on a day, as in
// 2026-12-22.
func Protection(day string) offsite.Protection {
	on, err := time.Parse(time.DateOnly, day)
	if err != nil {
		panic(err)
	}
	return offsite.Protection{On: true, Since: on}
}

// Night is when the backup of that day of December was made.
func Night(day int) time.Time { return time.Date(2026, 12, day, 4, 0, 0, 0, time.UTC) }

// Backups returns what the host's store has in the tests: four backups, the oldest first,
// with the first two protected. The second got another ID when it was. Each was last
// played on a release of its own.
func Backups() []offsite.Backup {
	return []offsite.Backup{
		{ID: "a", Origin: "a", Time: Night(1), Protection: Protection("2026-12-01"), Release: "1.21.10-20261101-1200"},
		{ID: "b2", Origin: "b", Time: Night(20), Protection: Protection("2026-12-20"), Release: "1.21.11-20261210-1200"},
		{ID: "c", Origin: "c", Time: Night(21), Release: "1.21.11-20261220-1200"},
		{ID: "d", Origin: "d", Time: Night(22), Release: "1.21.11-20261221-1200"},
	}
}

// TerrainBackups returns what the host's terrain store has in the tests: two backups, the
// oldest first, neither protected. Each was last played on a release of its own.
func TerrainBackups() []offsite.Backup {
	return []offsite.Backup{
		{ID: "t1", Origin: "t1", Time: Night(1), Release: "1.21.10-20261101-1200", Terrain: true},
		{ID: "t2", Origin: "t2", Time: Night(22), Release: "1.21.11-20261221-1200", Terrain: true},
	}
}

// TestStores checks that the two stores of a copy keep their contracts. in returns the
// host's store, with those Backups, and an empty offsite store with its ID. Each is
// missing or in use as the fake is.
func TestStores(t *testing.T, in func(t *testing.T, host, away *Store) (offsite.Store, offsite.Offsite, string)) {
	stores := func(t *testing.T, change func(host, away *Store)) (offsite.Store, offsite.Offsite, string) {
		host := &Store{StoreID: "1f0c", All: Backups(), Each: 1}
		away := &Store{StoreID: "4f1c", From: host}
		change(host, away)
		return in(t, host, away)
	}
	// oldest returns the store's backups, the oldest first.
	oldest := func(t *testing.T, s offsite.Store, want int) []offsite.Backup {
		t.Helper()
		all, err := s.Backups(t.Context())
		if err != nil || len(all) != want {
			t.Fatalf("got the backups %+v, %v, want %d", all, err, want)
		}
		slices.SortFunc(all, func(a, b offsite.Backup) int { return a.Time.Compare(b.Time) })
		return all
	}
	t.Run("the offsite store is missing", func(t *testing.T) {
		t.Parallel()
		_, away, _ := stores(t, func(_, away *Store) { away.StoreID = "" })
		for range 2 { // the second time shows that the first made no store
			if id, err := away.ID(t.Context()); !errors.Is(err, offsite.ErrNoStore) {
				t.Errorf("got the ID %q, %v, want ErrNoStore", id, err)
			}
		}
	})
	t.Run("a store is in use", func(t *testing.T) {
		t.Parallel()
		host, away, _ := stores(t, func(host, _ *Store) { host.Busy = true })
		if inUse, err := host.InUse(t.Context()); err != nil || !inUse {
			t.Errorf("the host's store: got %v, %v, want it in use", inUse, err)
		}
		if inUse, err := away.InUse(t.Context()); err != nil || inUse {
			t.Errorf("the offsite store: got %v, %v, want it not in use", inUse, err)
		}
	})
	t.Run("all is well", func(t *testing.T) {
		t.Parallel()
		host, away, id := stores(t, func(_, _ *Store) {})
		if got, err := away.ID(t.Context()); err != nil || got != id {
			t.Errorf("got the ID %q, %v, want %q", got, err, id)
		}
		here := oldest(t, host, 4)
		for i, want := range Backups() {
			if b := here[i]; !b.Time.Equal(want.Time) || b.Protection != want.Protection || b.Release != want.Release {
				t.Errorf("backup %d is %+v, want it made at %s, with the protection %+v and the release %s", i, b, want.Time, want.Protection, want.Release)
			}
		}
		ids := []string{here[0].ID, here[2].ID}
		one, err := host.Size(t.Context(), ids[:1])
		if err != nil || one <= 0 {
			t.Errorf("one backup takes up %d, %v", one, err)
		}
		if both, err := host.Size(t.Context(), ids); err != nil || both <= one {
			t.Errorf("two take up %d, %v, want more than %d", both, err, one)
		}
		if err := away.Copy(t.Context(), ids); err != nil {
			t.Fatalf("copying two: %v", err)
		}
		// copied checks that the offsite store has the two, the first with that
		// protection, and returns the first one there.
		copied := func(protection offsite.Protection) offsite.Backup {
			t.Helper()
			there := oldest(t, away, 2)
			for i, from := range []offsite.Backup{here[0], here[2]} {
				if there[i].Origin != from.Origin || !there[i].Time.Equal(from.Time) || there[i].Release != from.Release {
					t.Errorf("got %+v offsite, want the copy of %+v", there[i], from)
				}
			}
			if there[0].Protection != protection || there[1].Protection.On {
				t.Errorf("got %+v, want only the first one protected, as %+v", there, protection)
			}
			return there[0]
		}
		first := copied(here[0].Protection)
		if err := away.Protect(t.Context(), first, offsite.Protection{}); err != nil {
			t.Errorf("taking the protection off: %v", err)
		}
		first = copied(offsite.Protection{})
		if err := away.Protect(t.Context(), first, Protection("2026-12-22")); err != nil {
			t.Errorf("protecting it: %v", err)
		}
		copied(Protection("2026-12-22"))
		if err := away.Trim(t.Context(), offsite.Retention{Daily: 7}); err != nil {
			t.Errorf("trimming it: %v", err)
		}
		// A third, newer than both, so that the unprotected one of the two is one that a
		// Daily of 1 doesn't reach, like the protected one.
		if err := away.Copy(t.Context(), []string{here[3].ID}); err != nil {
			t.Fatalf("copying a third: %v", err)
		}
		before := oldest(t, away, 3)
		kept, err := away.KeptByCounts(t.Context(), offsite.Retention{Daily: 1})
		if err != nil || !slices.Equal(kept, []string{before[2].ID}) {
			t.Errorf("got the kept backups %q, %v, want only the newest, %q", kept, err, before[2].ID)
		}
		if after := oldest(t, away, 3); !reflect.DeepEqual(after, before) {
			t.Errorf("asking what is kept changed the store from %+v to %+v", before, after)
		}
		if err := away.Trim(t.Context(), offsite.Retention{Daily: 1}); err != nil {
			t.Errorf("trimming it to one: %v", err)
		}
		if after, want := oldest(t, away, 2), []offsite.Backup{before[0], before[2]}; !reflect.DeepEqual(after, want) {
			t.Errorf("after the trim the store has %+v, want the protected one and the newest, %+v", after, want)
		}
		if err := away.Check(t.Context()); err != nil {
			t.Errorf("checking it: %v", err)
		}
	})
	t.Run("backups are removed and the store pruned", func(t *testing.T) {
		t.Parallel()
		host, away, _ := stores(t, func(_, _ *Store) {})
		here := oldest(t, host, 4)
		if err := away.Copy(t.Context(), []string{here[0].ID, here[2].ID, here[3].ID}); err != nil {
			t.Fatalf("copying three: %v", err)
		}
		before := oldest(t, away, 3)
		if err := away.Remove(t.Context(), nil); err != nil {
			t.Errorf("removing none: %v", err)
		}
		if after := oldest(t, away, 3); !reflect.DeepEqual(after, before) {
			t.Errorf("removing none changed the store from %+v to %+v", before, after)
		}
		// The first is protected, which saves it from a trim and not from this.
		if err := away.Remove(t.Context(), []string{before[0].ID, before[1].ID}); err != nil {
			t.Fatalf("removing two: %v", err)
		}
		for _, when := range []string{"removing", "pruning"} {
			if after, want := oldest(t, away, 1), before[2:]; !reflect.DeepEqual(after, want) {
				t.Errorf("after %s the store has %+v, want %+v", when, after, want)
			}
			if err := away.Prune(t.Context()); err != nil {
				t.Errorf("pruning it: %v", err)
			}
		}
		if err := away.Check(t.Context()); err != nil {
			t.Errorf("checking it: %v", err)
		}
		oldest(t, host, 4)
	})
}

// Host is a fake offsite.Host.
type Host struct {
	Err      error         // what RecordCopy fails with, or nil; with a NotTold it has the date all the same
	Recorded []wire.Copied // the copies it was told of
	// TerrainErr is what RecordTerrainCopy fails with, or nil.
	TerrainErr error
	Terrain    []wire.Copied // the copies of the terrain it was told of
}

// RecordTerrainCopy is offsite.TerrainHost's.
func (h *Host) RecordTerrainCopy(_ context.Context, copied wire.Copied) error {
	if h.TerrainErr == nil {
		h.Terrain = append(h.Terrain, copied)
	}
	return h.TerrainErr
}

// RecordCopy is offsite.Host's.
func (h *Host) RecordCopy(_ context.Context, copied wire.Copied) error {
	var notTold *offsite.NotTold
	if h.Err == nil || errors.As(h.Err, &notTold) {
		h.Recorded = append(h.Recorded, copied)
	}
	return h.Err
}

// TestHost checks that an offsite.Host keeps its contract. in returns the Host to check,
// which fails as the fake does.
func TestHost(t *testing.T, in func(t *testing.T, is Host) offsite.Host) {
	copied := wire.Copied{At: time.Date(2026, 12, 22, 21, 45, 0, 0, time.UTC), BackupAt: time.Date(2026, 12, 22, 4, 0, 0, 0, time.UTC)}
	for name, tt := range map[string]struct {
		err     error
		notTold bool
	}{
		"players are told":          {nil, false},
		"the job can't run":         {&offsite.NotTold{Why: "there is no such job"}, true},
		"the host can't be reached": {errors.New("it is off"), false},
	} {
		t.Run(name, func(t *testing.T) {
			err := in(t, Host{Err: tt.err}).RecordCopy(t.Context(), copied)
			var notTold *offsite.NotTold
			if (err == nil) != (tt.err == nil) || errors.As(err, &notTold) != tt.notTold {
				t.Errorf("got %v, want an error like %v", err, tt.err)
			}
		})
	}
}

// FailedCopies is a fake offsite.FailedCopies.
type FailedCopies struct {
	Kept *offsite.FailedCopy
	// What each call fails with, or nil.
	LastErr, KeepErr, ForgetErr error
}

// Last is offsite.FailedCopies'.
func (f *FailedCopies) Last() (*offsite.FailedCopy, error) {
	if f.LastErr != nil {
		return nil, f.LastErr
	}
	return f.Kept, nil
}

// Keep is offsite.FailedCopies'.
func (f *FailedCopies) Keep(failed offsite.FailedCopy) error {
	if f.KeepErr == nil {
		f.Kept = &failed
	}
	return f.KeepErr
}

// Forget is offsite.FailedCopies'.
func (f *FailedCopies) Forget() error {
	if f.ForgetErr == nil {
		f.Kept = nil
	}
	return f.ForgetErr
}

// TestFailedCopies checks that an offsite.FailedCopies keeps its contract. in returns one
// that has none.
func TestFailedCopies(t *testing.T, in func(t *testing.T) offsite.FailedCopies) {
	t.Helper()
	copies := in(t)
	has := func(when string, want *offsite.FailedCopy) {
		t.Helper()
		if got, err := copies.Last(); err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("%s: got %+v, %v, want %+v", when, got, err, want)
		}
	}
	forget := func() {
		t.Helper()
		if err := copies.Forget(); err != nil {
			t.Error(err)
		}
	}
	has("at first", nil)
	forget()
	for _, failed := range []offsite.FailedCopy{{At: Night(21), Why: "no room"}, {At: Night(22), Why: "it is off"}} {
		if err := copies.Keep(failed); err != nil {
			t.Fatal(err)
		}
		has("kept", &failed)
	}
	forget()
	has("forgotten", nil)
}
