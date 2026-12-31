// Package restic keeps the backups of the world, or those of its terrain, in a restic
// store. It is a backup.Store.
//
// The store is a folder with no password. Nothing here makes one.
//
// The slow tests prove the package on real restic. The fast tests run over a faked
// runner and prove how an answer or a failure of restic is read, the wait for the lock,
// and odd messages.
package restic

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/andycondon/mc-managed/internal/guard/backup"
	"github.com/andycondon/mc-managed/internal/guard/settings"
	"github.com/andycondon/mc-managed/internal/resticcli"
	"github.com/andycondon/mc-managed/internal/run"
	"github.com/andycondon/mc-managed/internal/runbook"
	"github.com/andycondon/mc-managed/internal/wire"
)

// callLimit is the longest one call of restic may take. The first backup of a big
// world is a long one.
const callLimit = 3 * time.Hour

// lockWait is how long a call waits for the store's lock, as when another backup or
// an offsite copy has it. The game is stopped meanwhile for every job but a restore by
// hand, which runs while people play.
const lockWait = "5m"

// host is the host that every backup is made as, since each run's container has a
// name of its own.
const host = "minecraft"

// The tags of every backup, each followed by its value. The release's tag is in package
// resticcli, with the protection's.
const (
	versionTag     = "version="
	dataVersionTag = "data-version="
)

// exitSkipped is restic's exit code when some of the world couldn't be read, and the
// backup lacks it.
const exitSkipped = 3

// Store is a restic store in a folder.
type Store struct {
	Runner run.Runner
	Folder string
	// Terrain says that the store is the terrain's own, not the world's. It decides what
	// the owner is told to do when the store is damaged.
	Terrain bool
}

// ID is backup.Store's. It takes no lock, so it never waits for one.
func (s Store) ID(ctx context.Context) (string, error) {
	got, err := s.restic(ctx, "", "cat", "config", "--no-lock")
	if err != nil {
		return "", err
	}
	if err := s.failure("cat config", got); err != nil {
		return "", err
	}
	return resticcli.ID(got.Stdout)
}

// Snapshots returns every backup in the store, the oldest first. It takes no lock, so
// it works on a store that can only be read, and never waits. What a backup's tags don't
// say, as when another program made it, is left empty.
func (s Store) Snapshots(ctx context.Context) ([]wire.Snapshot, error) {
	listed, err := s.list(ctx)
	if err != nil {
		return nil, err
	}
	var all []wire.Snapshot
	for _, one := range listed {
		// tagged returns what follows the start of a tag, or "" when there is no such tag.
		tagged := func(start string) string {
			for _, tag := range one.Tags {
				if value, ok := strings.CutPrefix(tag, start); ok {
					return value
				}
			}
			return ""
		}
		snapshot := wire.Snapshot{
			ID: one.ID, Time: one.Time, Version: wire.GameVersion{Name: tagged(versionTag)},
			Release: tagged(resticcli.Release), Protected: slices.Contains(one.Tags, resticcli.Protected),
		}
		snapshot.Version.DataVersion, _ = strconv.Atoi(tagged(dataVersionTag))
		snapshot.ProtectedOn, _ = time.Parse(time.DateOnly, tagged(resticcli.ProtectedOn))
		all = append(all, snapshot)
	}
	slices.SortStableFunc(all, func(a, b wire.Snapshot) int { return a.Time.Compare(b.Time) })
	return all, nil
}

// listing is a backup as restic snapshots lists it.
type listing struct {
	ID   string    `json:"id"`
	Time time.Time `json:"time"`
	Tags []string  `json:"tags"`
}

// list returns every backup in the store as restic lists it. It takes no lock.
func (s Store) list(ctx context.Context) ([]listing, error) {
	got, err := s.restic(ctx, "", "snapshots", "--no-lock")
	if err != nil {
		return nil, err
	}
	if err := s.failure("snapshots", got); err != nil {
		return nil, err
	}
	var listed []listing
	if err := json.Unmarshal(got.Stdout, &listed); err != nil {
		return nil, errors.New("the backups that restic snapshots lists can't be read")
	}
	return listed, nil
}

// OnlyTerrain is backup.Store's.
func (s Store) OnlyTerrain(ctx context.Context) (bool, error) {
	listed, err := s.list(ctx)
	if err != nil {
		return false, err
	}
	other := func(one listing) bool { return !slices.Contains(one.Tags, resticcli.Terrain) }
	return !slices.ContainsFunc(listed, other), nil
}

