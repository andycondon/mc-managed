package hourly_test

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/andycondon/mc-managed/internal/mcsctl/hourly"
	"github.com/andycondon/mc-managed/internal/run"
)

// fakeLaunchctl keeps the commands it is given. It answers each launchctl verb
// with the result and the error given for it, or else with success.
type fakeLaunchctl struct {
	ran     []run.Command
	results map[string]run.Result
	errs    map[string]error
}

func (f *fakeLaunchctl) Run(_ context.Context, c run.Command) (run.Result, error) {
	f.ran = append(f.ran, c)
	return f.results[c.Args[0]], f.errs[c.Args[0]]
}

func newJob(t *testing.T, launchctl run.Runner) hourly.Job {
	t.Helper()
	return hourly.Job{
		Runner:  launchctl,
		Folder:  t.TempDir(),
		UID:     501,
		Program: "/Users/sam/Tools & Games/mcsctl",
		Path:    "/opt/homebrew/bin:/usr/bin:/bin",
		Log:     "/Users/sam/mcsctl/watch.log",
	}
}

func read(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func command(args ...string) run.Command { return run.Command{Name: "launchctl", Args: args} }

func TestTheJobRunsHourlyAndAtLogin(t *testing.T) {
	// A first set up finds no job to take out.
	launchctl := &fakeLaunchctl{results: map[string]run.Result{"bootout": {ExitCode: 3}}}
	job := newJob(t, launchctl)
	if err := job.SetUp(t.Context()); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(job.Folder, "mcsctl.watch.plist")
	if got, want := read(t, file), read(t, "testdata/job.plist"); got != want {
		t.Errorf("the job's file is\n%s\nwant\n%s", got, want)
	}
	want := []run.Command{command("bootout", "gui/501/mcsctl.watch"), command("bootstrap", "gui/501", file)}
	if !reflect.DeepEqual(launchctl.ran, want) {
		t.Errorf("ran %v, want %v", launchctl.ran, want)
	}
}

func TestSettingUpAgainLeavesOneJob(t *testing.T) {
	launchctl := &fakeLaunchctl{}
	job := newJob(t, launchctl)
	if err := job.SetUp(t.Context()); err != nil {
		t.Fatal(err)
	}
	job.Program = "/opt/homebrew/bin/mcsctl"
	if err := job.SetUp(t.Context()); err != nil {
		t.Fatal(err)
	}
	files, err := os.ReadDir(job.Folder)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 1 {
		t.Fatalf("the folder has %v, want one file", files)
	}
	if got := read(t, filepath.Join(job.Folder, files[0].Name())); !strings.Contains(got, "<string>"+job.Program+"</string>") {
		t.Errorf("the job's file doesn't run %s:\n%s", job.Program, got)
	}
	var verbs []string
	for _, c := range launchctl.ran {
		verbs = append(verbs, c.Args[0])
	}
	if want := []string{"bootout", "bootstrap", "bootout", "bootstrap"}; !reflect.DeepEqual(verbs, want) {
		t.Errorf("ran %v, want %v", verbs, want)
	}
}

func TestAJobThatCannotBeLoadedIsAnError(t *testing.T) {
	gone := errors.New("launchctl can't be run: not found")
	for name, c := range map[string]struct {
		launchctl *fakeLaunchctl
		says      []string
	}{
		"bootstrap fails": {
			&fakeLaunchctl{results: map[string]run.Result{"bootstrap": {ExitCode: 5, Stderr: []byte("Bootstrap failed: 5: Input/output error\nTry again as root.\n")}}},
			[]string{"exit code 5: Bootstrap failed: 5: Input/output error"},
		},
		"bootout can't be run":   {&fakeLaunchctl{errs: map[string]error{"bootout": gone}}, []string{gone.Error()}},
		"bootstrap can't be run": {&fakeLaunchctl{errs: map[string]error{"bootstrap": gone}}, []string{gone.Error()}},
	} {
		t.Run(name, func(t *testing.T) {
			err := newJob(t, c.launchctl).SetUp(t.Context())
			if err == nil {
				t.Fatal("SetUp said nothing was wrong")
			}
			for _, want := range c.says {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("error %q doesn't say %q", err, want)
				}
			}
			if strings.Contains(err.Error(), "as root") {
				t.Errorf("error %q has more than the first line", err)
			}
		})
	}
}

