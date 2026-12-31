package offsite_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/andycondon/mc-managed/internal/mcsctl/offsite"
	"github.com/andycondon/mc-managed/internal/mcsctl/offsite/offsitetest"
	"github.com/andycondon/mc-managed/internal/wire"
)

const worldID = "7a2b" // the ID of the offsite store with the world's backups

type terrainCopy struct {
	host, away *offsitetest.Store
	server     offsitetest.Host // what is left on the server
	said       []string
	run        offsite.TerrainRun
}

// datedHost is a host that lists the leaving of a date among the offsite store's calls,
// as "date".
type datedHost struct{ c *terrainCopy }

func (h datedHost) RecordTerrainCopy(ctx context.Context, copied wire.Copied) error {
	h.c.away.Calls = append(h.c.away.Calls, "date")
	return h.c.server.RecordTerrainCopy(ctx, copied)
}

// copiedAt is when the tests' runs are.
var copiedAt = time.Date(2026, 12, 23, 21, 45, 0, 0, time.UTC)

// newTerrainCopy returns a copy of the two TerrainBackups to an offsite store that has
// the backups of these IDs already: "t1", "t2" and "t9", one newer than the host's.
func newTerrainCopy(have ...string) *terrainCopy {
	c := &terrainCopy{host: &offsitetest.Store{StoreID: hostID, All: offsitetest.TerrainBackups(), Each: 1e9}}
	c.away = &offsitetest.Store{StoreID: awayID, From: c.host}
	all := append(offsitetest.TerrainBackups(), offsite.Backup{ID: "t9", Origin: "t9", Time: offsitetest.Night(23), Terrain: true})
	for _, b := range all {
		if slices.Contains(have, b.ID) {
			b.ID = "copy-of-" + b.ID
			c.away.All = append(c.away.All, b)
		}
	}
	c.run = offsite.TerrainRun{
		Stores:         offsite.Stores{Host: c.host, Offsite: c.away},
		From:           offsite.TerrainStore{Folder: "/srv/terrain", ID: hostID},
		OffsiteID:      awayID,
		WorldOffsiteID: worldID,
		HostName:       "the-server",
		When:           func(at time.Time) string { return at.Format("2 January") },
		Say:            func(line string) { c.said = append(c.said, line) },
		Host:           datedHost{c},
		Now:            func() time.Time { return copiedAt },
	}
	return c
}

// offsiteIDs returns the IDs of the backups in the offsite store.
func (c *terrainCopy) offsiteIDs() []string {
	var ids []string
	for _, b := range c.away.All {
		ids = append(ids, b.ID)
	}
	return ids
}

// check runs the copy, compares what came of it, and returns whether it was well.
// wantErr is "" for no error.
func (c *terrainCopy) check(t *testing.T, name, wantErr string, wantCalls, wantIDs, wantSaid []string) (well bool) {
	t.Helper()
	c.away.Calls, c.said = nil, nil
	got := ""
	well, err := c.run.Do(t.Context())
	if err != nil {
		got = err.Error()
	}
	if got != wantErr {
		t.Errorf("%s: got the error\n%s\nwant\n%s", name, got, wantErr)
	}
	if !slices.Equal(c.away.Calls, wantCalls) {
		t.Errorf("%s: got the calls %q, want %q", name, c.away.Calls, wantCalls)
	}
	if ids := c.offsiteIDs(); !slices.Equal(ids, wantIDs) {
		t.Errorf("%s: the offsite store has %q, want %q", name, ids, wantIDs)
	}
	if !slices.Equal(c.said, wantSaid) {
		t.Errorf("%s: it said\n%s\nwant\n%s", name, strings.Join(c.said, "\n"), strings.Join(wantSaid, "\n"))
	}
	return well
}