// Protect is backup.Store's.
func (s Store) Protect(ctx context.Context, b wire.Snapshot) (string, error) {
	tags := append(worldTags(b.Version, b.Release), resticcli.Protected, resticcli.ProtectedOn+b.ProtectedOn.Format(time.DateOnly))
	args := make([]string, len(tags))
	for i, tag := range tags {
		args[i] = "--set=" + tag
	}
	ids, err := s.tag(ctx, []string{b.ID}, args...)
	if err != nil {
		return "", err
	}
	return ids[0], nil
}

// Unprotect is backup.Store's.
func (s Store) Unprotect(ctx context.Context, backups ...wire.Snapshot) error {
	if len(backups) == 0 {
		return nil // restic tag with no ID changes every backup
	}
	args := []string{"--remove=" + resticcli.Protected}
	var ids []string
	for _, b := range backups {
		ids = append(ids, b.ID)
		day := "--remove=" + resticcli.ProtectedOn + b.ProtectedOn.Format(time.DateOnly)
		if !b.ProtectedOn.IsZero() && !slices.Contains(args, day) {
			args = append(args, day)
		}
	}
	_, err := s.tag(ctx, ids, args...)
	return err
}

// Size is backup.Store's. It takes no lock, so it never waits for one.
func (s Store) Size(ctx context.Context, id string) (int64, error) {
	got, err := s.restic(ctx, "", "stats", "--no-lock", "--mode=restore-size", id)
	if err != nil {
		return 0, err
	}
	if err := s.failure("stats", got); err != nil {
		return 0, err
	}
	var stats struct {
		Size *int64 `json:"total_size"`
	}
	if err := json.Unmarshal(got.Stdout, &stats); err != nil || stats.Size == nil {
		return 0, errors.New("restic stats doesn't say how big the backup is")
	}
	return *stats.Size, nil
}

// Restore is backup.Store's. Like Save, it clears the locks of killed runs first.
func (s Store) Restore(ctx context.Context, id, folder string) error {
	if err := s.unlock(ctx); err != nil {
		return err
	}
	got, err := s.restic(ctx, "", "restore", "--quiet", "--retry-lock="+lockWait, "--target="+folder, id)
	if err != nil {
		return err
	}
	failed := s.failure("restore", got)
	if failed == nil {
		return nil
	}
	// Restic's last message only counts the errors, so the first about a file says why.
	first := unread(got.Stderr)
	if first == resticcli.Said(got.Stderr) {
		return failed
	}
	err = fmt.Errorf("%w: %s", failed, first)
	if saysDamage(first) {
		return s.damaged(err)
	}
	return err
}

// Growth is backup.Store's.
func (s Store) Growth(ctx context.Context, b backup.Backup) (int64, error) {
	got, err := s.backup(ctx, b, "--dry-run")
	if err != nil {
		return 0, err
	}
	if err := s.failure("backup --dry-run", got); err != nil {
		return 0, err
	}
	sum, err := summaryOf("backup --dry-run", got)
	return sum.Added, err
}

// Save is backup.Store's. It can be the first call of a job that takes the store's lock,
// so it clears the locks of killed runs. A backup that lacks files that couldn't be read is
// taken back out of the store, since it would pass for a whole one.
func (s Store) Save(ctx context.Context, b backup.Backup) (backup.Saved, error) {
	if err := s.unlock(ctx); err != nil {
		return backup.Saved{}, err
	}
	got, err := s.backup(ctx, b)
	if err != nil {
		return backup.Saved{}, err
	}
	failed := s.failure("backup", got)
	if failed != nil && got.ExitCode != exitSkipped {
		return backup.Saved{}, failed
	}
	sum, err := summaryOf("backup", got)
	switch {
	case failed != nil && err == nil && sum.ID != "":
		return backup.Saved{}, errors.Join(failed, s.forget(ctx, sum.ID))
	case failed != nil:
		return backup.Saved{}, failed
	case err != nil:
		return backup.Saved{}, err
	case sum.ID != "":
		return backup.Saved{ID: sum.ID, New: true}, nil
	}
	newest, err := s.newest(ctx)
	return backup.Saved{ID: newest}, err
}

// Trim is backup.Store's.
func (s Store) Trim(ctx context.Context, keep settings.Retention) error {
	return s.forget(ctx, resticcli.Trim(keep.Daily, keep.Weekly, keep.Monthly)...)
}

