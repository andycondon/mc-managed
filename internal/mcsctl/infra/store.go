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

// The services in the compose file of the backup job and the terrain job, and the folder
// in the container of each that its store is mounted at.
const (
	backupJob  = "backup"
	terrainJob = "backup-terrain"
	storeAt    = "/backups"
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
	var store offsite.HostStore
	if store.Folder, store.ID, err = jobStore(job, backupJob); err != nil {
		return offsite.HostStore{}, err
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
		n, err := retention.Count(cmp.Or(setting(job, count.setting), count.unset), count.least)
		if err != nil {
			return offsite.HostStore{}, fmt.Errorf("%s of the %s service in the game's compose file in the infra repo %w", count.setting, backupJob, err)
		}
		*count.to = n
	}
	value := cmp.Or(setting(job, "MCS_PROTECT_FOR"), protection.DefaultProtectFor)
	if store.ProtectFor, err = duration.Parse(value); err != nil || store.ProtectFor < retention.LeastProtectDays*24*time.Hour {
		return offsite.HostStore{}, fmt.Errorf("MCS_PROTECT_FOR of the %s service in the game's compose file in the infra repo is %q: use a length of time of %dd or more, written like 30d or 36h", backupJob, value, retention.LeastProtectDays)
	}
	return store, nil
}

// TerrainStore returns what the host's terrain job is told of its store, by the compose
// file as last committed in the clone. found says whether the file has that job; a file
// without it is a server without terrain backups, and no error.
func (r Repo) TerrainStore(ctx context.Context) (store offsite.TerrainStore, found bool, err error) {
	compose, err := r.committed(ctx)
	if err != nil {
		return offsite.TerrainStore{}, false, err
	}
	return terrainStore(compose)
}

func terrainStore(compose []byte) (offsite.TerrainStore, bool, error) {
	job, err := find(compose, "services", terrainJob)
	if err != nil || job == nil {
		return offsite.TerrainStore{}, false, err
	}
	folder, id, err := jobStore(job, terrainJob)
	if err != nil {
		return offsite.TerrainStore{}, true, err
	}
	return offsite.TerrainStore{Folder: folder, ID: id}, true, nil
}

// jobStore returns the folder on the host that the job of the service name mounts its
// store from, and the ID that the job is told the store has.
func jobStore(job *yaml.Node, name string) (folder, id string, err error) {
	var volumes []mount
	if value := lookUp(job, "volumes"); value != nil {
		if err := value.Decode(&volumes); err != nil {
			return "", "", fmt.Errorf("the %s service's volumes in the infra repo can't be read: %w", name, err)
		}
	}
	for _, m := range volumes {
		if m.Target == storeAt {
			folder = m.Source
		}
	}
	if !path.IsAbs(folder) {
		return "", "", fmt.Errorf("the %s service in the game's compose file in the infra repo has to mount the store at %s from a folder on the host, written as its full path", name, storeAt)
	}
	if id = setting(job, "MCS_STORE_ID"); id == "" {
		return "", "", fmt.Errorf("the %s service in the game's compose file in the infra repo doesn't set MCS_STORE_ID", name)
	}
	return folder, id, nil
}

// setting returns one of the job's settings, or "" when it isn't set.
func setting(job *yaml.Node, name string) string {
	var text string
	value := lookUp(lookUp(job, "environment"), name)
	if value == nil || value.Decode(&text) != nil {
		return ""
	}
	return text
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