const (
	copyingLine = "Copying the terrain backup on the-server, made at 22 December, to the terrain's offsite store. This can take a while."
	copiedLine  = "The terrain backup made at 22 December is now offsite."
	nothingNew  = "There was no new terrain backup to copy. The one made at 22 December is offsite."
)

func TestTerrainIsCopiedOnlyWhenThereIsANewBackup(t *testing.T) {
	for name, tt := range map[string]struct {
		have, calls, ids, said []string
	}{
		"the first copy": {nil, []string{"copy", "check"}, []string{"copy-of-t2"}, []string{copyingLine, copiedLine}},
		"a newer one": {[]string{"t1"}, []string{"copy", "check", "remove"}, []string{"copy-of-t2"},
			[]string{copyingLine, copiedLine}},
		"nothing new": {[]string{"t2"}, []string{"prune"}, []string{"copy-of-t2"}, []string{nothingNew}},
		"a newer one offsite": {[]string{"t9"}, []string{"prune"}, []string{"copy-of-t9"},
			[]string{"There was no new terrain backup to copy. The one made at 23 December is offsite."}},
		"cut off before the removal": {[]string{"t1", "t2"}, []string{"check", "remove"}, []string{"copy-of-t2"},
			[]string{nothingNew}},
	} {
		newTerrainCopy(tt.have...).check(t, name, "", tt.calls, tt.ids, tt.said)
	}
}

func TestATerrainBackupLostOnTheServerStaysOffsite(t *testing.T) {
	// Two offsite, so that an earlier run's removal is still due: it waits all the same.
	both := []string{"copy-of-t1", "copy-of-t2"}
	for name, tt := range map[string]struct {
		lose func(host *offsitetest.Store)
		err  string
		said []string
	}{
		"the store is gone": {
			func(host *offsitetest.Store) { host.StoreID, host.All = "", nil },
			"the offsite copy of the terrain failed: the host's terrain store is missing: check where the backup-terrain job mounts it from in the infra repo, and look for it, such as on a disk that isn't mounted, before you make a new one",
			nil,
		},
		"the store is new": {
			func(host *offsitetest.Store) { host.StoreID, host.All = "0000", nil },
			"the offsite copy of the terrain failed: the host's terrain store isn't the expected one: its ID is 0000, and MCS_TERRAIN_STORE_ID in the infra repo is 1f0c. Put the right store back, and change the setting only if you mean to change stores",
			nil,
		},
		"the store is new and empty, and its ID is set": {
			func(host *offsitetest.Store) { host.All = nil },
			"",
			[]string{"The server has no terrain backup to copy, so the terrain's offsite store is left as it is."},
		},
	} {
		c := newTerrainCopy("t1", "t2")
		tt.lose(c.host)
		c.check(t, name, tt.err, nil, both, tt.said)
	}
}

func TestATerrainCopyToTheWrongStoreChangesNothing(t *testing.T) {
	const failed = "the offsite copy of the terrain failed: "
	world := offsitetest.Backups()[0]
	for name, tt := range map[string]struct {
		change func(c *terrainCopy)
		err    string
	}{
		"it is missing": {
			func(c *terrainCopy) { c.away.StoreID = "" },
			"the terrain's offsite store is missing: check the terrain-offsite-store setting, and look for it, such as on a disk that isn't mounted, before you make a new one",
		},
		"it has another ID": {
			func(c *terrainCopy) { c.away.StoreID = "0000" },
			"the terrain's offsite store isn't the expected one: its ID is 0000, and terrain-offsite-store-id is 4f1c. Put the right store back, and change the setting only if you mean to change stores",
		},
		// No store is there to ask, so this is told from the two settings alone.
		"it is the world's store": {
			func(c *terrainCopy) { c.run.OffsiteID, c.host.StoreID, c.away.StoreID = worldID, "", "" },
			"terrain-offsite-store-id and offsite-store-id are both 7a2b, but the terrain needs a store of its own, apart from the world's backups. Set terrain-offsite-store and terrain-offsite-store-id to that store",
		},
		// Busy, which would be a wait had it got as far as asking.
		"it has backups of the world": {
			func(c *terrainCopy) { c.away.All, c.away.Busy = append(c.away.All, world), true },
			"the terrain's offsite store holds backups that aren't terrain backups, so it isn't a store of the terrain's own. Check the terrain-offsite-store setting",
		},
		"the host's has backups of the world": {
			func(c *terrainCopy) { c.host.All = append(c.host.All, world) },
			"the host's terrain store holds backups that aren't terrain backups, so it isn't a store of the terrain's own. Check where the backup-terrain job mounts it from in the infra repo",
		},
	} {
		c := newTerrainCopy("t1")
		tt.change(c)
		c.check(t, name, failed+tt.err, nil, c.offsiteIDs(), nil)
	}
}

