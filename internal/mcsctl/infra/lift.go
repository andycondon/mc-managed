package infra

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"

	"github.com/andycondon/mc-managed/internal/mcsctl/hold"
	"github.com/andycondon/mc-managed/internal/mcsctl/release"
	"github.com/andycondon/mc-managed/internal/run"
)

// Lift commits and pushes the game's compose file with the hold lifted, in one
// commit that holds nothing else. The same commit pins the release pin; nil leaves
// the current release. An error is as change's.
func (r Repo) Lift(ctx context.Context, message string, pin *release.Release) error {
	return r.change(ctx, message, func(compose []byte) ([]byte, error) {
		compose, err := lifted(compose)
		if err != nil || pin == nil {
			return compose, err
		}
		return Pin(*pin)(compose)
	})
}

// change commits and pushes the game's compose file as edit returns it, in one
// commit that holds nothing else, once the infra repo's own check has passed it.
//
// After an error the clone is as it was, so it still says whether the game is held,
// unless the error is hold.ErrCommitLeft. A failed push is as push's error. When
// ctx ends during the commit, git isn't stopped, since that can leave the clone
// locked: the commit is finished first and then taken back. Ctrl-C in a terminal
// reaches git too, which then ends by itself.
func (r Repo) change(ctx context.Context, message string, edit func(compose []byte) ([]byte, error)) error {
	before, err := r.committed(ctx)
	if err != nil {
		return err
	}
	path := filepath.Join(r.Clone, r.ComposeFile)
	switch now, err := os.ReadFile(path); {
	case err != nil:
		return err
	case !bytes.Equal(now, before):
		return fmt.Errorf("%s has edits that aren't committed: commit them, or put the file back", path)
	}
	after, err := edit(before)
	if err != nil {
		return err
	}
	// It is the same when an earlier run was cut off between its commit and its push.
	if bytes.Equal(after, before) {
		return r.push(ctx)
	}
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("nothing was committed in the infra repo: %w", err)
	}
	head, err := r.head(ctx)
	if err != nil {
		return err
	}
	if err := os.WriteFile(path, after, 0o600); err != nil {
		return errors.Join(err, os.WriteFile(path, before, 0o600))
	}
	_, err = r.git(ctx, gitLimit, "add", "--", "./"+r.ComposeFile)
	if err == nil {
		err = r.check(ctx)
	}
	if err == nil {
		_, err = r.git(context.WithoutCancel(ctx), commitLimit, "commit", "--quiet", "--message", message, "--", "./"+r.ComposeFile)
	}
	if err == nil {
		err = r.push(ctx)
	}
	if err != nil {
		// Even when ctx is what ended the push.
		return errors.Join(err, r.takeBack(context.WithoutCancel(ctx), head, before))
	}
	return nil
}

// push pushes the clone's commits. Its error is hold.ErrBehind when git refused to,
// and a hold.PushError for anything else.
func (r Repo) push(ctx context.Context) error {
	said, err := r.git(ctx, pushLimit, "push", "--quiet", "--porcelain")
	switch {
	case err == nil:
		return nil
	case refused(said):
		return hold.ErrBehind
	}
	return hold.PushError{Err: err}
}

// refused says whether git push refused every branch, by what it printed with
// --porcelain: a line for each, as "!", the branch and "[rejected] (fetch first)",
// with tabs between them. A "[remote rejected]" isn't one, since a pull may not help.
func refused(said string) bool {
	found := false
	for line := range strings.Lines(said) {
		branch := strings.Split(line, "\t")
		if len(branch) != 3 {
			continue // where it pushes to, or "Done"
		}
		if branch[0] != "!" || !strings.HasPrefix(branch[2], "[rejected]") {
			return false
		}
		found = true
	}
	return found
}

// check runs the infra repo's own check on what is staged. It sees what the owner
// has staged besides.
func (r Repo) check(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, commitLimit)
	defer cancel()
	got, err := r.Runner.Run(ctx, run.Command{Name: "make", Args: []string{"-C", r.Clone, "check"}})
	if err != nil {
		return fmt.Errorf("the infra repo's own check, `make check`: %w", err)
	}
	if got.ExitCode != 0 {
		said := strings.TrimSpace(string(got.Stdout) + string(got.Stderr))
		return fmt.Errorf("the infra repo's own check, `make check`, refused the commit, so put right what it names: %s", said)
	}
	return nil
}

// takeBack puts the clone back at the commit head, where the compose file was
// before. A git commit that failed may have made its commit all the same. The
// owner's other edits stay as they are, staged or not.
func (r Repo) takeBack(ctx context.Context, head string, before []byte) error {
	now, err := r.head(ctx)
	if err == nil && now != head {
		// --soft changes only HEAD, so it works even while the clone's index is locked.
		_, err = r.git(ctx, gitLimit, "reset", "--quiet", "--soft", head)
	}
	if err != nil {
		return errors.Join(hold.ErrCommitLeft, err)
	}
	_, err = r.git(ctx, gitLimit, "restore", "--staged", "--", "./"+r.ComposeFile)
	return errors.Join(err, os.WriteFile(filepath.Join(r.Clone, r.ComposeFile), before, 0o600))
}

// head returns the ID of the clone's last commit.
func (r Repo) head(ctx context.Context) (string, error) {
	id, err := r.git(ctx, gitLimit, "rev-parse", "HEAD")
	return strings.TrimSpace(id), err
}

