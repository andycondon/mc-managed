// Package infra reads and changes the infra repo, through its clone on the owner's
// machine.
package infra

import (
	"context"
	"errors"
	"fmt"
	"time"

	"go.yaml.in/yaml/v3"

	"github.com/andycondon/mc-managed/internal/run"
)

// Repo is the infra repo's clone, and the game's compose file in it. It is a
// hold.Repo.
type Repo struct {
	Runner      run.Runner // runs git, and make for the infra repo's own check
	Clone       string     // the clone's folder, a full path
	ComposeFile string     // a path inside Clone
}

// game is the game's service in the compose file.
const game = "minecraft"

// How long git may take.
const (
	gitLimit    = 10 * time.Second // to read the clone, or to take a commit back in it
	commitLimit = 2 * time.Minute  // to run the infra repo's own check, and to commit, which may run it again
	pushLimit   = time.Minute
)

// Held says whether the game is held: the compose file, as last committed in the
// clone, sets the game to 0 replicas. An edit that isn't committed holds nothing,
// so it doesn't count.
func (r Repo) Held(ctx context.Context) (bool, error) {
	compose, err := r.committed(ctx)
	if err != nil {
		return false, err
	}
	return held(compose)
}

// committed returns the compose file as last committed in the clone.
func (r Repo) committed(ctx context.Context) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, gitLimit)
	defer cancel()
	// The ./ makes git take the path from the clone's folder.
	got, err := r.Runner.Run(ctx, run.Command{Name: "git", Args: []string{"-C", r.Clone, "show", "HEAD:./" + r.ComposeFile}})
	if err != nil {
		return nil, err
	}
	if got.ExitCode != 0 {
		return nil, errors.New("git can't read the game's compose file, as last committed, in the infra repo's clone: check the infra-clone and compose-file settings")
	}
	return got.Stdout, nil
}

func held(compose []byte) (bool, error) {
	var file struct {
		Services map[string]struct {
			Deploy struct {
				Replicas *int `yaml:"replicas"` // nil when it isn't set, which means 1
			} `yaml:"deploy"`
		} `yaml:"services"`
	}
	if err := yaml.Unmarshal(compose, &file); err != nil {
		return false, fmt.Errorf("the game's compose file in the infra repo can't be read: %w", err)
	}
	service, ok := file.Services[game]
	if !ok {
		return false, fmt.Errorf("the game's compose file in the infra repo has no %s service: check the compose-file setting", game)
	}
	return service.Deploy.Replicas != nil && *service.Deploy.Replicas == 0, nil
}