// freedByPrune is room on the offsite store's disk that only a prune makes.
func freedByPrune(away *offsitetest.Store, before, after int64) func() (int64, error) {
	return func() (int64, error) {
		if slices.Contains(away.Calls, "prune") {
			return after, nil
		}
		return before, nil
	}
}

func TestATerrainCopyWithoutRoomSaysHowMuchItNeeds(t *testing.T) {
	c := newTerrainCopy("t1")
	c.run.Stores.FreeDisk = freedByPrune(c.away, 2e8, 5e8)
	c.check(t, "too little room", "", []string{"prune"}, []string{"copy-of-t1"}, []string{copyingLine,
		"No terrain backup was copied or removed, since the terrain's offsite store's disk has 0.5 GB free, and the copy needs 1.0 GB, so free room on it. mcsctl will try again at its next run."})

	c = newTerrainCopy("t1")
	c.run.Stores.FreeDisk = freedByPrune(c.away, 2e8, 2e9)
	c.check(t, "room enough after a prune", "", []string{"prune", "copy", "check", "remove"}, []string{"copy-of-t2"},
		[]string{copyingLine, copiedLine})

	c = newTerrainCopy("t1")
	c.run.Stores.FreeDisk = func() (int64, error) { return 2e9, nil }
	c.check(t, "room enough", "", []string{"copy", "check", "remove"}, []string{"copy-of-t2"}, []string{copyingLine, copiedLine})
}

func TestATerrainCopyWaitsForAStoreInUse(t *testing.T) {
	const tryAgain = ". mcsctl will try again at its next run."
	c := newTerrainCopy("t1")
	c.host.Busy = true
	c.check(t, "the host's", "", nil, []string{"copy-of-t1"},
		[]string{"No terrain backup was copied or removed, since the host's terrain store is in use" + tryAgain})

	c = newTerrainCopy("t1", "t2")
	c.away.Busy = true
	c.check(t, "the offsite one", "", nil, []string{"copy-of-t1", "copy-of-t2"},
		[]string{"No terrain backup was copied or removed, since the terrain's offsite store is in use" + tryAgain})

	c = newTerrainCopy("t1")
	c.away.CopyErr = offsite.ErrInUse
	c.check(t, "taken before the copy", "", []string{"copy"}, []string{"copy-of-t1"},
		[]string{copyingLine, "No terrain backup was copied or removed, since one of the two stores is in use" + tryAgain})
}

// losingStore is an offsite store whose Copy ends well and brings nothing.
type losingStore struct{ *offsitetest.Store }

func (losingStore) Copy(context.Context, []string) error { return nil }

