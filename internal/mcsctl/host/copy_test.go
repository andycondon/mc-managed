package host_test

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/andycondon/mc-managed/internal/mcsctl/offsite"
	"github.com/andycondon/mc-managed/internal/mcsctl/offsite/offsitetest"
	"github.com/andycondon/mc-managed/internal/wire"
)

// The scripts that RecordCopy runs on the host, in full.
const (
	write = `umask 022 && printf %s '{
  "format": 1,
  "body": {
    "at": "2026-12-22T16:45:00-05:00",
    "backupAt": "2026-12-22T04:00:00Z"
  }
}
' > '/srv/sam'\''s exchange/copied.new' && mv '/srv/sam'\''s exchange/copied.new' '/srv/sam'\''s exchange/copied'`
	record = `curl -sS -X POST --max-time 30 -H @- -w '\n%{http_code}' 'http://127.0.0.1:8080/v1/api/job/mc-record-copy-1/run?wait=true'`
)

var copied = wire.Copied{
	At:       time.Date(2026, 12, 22, 16, 45, 0, 0, time.FixedZone("test", -5*60*60)),
	BackupAt: time.Date(2026, 12, 22, 4, 0, 0, 0, time.UTC),
}

func TestAHostToldOfACopyKeepsTheContract(t *testing.T) {
	offsitetest.TestHost(t, func(t *testing.T, is offsitetest.Host) offsite.Host {
		answers := []answer{{}, {stdout: "{}\n200"}}
		var notTold *offsite.NotTold
		switch {
		case errors.As(is.Err, &notTold):
			answers[1].stdout = "{}\n404"
		case is.Err != nil:
			answers = []answer{{exit: 255}}
		}
		return newHost(&fakeSSH{t: t, answers: answers})
	})
}

func TestRecordCopyLeavesTheDateThenRunsTheJob(t *testing.T) {
	ssh := &fakeSSH{t: t, answers: []answer{{}, {stdout: "{}\n200"}}}
	if err := newHost(ssh).RecordCopy(t.Context(), copied); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(ssh.scripts, []string{write, record}) {
		t.Errorf("ran\n%s\nwant\n%s\n%s", strings.Join(ssh.scripts, "\n"), write, record)
	}
}

// The script that RecordTerrainCopy runs on the host, in full.
const writeTerrain = `umask 022 && printf %s '{
  "format": 1,
  "body": {
    "at": "2026-12-22T16:45:00-05:00",
    "backupAt": "2026-12-22T04:00:00Z"
  }
}
' > '/srv/sam'\''s exchange/terrain-copied.new' && mv '/srv/sam'\''s exchange/terrain-copied.new' '/srv/sam'\''s exchange/terrain-copied'`

func TestRecordTerrainCopyLeavesTheDateAndRunsNoJob(t *testing.T) {
	ssh := &fakeSSH{t: t, answers: []answer{{}}}
	if err := newHost(ssh).RecordTerrainCopy(t.Context(), copied); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(ssh.scripts, []string{writeTerrain}) {
		t.Errorf("ran\n%s\nwant\n%s", strings.Join(ssh.scripts, "\n"), writeTerrain)
	}
}

func TestRecordTerrainCopySaysWhatWentWrong(t *testing.T) {
	for name, tt := range map[string]struct {
		answer answer
		want   string
	}{
		"ssh can't connect":       {answer{exit: 255}, "ssh can't connect"},
		"the folder is read-only": {answer{exit: 1}, "can't write in its exchange folder"},
	} {
		err := newHost(&fakeSSH{t: t, answers: []answer{tt.answer}}).RecordTerrainCopy(t.Context(), copied)
		var notTold *offsite.NotTold
		if err == nil || !strings.Contains(err.Error(), tt.want) || errors.As(err, &notTold) {
			t.Errorf("%s: got %v, want %q, with no date there", name, err, tt.want)
		}
	}
}

func TestRecordCopySaysWhatWentWrong(t *testing.T) {
	for name, tt := range map[string]struct {
		answers []answer
		notTold bool // the date is there all the same
		want    string
	}{
		"ssh can't connect":        {[]answer{{exit: 255}}, false, "ssh can't connect"},
		"the folder is read-only":  {[]answer{{exit: 1}}, false, "can't write in its exchange folder"},
		"contact is lost after it": {[]answer{{}, {exit: 255}}, true, "ssh can't connect"},
		"another job is ahead":     {[]answer{{}, {exit: 28}}, true, "its record-copy job didn't end within 30s"},
		"there is no such job":     {[]answer{{}, {stdout: "{}\n404"}}, true, "check the stack setting"},
		"the job fails":            {[]answer{{}, {stdout: "{}\n500"}}, true, "its record-copy job failed (HTTP 500)"},
	} {
		err := newHost(&fakeSSH{t: t, answers: tt.answers}).RecordCopy(t.Context(), copied)
		var notTold *offsite.NotTold
		if err == nil || !strings.Contains(err.Error(), tt.want) || errors.As(err, &notTold) != tt.notTold {
			t.Errorf("%s: got %v, want %q, with the date there: %v", name, err, tt.want, tt.notTold)
		}
	}
}