// git runs a git command in the clone, and returns what it printed, also when it
// failed. Its error has what git said, or the infra repo's own check.
func (r Repo) git(ctx context.Context, limit time.Duration, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	got, err := r.Runner.Run(ctx, run.Command{Name: "git", Args: append([]string{"-C", r.Clone}, args...)})
	if err != nil {
		return "", fmt.Errorf("git %s in the infra repo's clone: %w", args[0], err)
	}
	if got.ExitCode != 0 {
		said := strings.TrimSpace(string(got.Stdout) + string(got.Stderr))
		return string(got.Stdout), fmt.Errorf("git %s failed in the infra repo's clone: %s", args[0], said)
	}
	return string(got.Stdout), nil
}

// asks are the settings by which a hold tells each job what to do. They are empty
// when nothing is asked of the job.
var asks = []struct{ service, setting string }{
	{"protect", "MCS_NEXT_RELEASE"},
	{"protect", nextVersion},
	{"protect", "MCS_NEXT_DATA_VERSION"},
	{"protect", acceptCut},
	{"undo", undoID},
	{"undo", undoTo},
}

// lifted returns the compose file with the hold lifted: the game back at 1
// replica, and nothing asked of a job. The owner edits this file too, so
// everything else in it stays as it is, comments included.
func lifted(compose []byte) ([]byte, error) {
	replicas, err := find(compose, "services", game, "deploy", "replicas")
	if err != nil {
		return nil, err
	}
	if replicas != nil && replicas.Value == "0" {
		if compose, err = put(compose, replicas, "1"); err != nil {
			return nil, err
		}
	}
	if compose, err = cleared(compose, nil); err != nil {
		return nil, err
	}
	still, err := held(compose)
	if err != nil {
		return nil, err
	}
	if still { // as when replicas comes from an anchor
		return nil, errors.New("mcsctl can't lift the hold in the game's compose file in the infra repo: write the game's replicas in its own deploy section")
	}
	if err := stillAsked(compose); err != nil {
		return nil, err
	}
	return compose, nil
}

// cleared returns the compose file with each of asks empty, except those in keep.
func cleared(compose []byte, keep map[string]string) ([]byte, error) {
	for _, ask := range asks {
		if _, ok := keep[ask.setting]; ok {
			continue
		}
		// Each put moves what follows it, so each value is looked up afresh.
		value, err := find(compose, "services", ask.service, "environment", ask.setting)
		if err != nil {
			return nil, err
		}
		if value == nil || (value.Kind == yaml.ScalarNode && value.Value == "") {
			continue
		}
		if compose, err = put(compose, value, `""`); err != nil {
			return nil, err
		}
	}
	return compose, nil
}

// stillAsked is an error when the compose file still asks something of a job, as
// when a setting comes from an anchor.
func stillAsked(compose []byte) error {
	var file struct {
		Services map[string]struct {
			Environment yaml.Node `yaml:"environment"`
		} `yaml:"services"`
	}
	if err := yaml.Unmarshal(compose, &file); err != nil {
		return fmt.Errorf("the game's compose file in the infra repo can't be read: %w", err)
	}
	for _, ask := range asks {
		service, ok := file.Services[ask.service]
		if !ok || service.Environment.IsZero() {
			continue
		}
		var settings map[string]any
		if err := service.Environment.Decode(&settings); err != nil {
			return fmt.Errorf("the %s service's environment in the infra repo can't be read: %w", ask.service, err)
		}
		if value := settings[ask.setting]; value != nil && value != "" {
			return fmt.Errorf("mcsctl can't clear %s in the game's compose file in the infra repo: write it in the %s service's own environment section", ask.setting, ask.service)
		}
	}
	return nil
}

// find returns the value at a path of keys in the compose file, or nil when a key
// isn't there. It is an error when something on the way isn't a list of keys and
// values written in place.
func find(compose []byte, path ...string) (*yaml.Node, error) {
	var file yaml.Node
	if err := yaml.Unmarshal(compose, &file); err != nil {
		return nil, fmt.Errorf("the game's compose file in the infra repo can't be read: %w", err)
	}
	if len(file.Content) == 0 {
		return nil, nil
	}
	at := file.Content[0]
	for i, key := range path {
		if at.Kind != yaml.MappingNode {
			return nil, fmt.Errorf("the game's compose file in the infra repo needs %s written in place, as `key: value` lines", strings.Join(path[:i], "."))
		}
		var next *yaml.Node
		for j := 0; j < len(at.Content); j += 2 {
			if at.Content[j].Value == key {
				next = at.Content[j+1]
			}
		}
		if next == nil || next.Tag == "!!null" {
			return nil, nil
		}
		at = next
	}
	return at, nil
}

// put returns the compose file with text in the place of value, which find found
// in it. Every other byte stays as it is.
func put(compose []byte, value *yaml.Node, text string) ([]byte, error) {
	old := value.Value
	switch value.Style {
	case yaml.DoubleQuotedStyle:
		old = `"` + old + `"`
	case yaml.SingleQuotedStyle:
		old = `'` + old + `'`
	}
	lines := strings.SplitAfter(string(compose), "\n")
	line := []rune(lines[value.Line-1]) // yaml counts columns in characters, not bytes
	before, after := string(line[:value.Column-1]), string(line[value.Column-1:])
	after, ok := strings.CutPrefix(after, old)
	if value.Kind != yaml.ScalarNode || !ok {
		return nil, cantChange(value.Line)
	}
	lines[value.Line-1] = before + text + after
	return []byte(strings.Join(lines, "")), nil
}

// cantChange is the error for a value, on that line of the compose file, that
// mcsctl can't change.
func cantChange(line int) error {
	return fmt.Errorf("mcsctl can't change line %d of the game's compose file in the infra repo: write its value plainly, on one line", line)
}