func TestTakingTheJobDownLeavesNothing(t *testing.T) {
	launchctl := &fakeLaunchctl{}
	job := newJob(t, launchctl)
	if err := job.SetUp(t.Context()); err != nil {
		t.Fatal(err)
	}
	launchctl.ran = nil
	if err := job.TakeDown(t.Context()); err != nil {
		t.Fatal(err)
	}
	files, err := os.ReadDir(job.Folder)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 0 {
		t.Errorf("the folder has %v, want nothing", files)
	}
	if want := []run.Command{command("bootout", "gui/501/mcsctl.watch")}; !reflect.DeepEqual(launchctl.ran, want) {
		t.Errorf("ran %v, want %v", launchctl.ran, want)
	}
}

func TestTakingDownNoJobIsNoFailure(t *testing.T) {
	job := newJob(t, &fakeLaunchctl{results: map[string]run.Result{"bootout": {ExitCode: 3}}})
	job.Folder = filepath.Join(job.Folder, "LaunchAgents")
	if err := job.TakeDown(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(job.Folder); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("looking at the folder gave %v, want none there", err)
	}
}

func TestAJobThatCannotBeUnloadedStillLosesItsFile(t *testing.T) {
	gone := errors.New("launchctl can't be run: not found")
	for name, c := range map[string]struct {
		launchctl *fakeLaunchctl
		says      string
	}{
		"bootout fails": {
			&fakeLaunchctl{results: map[string]run.Result{"bootout": {ExitCode: 5, Stderr: []byte("Boot-out failed: 5: Input/output error\nTry again as root.\n")}}},
			"exit code 5: Boot-out failed: 5: Input/output error",
		},
		"bootout can't be run": {&fakeLaunchctl{errs: map[string]error{"bootout": gone}}, gone.Error()},
	} {
		t.Run(name, func(t *testing.T) {
			job := newJob(t, c.launchctl)
			file := filepath.Join(job.Folder, "mcsctl.watch.plist")
			if err := os.WriteFile(file, []byte("job"), 0o600); err != nil {
				t.Fatal(err)
			}
			err := job.TakeDown(t.Context())
			if err == nil {
				t.Fatal("TakeDown said nothing was wrong")
			}
			if !strings.Contains(err.Error(), c.says) {
				t.Errorf("error %q doesn't say %q", err, c.says)
			}
			if strings.Contains(err.Error(), "as root") {
				t.Errorf("error %q has more than the first line", err)
			}
			if _, err := os.Stat(file); !errors.Is(err, fs.ErrNotExist) {
				t.Errorf("looking at the job's file gave %v, want it gone", err)
			}
		})
	}
}

func TestAJobFileThatCannotBeRemovedIsAnError(t *testing.T) {
	launchctl := &fakeLaunchctl{}
	job := newJob(t, launchctl)
	// A folder with something in it, in the file's place, can't be removed.
	if err := os.MkdirAll(filepath.Join(job.Folder, "mcsctl.watch.plist", "in-the-way"), 0o700); err != nil {
		t.Fatal(err)
	}
	err := job.TakeDown(t.Context())
	if err == nil || !strings.Contains(err.Error(), "the hourly job's file can't be removed") {
		t.Errorf("error %v, want one that says the file can't be removed", err)
	}
	if want := []run.Command{command("bootout", "gui/501/mcsctl.watch")}; !reflect.DeepEqual(launchctl.ran, want) {
		t.Errorf("ran %v, want %v", launchctl.ran, want)
	}
}