func TestAFailedTerrainCopyKeepsTheOlderBackup(t *testing.T) {
	const failed = "the offsite copy of the terrain failed: "
	older := []string{"copy-of-t1"}
	both := []string{"copy-of-t1", "copy-of-t2"}

	c := newTerrainCopy("t1")
	c.away.CopyErr = errors.New("the line dropped")
	c.check(t, "the copy fails", failed+"the line dropped. The terrain's offsite store now has the one made at 1 December. The next run tries again",
		[]string{"copy"}, older, []string{copyingLine})

	c = newTerrainCopy("t1")
	c.run.Stores.Offsite = losingStore{c.away}
	c.check(t, "the backup doesn't arrive", failed+"the copy ended well, but the terrain's offsite store doesn't list the backup. The terrain's offsite store now has the one made at 1 December. The next run tries again",
		nil, older, []string{copyingLine})

	c = newTerrainCopy("t1")
	c.away.Damage = errors.New("a pack is damaged")
	damaged := failed + "a pack is damaged. The terrain's offsite store now has the one made at 1 December and the one made at 22 December. The next run tries again"
	c.check(t, "damage", damaged, []string{"copy", "check"}, both, []string{copyingLine})
	c.check(t, "damage, at the next run", damaged, []string{"check"}, both, nil)

	c = newTerrainCopy()
	c.away.Damage = errors.New("a pack is damaged")
	c.check(t, "damage after the first copy", failed+"a pack is damaged. The terrain's offsite store now has the one made at 22 December. The next run tries again",
		[]string{"copy", "check"}, []string{"copy-of-t2"}, []string{copyingLine})

	c = newTerrainCopy("t1")
	c.away.RemoveErr = errors.New("the disk is read-only")
	c.check(t, "the removal fails", failed+"the disk is read-only. The terrain's offsite store now has the one made at 1 December and the one made at 22 December. The next run tries again",
		[]string{"copy", "check", "remove"}, both, []string{copyingLine})
	c.away.RemoveErr = nil
	c.check(t, "the run after it", "", []string{"check", "remove"}, []string{"copy-of-t2"}, []string{nothingNew})
}

// cutOffStore is an offsite store whose Remove forgets the backups and then fails.
type cutOffStore struct{ *offsitetest.Store }

func (s cutOffStore) Remove(ctx context.Context, ids []string) error {
	if err := s.Store.Remove(ctx, ids); err != nil {
		return err
	}
	return errors.New("the line dropped")
}

func TestACutOffTerrainRemovalIsFinishedByTheNextRun(t *testing.T) {
	c := newTerrainCopy("t1")
	c.run.Stores.Offsite = cutOffStore{c.away}
	c.check(t, "the removal is cut off", "the offsite copy of the terrain failed: the line dropped. The terrain's offsite store now has the one made at 22 December. The next run tries again",
		[]string{"copy", "check", "remove"}, []string{"copy-of-t2"}, []string{copyingLine})
	c.run.Stores.Offsite = c.away
	c.check(t, "the run after it", "", []string{"prune"}, []string{"copy-of-t2"}, []string{nothingNew})
}

// unprunableStore is an offsite store whose Prune fails with err.
type unprunableStore struct {
	*offsitetest.Store
	err error
}

func (s unprunableStore) Prune(ctx context.Context) error {
	if err := s.Store.Prune(ctx); err != nil {
		return err
	}
	return s.err
}

func TestATerrainPruneThatFailsWithNothingNew(t *testing.T) {
	c := newTerrainCopy("t2")
	c.run.Stores.Offsite = unprunableStore{c.away, errors.New("the disk is read-only")}
	c.check(t, "it fails", "the offsite copy of the terrain failed: the disk is read-only. The terrain's offsite store now has the one made at 22 December. The next run tries again",
		[]string{"prune"}, []string{"copy-of-t2"}, nil)

	c.run.Stores.Offsite = unprunableStore{c.away, offsite.ErrInUse}
	c.check(t, "the store is in use", "", []string{"prune"}, []string{"copy-of-t2"},
		[]string{"No terrain backup was copied or removed, since the terrain's offsite store is in use. mcsctl will try again at its next run."})
}