// Remove is backup.Store's.
func (s Store) Remove(ctx context.Context, backups ...wire.Snapshot) error {
	if len(backups) == 0 {
		return nil
	}
	ids := make([]string, len(backups))
	for i, b := range backups {
		ids[i] = b.ID
	}
	return s.forget(ctx, ids...)
}

// Prune is backup.Store's. It clears the locks of killed runs first, as Save does.
// Left to itself, restic keeps some of the data that no backup uses.
func (s Store) Prune(ctx context.Context) error {
	if err := s.unlock(ctx); err != nil {
		return err
	}
	got, err := s.restic(ctx, "", "prune", "--quiet", "--retry-lock="+lockWait, "--max-unused=0")
	if err != nil {
		return err
	}
	return s.failure("prune", got)
}

// Check is backup.Store's.
func (s Store) Check(ctx context.Context) error {
	got, err := s.restic(ctx, "", "check", "--retry-lock="+lockWait)
	if err != nil {
		return err
	}
	return s.failure("check", got)
}

// backup runs restic backup. It runs in the world's folder and backs up ".", or the
// terrain files by their paths from there, so that the backup holds nothing of the folders
// above, whose times change though the world doesn't. The newest backup of all is the one
// to compare with.
func (s Store) backup(ctx context.Context, b backup.Backup, more ...string) (run.Result, error) {
	args := []string{"backup", "--quiet", "--retry-lock=" + lockWait, "--host=" + host, "--group-by=", "--skip-if-unchanged"}
	for _, tag := range worldTags(b.Version, b.Release) {
		args = append(args, "--tag="+tag)
	}
	for _, skip := range b.Skip {
		args = append(args, "--exclude="+literal.Replace(filepath.Clean(skip)))
	}
	args = append(args, more...)
	if len(b.Terrain) == 0 {
		return s.restic(ctx, b.Folder, append(args, ".")...)
	}
	// After "--", a path that starts with "-" is no flag.
	args = append(args, "--tag="+resticcli.Terrain, "--")
	return s.restic(ctx, b.Folder, append(args, b.Terrain...)...)
}

// worldTags are the tags that say what a backup holds. A release of "" has none.
func worldTags(version wire.GameVersion, release string) []string {
	tags := []string{versionTag + version.Name, fmt.Sprintf("%s%d", dataVersionTag, version.DataVersion)}
	if release != "" {
		tags = append(tags, resticcli.Release+release)
	}
	return tags
}

// tag runs restic tag on the backups with these IDs and returns their new ones. Restic
// ends well even when it couldn't change a backup, so what it says it changed is counted.
func (s Store) tag(ctx context.Context, ids []string, args ...string) ([]string, error) {
	args = append([]string{"tag", "--retry-lock=" + lockWait}, args...)
	got, err := s.restic(ctx, "", append(args, ids...)...)
	if err != nil {
		return nil, err
	}
	if err := s.failure("tag", got); err != nil {
		return nil, err
	}
	var changed []string
	for line := range bytes.Lines(got.Stdout) {
		var m struct {
			Type string `json:"message_type"`
			ID   string `json:"new_snapshot_id"`
		}
		if json.Unmarshal(line, &m) == nil && m.Type == "changed" && m.ID != "" {
			changed = append(changed, m.ID)
		}
	}
	if len(changed) < len(ids) {
		return nil, fmt.Errorf("restic tag changed %d of %d backups: %s", len(changed), len(ids), resticcli.Said(got.Stderr))
	}
	return changed, nil
}

