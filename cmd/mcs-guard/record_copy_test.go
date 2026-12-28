package main

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// recordCopy runs mcs-guard record-copy.
func recordCopy(out outside) (code int, stdout, stderr string) {
	var o, e bytes.Buffer
	code = newApp(out).Run([]string{"record-copy"}, &o, &e)
	return code, o.String(), e.String()
}

// noDatapacks fails the test when the world has a datapacks folder.
func noDatapacks(t *testing.T, out outside) {
	t.Helper()
	if _, err := os.Stat(filepath.Join(out.data, "worlds", "main", "datapacks")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the datapacks folder: got %v, want none made", err)
	}
}

func TestRecordCopyUpdatesTheMessageOfAGameThatIsDown(t *testing.T) {
	want, err := os.ReadFile("testdata/record-copy.txt")
	if err != nil {
		t.Fatal(err)
	}
	out := stopped(t, &fakeRestic{}, nil)
	offsiteCopy(t, out, night.Add(-24*time.Hour))
	if code, _, stderr := backUp(out); code != 0 {
		t.Fatalf("a good backup: exit %d, stderr %q", code, stderr)
	}
	offsiteCopy(t, out, night)
	out.ping = func(context.Context) error {
		t.Error("a game that is down was pinged")
		return nil
	}
	out.console = func(context.Context, string, string) (string, error) {
		t.Error("the console of a game that is down was asked")
		return "", nil
	}
	if code, stdout, stderr := recordCopy(out); code != 0 || stdout != string(want) || stderr != "" {
		t.Errorf("exit %d, stderr %q, stdout:\n%s\nwant testdata/record-copy.txt:\n%s", code, stderr, stdout, want)
	}
	if got, want := joined(t, out), "Last backup: Dec 22. Offsite copy: Dec 22."; got != want {
		t.Errorf("a player is shown %q, want %q", got, want)
	}
}

func TestRecordCopyWithNoCopyRecordedFails(t *testing.T) {
	out := stopped(t, &fakeRestic{}, nil)
	want := "mcs-guard: there is no record of an offsite copy in the exchange folder: the next one that `mcsctl watch` makes leaves it\n"
	if code, stdout, stderr := recordCopy(out); code != 1 || stdout != "" || stderr != want {
		t.Errorf("exit %d, stdout %q, stderr %q, want exit 1 and %q", code, stdout, stderr, want)
	}
	noDatapacks(t, out)
}

func TestRecordCopyBeforeTheFirstBackupSaysThereIsNoMessage(t *testing.T) {
	out := stopped(t, &fakeRestic{}, nil)
	offsiteCopy(t, out, night)
	want := "There is no join message in the world yet. The next backup writes it, with the offsite copy's date.\n"
	if code, stdout, stderr := recordCopy(out); code != 0 || stdout != want || stderr != "" {
		t.Errorf("exit %d, stdout %q, stderr %q, want %q", code, stdout, stderr, want)
	}
	noDatapacks(t, out)
}
