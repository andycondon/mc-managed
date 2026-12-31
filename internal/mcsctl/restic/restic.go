// Package restic reads a backup store on the host and keeps an offsite one, with the
// restic on this machine. Its stores are an offsite.Store and an offsite.Offsite.
//
// No store has a password, and nothing here makes one. The slow tests prove it on
// real restic. The fast ones answer for restic only where a test can't easily bring the
// real one to it.
package restic

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/andycondon/mc-managed/internal/mcsctl/offsite"
	"github.com/andycondon/mc-managed/internal/resticcli"
	"github.com/andycondon/mc-managed/internal/run"
)

// The longest that one call of restic may take. A first copy brings over the whole world.
const (
	copyLimit = 12 * time.Hour
	callLimit = time.Hour
)

// lockWait is how long every step but the copy itself waits for the offsite store's
// lock. The copy doesn't wait: the next run makes it.
const lockWait = "5m"

// sshOptions keep restic from waiting for a password that nobody types, or for a host
// that is off. A store that isn't reached over ssh has no use for them.
const sshOptions = "--option=sftp.args=-o BatchMode=yes -o ConnectTimeout=10"

// Store is a restic store that this machine can reach.
type Store struct {
	Runner   run.Runner
	Location string // where it is, as restic takes it
	Name     string // what errors call it in place of Location, or "" when they may show that
}

// OnHost returns the store in a folder on the host, which is read over ssh. Its errors
// never have the host's ssh name.
func OnHost(runner run.Runner, sshName, folder string) Store {
	return Store{Runner: runner, Location: "sftp:" + sshName + ":" + folder, Name: "the host's store"}
}

// Offsite is the store that a copy goes to.
type Offsite struct {
	Store
	From Store // the host's store
}

// ID is offsite.Store's. It takes no lock.
func (s Store) ID(ctx context.Context) (string, error) {
	got, err := s.restic(ctx, "cat", "config", "--no-lock")
	if err != nil {
		return "", err
	}
	return resticcli.ID(got)
}

// InUse is offsite.Store's. It first clears the locks of killed runs: restic removes only
// a lock that is over 30 minutes old, or whose process has ended on this machine. One
// that this login may not remove still counts.
func (s Store) InUse(ctx context.Context) (bool, error) {
	_, unlockErr := s.restic(ctx, "unlock")
	locks, err := s.restic(ctx, "list", "locks", "--no-lock")
	if err != nil {
		return false, errors.Join(unlockErr, err)
	}
	return len(bytes.TrimSpace(locks)) > 0, nil
}

// Backups is offsite.Store's. It takes no lock.
func (s Store) Backups(ctx context.Context) ([]offsite.Backup, error) {
	got, err := s.restic(ctx, "snapshots", "--no-lock")
	if err != nil {
		return nil, err
	}
	var listed []struct {
		ID       string    `json:"id"`
		Original string    `json:"original"` // "" for one that was never copied and whose tags never changed
		Time     time.Time `json:"time"`
		Tags     []string  `json:"tags"`
	}
	if err := json.Unmarshal(got, &listed); err != nil {
		return nil, errors.New("the backups that restic snapshots lists can't be read")
	}
	var all []offsite.Backup
	for _, one := range listed {
		b := offsite.Backup{ID: one.ID, Origin: one.Original, Time: one.Time}
		if b.Origin == "" {
			b.Origin = one.ID
		}
		for _, tag := range one.Tags {
			if release, ok := strings.CutPrefix(tag, resticcli.Release); ok {
				b.Release = release
			}
		}
		b.Protection = protection(one.Tags)
		b.Terrain = slices.Contains(one.Tags, resticcli.Terrain)
		all = append(all, b)
	}
	return all, nil
}

// Size is offsite.Store's.
func (s Store) Size(ctx context.Context, ids []string) (int64, error) {
	got, err := s.restic(ctx, append([]string{"stats", "--mode=raw-data"}, ids...)...)
	if err != nil {
		return 0, err
	}
	var stats struct {
		Size *int64 `json:"total_size"`
	}
	if err := json.Unmarshal(got, &stats); err != nil || stats.Size == nil {
		return 0, errors.New("restic stats doesn't say how much room the backups take up")
	}
	return *stats.Size, nil
}

// Copy is offsite.Offsite's. It names each backup, since restic would copy one again
// whose tags have changed since it was last copied.
func (s Offsite) Copy(ctx context.Context, ids []string) error {
	args := []string{"copy", "--quiet", "--from-repo=" + s.From.Location, "--from-insecure-no-password"}
	_, err := s.call(ctx, copyLimit, append(args, ids...), s.Store, s.From)
	return err
}

// Protect is offsite.Offsite's.
func (s Offsite) Protect(ctx context.Context, b offsite.Backup, as offsite.Protection) error {
	args := []string{"tag", "--retry-lock=" + lockWait}
	has, wants := tags(b.Protection), tags(as)
	for _, tag := range wants {
		if !slices.Contains(has, tag) {
			args = append(args, "--add="+tag)
		}
	}
	for _, tag := range has {
		if !slices.Contains(wants, tag) {
			args = append(args, "--remove="+tag)
		}
	}
	_, err := s.restic(ctx, append(args, b.ID)...)
	return err
}