// literal makes a path match only itself where restic takes a pattern.
var literal = strings.NewReplacer(`\`, `\\`, `*`, `\*`, `?`, `\?`, `[`, `\[`)

// unlock removes the locks that a killed restic left in the store, which would stop
// every later run. It leaves a live one, such as an offsite copy's: restic removes only a
// lock that is over 30 minutes old, or whose process has ended on this same host. Each
// job's container is a host of its own to restic, so here a killed job's lock goes only
// once it is that old. Until then nothing in it tells it from a live one, such as a
// restore's by hand, and it is left: a backup can be made beside the lock of a killed
// backup, but not a trim or a check.
func (s Store) unlock(ctx context.Context) error {
	got, err := s.restic(ctx, "", "unlock")
	if err != nil {
		return err
	}
	return s.failure("unlock", got)
}

// forget runs restic forget.
func (s Store) forget(ctx context.Context, args ...string) error {
	got, err := s.restic(ctx, "", append([]string{"forget", "--quiet", "--retry-lock=" + lockWait}, args...)...)
	if err != nil {
		return err
	}
	return s.failure("forget", got)
}

// newest returns the ID of the newest backup.
func (s Store) newest(ctx context.Context) (string, error) {
	got, err := s.restic(ctx, "", "snapshots", "--retry-lock="+lockWait, "latest")
	if err != nil {
		return "", err
	}
	if err := s.failure("snapshots", got); err != nil {
		return "", err
	}
	var snapshots []struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(got.Stdout, &snapshots); err != nil || len(snapshots) != 1 {
		return "", errors.New("restic snapshots doesn't say which backup is the newest")
	}
	return snapshots[0].ID, nil
}

// restic runs restic in dir, or in this program's own folder when dir is "". It
// keeps no cache, since the container goes when the job ends.
func (s Store) restic(ctx context.Context, dir string, args ...string) (run.Result, error) {
	ctx, cancel := context.WithTimeout(ctx, callLimit)
	defer cancel()
	args = append([]string{"--repo=" + s.Folder, "--insecure-no-password", "--no-cache", "--json"}, args...)
	return s.Runner.Run(ctx, run.Command{Name: "restic", Args: args, Dir: dir})
}

// damageSigns are the words in restic's messages that say the store is damaged. They
// are looked for in its last message, and after a failed restore also in its first
// about a file. The first sign is a check's. The number of errors in a check's summary
// says nothing: it is 1 for any failure, one to get the store's lock included.
var damageSigns = []string{"repository contains errors", "is damaged", "invalid data", "zero size", "ciphertext verification failed"}

// saysDamage reports whether a message of restic's has one of the damageSigns.
func saysDamage(message string) bool {
	return slices.ContainsFunc(damageSigns, func(sign string) bool { return strings.Contains(message, sign) })
}

// failure returns why restic failed at what it was doing, or nil when it didn't.
func (s Store) failure(doing string, got run.Result) error {
	switch got.ExitCode {
	case 0:
		return nil
	case resticcli.ExitNoStore:
		return fmt.Errorf("%w: restic finds none in its folder. Look for it first, such as on a disk that isn't mounted, and never make a new one in its place", backup.ErrNoStore)
	case resticcli.ExitInUse:
		return fmt.Errorf("restic %s: the store was still in use after %s, so run this again once the other job or copy is done. When none is running, a job that was killed left its lock, and a run that starts 30 minutes after that clears it", doing, lockWait)
	case exitSkipped:
		return fmt.Errorf("restic %s couldn't read all of the world, which user 1000 has to be able to read: %s", doing, unread(got.Stderr))
	}
	why := resticcli.Said(got.Stderr)
	err := fmt.Errorf("restic %s failed with exit code %d: %s", doing, got.ExitCode, why)
	if saysDamage(why) {
		return s.damaged(err)
	}
	return err
}

// damaged is the error of a store in which restic found damage, as err says. For the
// terrain's store it warns off another run of the job, since the next offsite copy could
// then replace the last good backup.
func (s Store) damaged(err error) error {
	if s.Terrain {
		return fmt.Errorf("%w: %w. Keep its offsite copy as it is, and don't run this job again before you have followed \"The terrain's store is damaged\" in %s", backup.ErrDamaged, err, runbook.BackupStore)
	}
	return fmt.Errorf("%w: %w. Keep the offsite copy as it is until you know how bad it is: see %s", backup.ErrDamaged, err, runbook.BackupStore)
}

// unread returns what restic said of the first file that it couldn't read, its path
// included, or its last message when it named none.
func unread(stderr []byte) string {
	for line := range bytes.Lines(stderr) {
		var m struct {
			Error struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if json.Unmarshal(line, &m) == nil && m.Error.Message != "" {
			return m.Error.Message
		}
	}
	return resticcli.Said(stderr)
}

// summary is the message that restic's backup ends with.
type summary struct {
	Type  string `json:"message_type"`
	ID    string `json:"snapshot_id"`       // "" when it made none
	Added int64  `json:"data_added_packed"` // what it adds to the store, in bytes
}

// summaryOf finds the summary in what restic wrote.
func summaryOf(doing string, got run.Result) (summary, error) {
	for line := range bytes.Lines(got.Stdout) {
		var sum summary
		if json.Unmarshal(line, &sum) == nil && sum.Type == "summary" {
			return sum, nil
		}
	}
	return summary{}, fmt.Errorf("restic %s doesn't say how it went", doing)
}