func TestTheServerIsToldOfATerrainCopy(t *testing.T) {
	older, newer := offsitetest.Night(1), offsitetest.Night(22)
	has := func(backup time.Time) *wire.Terrain { return &wire.Terrain{Copy: &wire.Copied{BackupAt: backup}} }
	for name, tt := range map[string]struct {
		have       []string
		server     *wire.Terrain
		lastFailed bool
		calls      []string
		told       time.Time // the backup whose date is left, or zero
	}{
		"the first copy":                   {nil, &wire.Terrain{}, false, []string{"copy", "check", "date"}, newer},
		"a newer one":                      {[]string{"t1"}, has(older), false, []string{"copy", "check", "date", "remove"}, newer},
		"cut off before the removal":       {[]string{"t1", "t2"}, has(older), false, []string{"check", "date", "remove"}, newer},
		"nothing new, and an older date":   {[]string{"t2"}, has(older), false, []string{"check", "date", "prune"}, newer},
		"a newer one offsite":              {[]string{"t9"}, &wire.Terrain{}, false, []string{"check", "date", "prune"}, offsitetest.Night(23)},
		"the server has the date":          {[]string{"t2"}, has(newer), false, []string{"prune"}, time.Time{}},
		"the server says nothing":          {[]string{"t1"}, nil, false, []string{"copy", "check", "remove"}, time.Time{}},
		"nothing new after a failed try":   {[]string{"t2"}, &wire.Terrain{}, true, []string{"check", "date", "prune"}, newer},
		"checked, though the date is left": {[]string{"t2"}, has(newer), true, []string{"check", "prune"}, time.Time{}},
	} {
		c := newTerrainCopy(tt.have...)
		c.run.Server, c.run.LastFailed = tt.server, tt.lastFailed
		if well, err := c.run.Do(t.Context()); !well || err != nil {
			t.Errorf("%s: got well %v, %v, want well", name, well, err)
		}
		if !slices.Equal(c.away.Calls, tt.calls) {
			t.Errorf("%s: got the calls %q, want %q", name, c.away.Calls, tt.calls)
		}
		var want []wire.Copied
		if !tt.told.IsZero() {
			want = []wire.Copied{{At: copiedAt, BackupAt: tt.told}}
		}
		if !slices.Equal(c.server.Terrain, want) {
			t.Errorf("%s: the server was told of %+v, want %+v", name, c.server.Terrain, want)
		}
	}
}

func TestATerrainDateThatCantBeLeftIsLeftByTheNextRun(t *testing.T) {
	c := newTerrainCopy("t1")
	c.run.Server, c.server.TerrainErr = &wire.Terrain{}, errors.New("it is off")
	untold := "the offsite copy of the terrain is made, but the server couldn't be told of it: it is off. The next run tries again"
	if !c.check(t, "the date can't be left", untold, []string{"copy", "check", "date", "remove"}, []string{"copy-of-t2"}, []string{copyingLine, copiedLine}) {
		t.Error("the run that made the copy wasn't well")
	}
	c.server.TerrainErr = nil
	c.check(t, "the run after it", "", []string{"check", "date", "prune"}, []string{"copy-of-t2"}, []string{nothingNew})
	if len(c.server.Terrain) != 1 {
		t.Errorf("the server was told of %+v, want one copy", c.server.Terrain)
	}
}

func TestDamageInAFirstTerrainCopyIsStillFoundByTheNextRun(t *testing.T) {
	c := newTerrainCopy()
	c.run.Server, c.away.Damage = &wire.Terrain{}, errors.New("a pack is damaged")
	damaged := "the offsite copy of the terrain failed: a pack is damaged. The terrain's offsite store now has the one made at 22 December. The next run tries again"
	if c.check(t, "the first copy", damaged, []string{"copy", "check"}, []string{"copy-of-t2"}, []string{copyingLine}) {
		t.Error("the run with the damaged copy was well")
	}
	c.run.LastFailed = true
	if c.check(t, "the next run", damaged, []string{"check"}, []string{"copy-of-t2"}, nil) {
		t.Error("the run after it was well")
	}
	c.host.All = nil
	if c.check(t, "the server has no backup now", damaged, []string{"check"}, []string{"copy-of-t2"}, nil) {
		t.Error("the run with no backup on the server was well")
	}

	c.away.Damage = offsite.ErrInUse
	c.host.All = offsitetest.TerrainBackups()
	if c.check(t, "the store is in use at the check", "", []string{"check"}, []string{"copy-of-t2"},
		[]string{"No terrain backup was copied or removed, since the terrain's offsite store is in use. mcsctl will try again at its next run."}) {
		t.Error("the run that waits was well")
	}
}

