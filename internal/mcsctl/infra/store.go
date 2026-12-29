package infra

import (
	"cmp"
	"context"
	"fmt"
	"path"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"

	"github.com/andycondon/mc-managed/internal/duration"
	"github.com/andycondon/mc-managed/internal/mcsctl/offsite"
	"github.com/andycondon/mc-managed/internal/protection"
	"github.com/andycondon/mc-managed/internal/retention"
)

// The backup job's service in the compose file, and the folder in its container that the
// store is mounted at.
const (
	backupJob = "backup"
	storeAt   = "/backups"
)

// HostStore returns what the host's backup job is told of its store, by the compose file
// as last committed in the clone.
func (r Repo) HostStore(ctx context.Context) (offsite.HostStore, error) {
	compose, err := r.committed(ctx)
	if err != nil {
		return offsite.HostStore{}, err
	}
	return hostStore(compose)
}

func hostStore(compose []byte) (offsite.HostStore, error) {
	job, err := find(compose, "services", backupJob)
	if err != nil {
		return offsite.HostStore{}, err
	}
	var volumes []mount
	if value := lookUp(job, "volumes"); value != nil {
		if err := value.Decode(&volumes); err != nil {
			return offsite.HostStore{}, fmt.Errorf("the %s service's volumes in the infra repo can't be read: %w", backupJob, err)
		}
	}
	var store offsite.HostStore
	for _, m := range volumes {
		if m.Target == storeAt {
			store.Folder = m.Source
		}
	}
	if !path.IsAbs(store.Folder) {
		return offsite.HostStore{}, fmt.Errorf("the %s service in the game's compose file in the infra repo has to mount the store at %s from a folder on the host, written as its full path", backupJob, storeAt)
	}
	// read returns one of the job's settings, or "" when it isn't set.
	read := func(setting string) string {
		var text string
		value := lookUp(lookUp(job, "environment"), setting)
		if value == nil || value.Decode(&text) != nil {
			return ""
		}
		return text
	}
	if store.ID = read("MCS_STORE_ID"); store.ID == "" {
		return offsite.HostStore{}, fmt.Errorf("the %s service in the game's compose file in the infra repo doesn't set MCS_STORE_ID", backupJob)
	}
	for _, count := range []struct {
		setting string
		unset   string // the value when it isn't set, or ""
		least   int
		to      *int
	}{
		{"MCS_KEEP_DAILY", "", retention.LeastDaily, &store.Keep.Daily},
		{"MCS_KEEP_WEEKLY", "", retention.LeastWeekly, &store.Keep.Weekly},
		{"MCS_KEEP_MONTHLY", "", retention.LeastMonthly, &store.Keep.Monthly},
		{"MCS_KEEP_RELEASES", protection.DefaultKeepReleases, retention.LeastReleases, &store.KeepReleases},
	} {
		n, err := retention.Count(cmp.Or(read(count.setting), count.unset), count.least)
		if err != nil {
			return offsite.HostStore{}, fmt.Errorf("%s of the %s service in the game's compose file in the infra repo %w", count.setting, backupJob, err)
		}
		*count.to = n
	}
	value := cmp.Or(read("MCS_PROTECT_FOR"), protection.DefaultProtectFor)
	if store.ProtectFor, err = duration.Parse(value); err != nil || store.ProtectFor < retention.LeastProtectDays*24*time.Hour {
		return offsite.HostStore{}, fmt.Errorf("MCS_PROTECT_FOR of the %s service in the game's compose file in the infra repo is %q: use a length of time of %dd or more, written like 30d or 36h", backupJob, value, retention.LeastProtectDays)
	}
	return store, nil
}

// mount is one of a service's volumes.
type mount struct{ Source, Target string }

// UnmarshalYAML reads both of Compose's forms: source:target, and one with a key for each.
func (m *mount) UnmarshalYAML(value *yaml.Node) error {
	if value.Kind == yaml.ScalarNode {
		source, rest, _ := strings.Cut(value.Value, ":")
		target, _, _ := strings.Cut(rest, ":") // options such as ro may follow
		*m = mount{source, target}
		return nil
	}
	type keyed mount // without this method, which would call itself
	return value.Decode((*keyed)(m))
}