// protection reads a backup's protection from its tags. A day that can't be read is none,
// as it is to mcs-guard. Of several days, the latest counts.
func protection(tags []string) offsite.Protection {
	if !slices.Contains(tags, resticcli.Protected) {
		return offsite.Protection{}
	}
	is := offsite.Protection{On: true}
	for _, tag := range tags {
		day, found := strings.CutPrefix(tag, resticcli.ProtectedOn)
		if on, err := time.Parse(time.DateOnly, day); found && err == nil && on.After(is.Since) {
			is.Since = on
		}
	}
	return is
}

// tags returns the tags that say a backup has that protection.
func tags(p offsite.Protection) []string {
	switch {
	case !p.On:
		return nil
	case p.Since.IsZero():
		return []string{resticcli.Protected}
	}
	return []string{resticcli.Protected, resticcli.ProtectedOn + p.Since.Format(time.DateOnly)}
}

// Trim is offsite.Offsite's. It trims as mcs-guard trims the host's store.
func (s Offsite) Trim(ctx context.Context, keep offsite.Retention) error {
	_, err := s.restic(ctx, append([]string{"forget", "--quiet", "--retry-lock=" + lockWait}, resticcli.Trim(keep.Daily, keep.Weekly, keep.Monthly)...)...)
	return err
}

// KeptByCounts is offsite.Offsite's. restic decides, by a dry run of a trim that keeps no
// backup for its tags.
func (s Offsite) KeptByCounts(ctx context.Context, keep offsite.Retention) ([]string, error) {
	// forget allows --no-lock only in a dry run.
	got, err := s.restic(ctx, append([]string{"forget", "--dry-run", "--no-lock"}, resticcli.Counts(keep.Daily, keep.Weekly, keep.Monthly)...)...)
	if err != nil {
		return nil, err
	}
	// restic prints nothing at all for a store that has no backup.
	if len(bytes.TrimSpace(got)) == 0 {
		if all, err := s.Backups(ctx); err == nil && len(all) == 0 {
			return nil, nil
		}
	}
	unreadable := errors.New("the backups that restic forget would keep can't be read. If the next copy says so too, update restic and mcsctl")
	var groups []struct {
		Keep []struct {
			ID string `json:"id"`
		} `json:"keep"`
	}
	if err := json.Unmarshal(got, &groups); err != nil {
		return nil, unreadable
	}
	var ids []string
	for _, group := range groups {
		for _, one := range group.Keep {
			if one.ID == "" {
				return nil, unreadable
			}
			ids = append(ids, one.ID)
		}
	}
	// restic refuses to remove every backup, so an answer that keeps none is not one.
	if len(ids) == 0 {
		return nil, unreadable
	}
	return ids, nil
}

// Check is offsite.Offsite's.
func (s Offsite) Check(ctx context.Context) error {
	_, err := s.restic(ctx, "check", "--retry-lock="+lockWait)
	return err
}

// Remove is offsite.Offsite's. Left to itself, restic keeps some of the data that no
// backup uses.
func (s Offsite) Remove(ctx context.Context, ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	args := []string{"forget", "--quiet", "--retry-lock=" + lockWait, "--prune", "--max-unused=0"}
	_, err := s.restic(ctx, append(args, ids...)...)
	return err
}

// Prune is offsite.Offsite's. It leaves no unused data, as Remove does.
func (s Offsite) Prune(ctx context.Context) error {
	_, err := s.restic(ctx, "prune", "--quiet", "--retry-lock="+lockWait, "--max-unused=0")
	return err
}

// restic runs a restic command on this store, and returns what it printed.
func (s Store) restic(ctx context.Context, args ...string) ([]byte, error) {
	return s.call(ctx, callLimit, args, s)
}

// call runs a restic command on this store, and returns what it printed. Its error calls
// each store in named by its Name.
func (s Store) call(ctx context.Context, limit time.Duration, args []string, named ...Store) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	got, err := s.Runner.Run(ctx, run.Command{
		Name: "restic",
		Args: append([]string{"--repo=" + s.Location, "--insecure-no-password", "--json", sshOptions}, args...),
	})
	if err != nil {
		return nil, err
	}
	switch got.ExitCode {
	case 0:
		return got.Stdout, nil
	case resticcli.ExitNoStore:
		return nil, offsite.ErrNoStore
	case resticcli.ExitInUse:
		return nil, offsite.ErrInUse
	}
	why := resticcli.Said(got.Stderr)
	for _, store := range named {
		if store.Name != "" {
			why = strings.ReplaceAll(why, store.Location, store.Name)
		}
	}
	return nil, fmt.Errorf("restic %s failed with exit code %d: %s", args[0], got.ExitCode, why)
}