// copiedButWaiting is what a run says when the store is in use after it has copied.
const copiedButWaiting = "The terrain backup is copied, but the terrain's offsite store is in use, so the check and the removal of the older one are left to the next run."

func TestATerrainCopyWaitsForAStoreInUseAtTheCheckAndTheRemoval(t *testing.T) {
	const waiting = "No terrain backup was copied or removed, since the terrain's offsite store is in use. mcsctl will try again at its next run."
	both := []string{"copy-of-t1", "copy-of-t2"}
	for name, tt := range map[string]struct {
		take  func(away *offsitetest.Store)
		calls []string // of the run that copies; the next one makes all but the first
	}{
		"at the check":   {func(away *offsitetest.Store) { away.Damage = offsite.ErrInUse }, []string{"copy", "check"}},
		"at the removal": {func(away *offsitetest.Store) { away.RemoveErr = offsite.ErrInUse }, []string{"copy", "check", "remove"}},
	} {
		c := newTerrainCopy("t1")
		tt.take(c.away)
		if c.check(t, name+", after a copy", "", tt.calls, both, []string{copyingLine, copiedButWaiting}) {
			t.Errorf("%s: the run that waits after a copy was well", name)
		}
		if c.check(t, name+", with a removal left over", "", tt.calls[1:], both, []string{waiting}) {
			t.Errorf("%s: the run that waits with nothing to copy was well", name)
		}
	}
}

func TestAFirstTerrainCopyThatWaitedIsCheckedBeforeItsDateIsLeft(t *testing.T) {
	for name, tt := range map[string]struct {
		damage error // what the next run's check finds
		err    string
		calls  []string
		dates  int
	}{
		"it is sound": {nil, "", []string{"check", "date", "prune"}, 1},
		"it is damaged": {errors.New("a pack is damaged"),
			"the offsite copy of the terrain failed: a pack is damaged. The terrain's offsite store now has the one made at 22 December. The next run tries again",
			[]string{"check"}, 0},
	} {
		c := newTerrainCopy()
		c.run.Server, c.away.Damage = &wire.Terrain{}, offsite.ErrInUse
		c.check(t, name+", the first copy", "", []string{"copy", "check"}, []string{"copy-of-t2"}, []string{copyingLine, copiedButWaiting})
		c.away.Damage = tt.damage
		var said []string
		if tt.damage == nil {
			said = []string{nothingNew}
		}
		c.check(t, name+", the next run", tt.err, tt.calls, []string{"copy-of-t2"}, said)
		if len(c.server.Terrain) != tt.dates {
			t.Errorf("%s: the server was told of %+v, want %d copies", name, c.server.Terrain, tt.dates)
		}
	}
}

func TestATerrainCopyThatWaitsSaysThatItsDateWasNotLeft(t *testing.T) {
	c := newTerrainCopy("t1")
	off := errors.New("it is off")
	c.run.Server, c.server.TerrainErr, c.away.RemoveErr = &wire.Terrain{}, off, offsite.ErrInUse
	well, err := c.run.Do(t.Context())
	var notLeft *offsite.DateNotLeft
	if well || !errors.As(err, &notLeft) || !errors.Is(err, off) {
		t.Errorf("got well %v, %v, want a wait with a DateNotLeft", well, err)
	}
}
