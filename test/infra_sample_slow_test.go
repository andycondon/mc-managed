//go:build slow

package test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/andycondon/mc-managed/internal/slowtest"
)

// sampleClone is a clone of an infra repo with the sample as its one commit.
func sampleClone(t *testing.T) string {
	t.Helper()
	clone := t.TempDir()
	if err := os.CopyFS(clone, os.DirFS(filepath.Join(root, "samples", "infra-repo"))); err != nil {
		t.Fatal(err)
	}
	inClone(t, clone, "git", "init", "-q", "-b", "main")
	inClone(t, clone, "git", "config", "user.name", "Sam")
	inClone(t, clone, "git", "config", "user.email", "sam@example.com")
	inClone(t, clone, "make", "hooks")
	inClone(t, clone, "git", "add", ".")
	inClone(t, clone, "git", "commit", "-q", "-m", "The sample") // the hook runs the check
	return clone
}

// inClone runs a command in the clone, which must work.
func inClone(t *testing.T, clone, name string, args ...string) {
	t.Helper()
	if out, err := slowtest.Run(t, clone, name, args...); err != nil {
		t.Fatalf("%s %s: %v\n%s", name, strings.Join(args, " "), err, out)
	}
}

// edit changes one file of the clone, and stages it.
func edit(t *testing.T, clone, file, before, after string) {
	t.Helper()
	path := filepath.Join(clone, file)
	old, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(old), before) {
		t.Fatalf("%s has no %q", file, before)
	}
	if err := os.WriteFile(path, []byte(strings.Replace(string(old), before, after, 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	inClone(t, clone, "git", "add", file)
}

const (
	sampleCompose = "server/minecraft/compose.yaml"
	sampleDeploy  = "server/minecraft/.doco-cd.yaml"
	// terrainStore is the terrain job's mount of its store.
	terrainStore = "source: /srv/minecraft/terrain-backups, target: /backups, bind: {create_host_path: false}"
)

func TestTheSampleInfraReposCheckRefuses(t *testing.T) {
	for name, tt := range map[string]struct{ file, before, after, want string }{
		"a compose file that doesn't parse":     {sampleCompose, "\nservices:\n", "\nservices: [\n", sampleCompose},
		"a stop with too little time":           {sampleCompose, "stop_grace_period: 20m", "stop_grace_period: 15m", "stop_grace_period has to be longer"},
		"a stop with no announced delay":        {sampleCompose, `STOP_DURATION: "600"`, `STOP_DURATION: ""`, "needs STOP_SERVER_ANNOUNCE_DELAY and STOP_DURATION"},
		"a restart shorter than the stop":       {sampleDeploy, "restart_timeout: 25m", "restart_timeout: 20m", "restart_timeout"},
		"a start before the first release":      {sampleCompose, "replicas: 0", "replicas: 1", "has no Minecraft version yet"},
		"a store that Docker would make":        {sampleCompose, "bind: {create_host_path: false}", "bind: {create_host_path: true}", "backup has to mount /backups"},
		"a store with Docker's own way to make": {sampleCompose, ", bind: {create_host_path: false}", "", "backup has to mount /backups"},
		"a terrain store that Docker would make": {
			sampleCompose, terrainStore, strings.Replace(terrainStore, "false", "true", 1), "backup-terrain has to mount /backups",
		},
		"a terrain store with Docker's own way to make": {
			sampleCompose, terrainStore, strings.TrimSuffix(terrainStore, ", bind: {create_host_path: false}"), "backup-terrain has to mount /backups",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			clone := sampleClone(t)
			edit(t, clone, tt.file, tt.before, tt.after)
			if out, err := slowtest.Run(t, clone, "make", "check"); err == nil || !strings.Contains(out, tt.want) {
				t.Errorf("got %v, want it refused with %q:\n%s", err, tt.want, out)
			}
		})
	}
}

// An owner without Distant Horizons deletes the terrain job.
func TestTheSampleInfraReposCheckLetsTheTerrainJobBeLeftOut(t *testing.T) {
	t.Parallel()
	clone := sampleClone(t)
	compose, err := os.ReadFile(filepath.Join(clone, sampleCompose))
	if err != nil {
		t.Fatal(err)
	}
	const start, next = "\n  backup-terrain:\n", "\n  status:\n"
	_, rest, found := strings.Cut(string(compose), start)
	job, _, ends := strings.Cut(rest, next)
	if !found || !ends {
		t.Fatalf("%s has no terrain job before the status job", sampleCompose)
	}
	edit(t, clone, sampleCompose, start+job, "")
	inClone(t, clone, "make", "check")
}

func TestTheSampleInfraReposCheckRefusesASecretInTheOpen(t *testing.T) {
	t.Parallel()
	clone := sampleClone(t)
	if err := os.WriteFile(filepath.Join(clone, "server", "secrets.env"), []byte("RCON_PASSWORD=open\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	inClone(t, clone, "git", "add", ".")
	out, err := slowtest.Run(t, clone, "git", "commit", "-m", "A secret")
	if err == nil || !strings.Contains(out, "server/secrets.env: not encrypted") || strings.Contains(out, "=open") {
		t.Errorf("got %v, want the commit refused, without the secret:\n%s", err, out)
	}
}

func TestTheSampleInfraReposCheckWantsAHoldBeforeAVersion(t *testing.T) {
	t.Parallel()
	clone := sampleClone(t)
	const held, runs = "replicas: 0", "replicas: 1"
	// The sample holds the game, so the first release may set its version.
	edit(t, clone, sampleCompose, `VERSION: ""`, `VERSION: "1.21.11"`)
	edit(t, clone, sampleCompose, held, runs)
	inClone(t, clone, "git", "commit", "-q", "-m", "A release")

	edit(t, clone, sampleCompose, `VERSION: "1.21.11"`, `VERSION: "1.21.12"`)
	if out, err := slowtest.Run(t, clone, "make", "check"); err == nil || !strings.Contains(out, "no hold in the commit before") {
		t.Errorf("got %v, want it refused for want of a hold:\n%s", err, out)
	}
	inClone(t, clone, "env", "ALLOW_VERSION_CHANGE=1", "make", "check")
}
