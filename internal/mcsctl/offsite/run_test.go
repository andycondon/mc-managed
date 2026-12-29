package offsite_test

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/andycondon/mc-managed/internal/mcsctl/offsite"
	"github.com/andycondon/mc-managed/internal/mcsctl/offsite/offsitetest"
	"github.com/andycondon/mc-managed/internal/runbook"
	"github.com/andycondon/mc-managed/internal/wire"
)

// told is what a run said and warned.
type told struct{ said, warned []string }

// newRun returns a Run of c that keeps what it says and warns in got. It is two days
// after the newest backup on the host was made, and a copy is due after 36 hours.
func newRun(c offsite.Copier, host offsite.Host, got *told) offsite.Run {
	return offsite.Run{
		Copier: c, Interval: 36 * time.Hour, Host: host, HostName: "Block Party",
		Now:  func() time.Time { return offsitetest.Night(24) },
		When: func(t time.Time) string { return t.Format(time.DateTime) },
		Say:  func(line string) { got.said = append(got.said, line) },
		Warn: func(text string) { got.warned = append(got.warned, text) },
	}
}

func TestHowARunEnds(t *testing.T) {
	const (
		copying = "Copying the backups on Block Party to the offsite store. This can take a while."
		made    = "The offsite copy is made, with 3 more in the offsite store. The newest backup there was made at 2026-12-22 04:00:00."
	)
	for name, tt := range map[string]struct {
		change func(c *offsite.Copier, away *offsitetest.Store, host *offsitetest.Host)
		want   string // in the error, or "" for none
		said   []string
		warned []string
		copies int           // how many copies the host has
		every  time.Duration // the interval, when it isn't newRun's
	}{
		"no copy is due": {
			change: func(c *offsite.Copier, away *offsitetest.Store, _ *offsitetest.Host) {
				full, _, fullAway := mirrored()
				*c, *away = full, *fullAway
				c.Offsite = away
			},
			every: 72 * time.Hour,
			said:  []string{"No offsite copy is due. The newest backup in the offsite store was made at 2026-12-22 04:00:00."},
		},
		"a copy is due": {
			change: func(*offsite.Copier, *offsitetest.Store, *offsitetest.Host) {},
			said:   []string{copying, made},
			copies: 1,
		},
		"a copy is due, and a store is in use": {
			change: func(_ *offsite.Copier, away *offsitetest.Store, _ *offsitetest.Host) { away.Busy = true },
			said:   []string{copying, "Nothing was copied, since the offsite store is in use. mcsctl will try again at its next run."},
		},
		"a copy is due, and the offsite store is missing": {
			change: func(_ *offsite.Copier, away *offsitetest.Store, _ *offsitetest.Host) { away.StoreID = "" },
			want:   "the offsite copy failed: the offsite store is missing",
		},
		"a copy is due, and copying fails": {
			change: func(_ *offsite.Copier, away *offsitetest.Store, _ *offsitetest.Host) {
				away.CopyErr = errors.New("restic failed")
			},
			want: "the offsite copy failed: restic failed",
			said: []string{copying},
		},
		"a copy is due, and players can't be told of it": {
			change: func(_ *offsite.Copier, _ *offsitetest.Store, host *offsitetest.Host) {
				host.Err = &offsite.NotTold{Why: "its job failed"}
			},
			said:   []string{copying, made},
			warned: []string{"players on Block Party see the new copy's date only after its next backup: its job failed"},
			copies: 1,
		},
		"a copy is due, and its date can't be left on the host": {
			change: func(_ *offsite.Copier, _ *offsitetest.Store, host *offsitetest.Host) {
				host.Err = errors.New("ssh can't connect")
			},
			want: "the offsite copy is made, but its date couldn't be left on Block Party, which shows the older date until the next copy: ssh can't connect",
			said: []string{copying, made},
		},
	} {
		t.Run(name, func(t *testing.T) {
			c, _, away := newCopier()
			host := &offsitetest.Host{}
			tt.change(&c, away, host)
			var got told
			r := newRun(c, host, &got)
			if tt.every != 0 {
				r.Interval = tt.every
			}
			err := r.Do(t.Context())
			if (err == nil) != (tt.want == "") || err != nil && !strings.Contains(err.Error(), tt.want) {
				t.Errorf("got the error %v, want %q", err, tt.want)
			}
			if !slices.Equal(got.said, tt.said) || !slices.Equal(got.warned, tt.warned) {
				t.Errorf("said %q and warned %q, want %q and %q", got.said, got.warned, tt.said, tt.warned)
			}
			if len(host.Recorded) != tt.copies {
				t.Errorf("the host was told of %+v, want %d copies", host.Recorded, tt.copies)
			}
		})
	}
}

// orderedHost is a Host that notes how many warnings there were when it was asked.
type orderedHost struct {
	offsitetest.Host
	got          *told
	warnedBefore int
}

func (h *orderedHost) RecordCopy(ctx context.Context, copied wire.Copied) error {
	h.warnedBefore = len(h.got.warned)
	return h.Host.RecordCopy(ctx, copied)
}

func TestARunWarnsOfALossBeforeItTellsTheHost(t *testing.T) {
	for name, err := range map[string]error{
		"the host can be told of the copy":          nil,
		"the copy's date can't be left on the host": errors.New("ssh can't connect"),
	} {
		t.Run(name, func(t *testing.T) {
			c, host, away := mirrored()
			lose(host, "a")
			before := slices.Clone(away.All)
			var got told
			asked := &orderedHost{Host: offsitetest.Host{Err: err}, got: &got}
			if ran := newRun(c, asked, &got).Do(t.Context()); !errors.Is(ran, err) {
				t.Errorf("got the error %v, want %v", ran, err)
			}
			if len(got.warned) == 0 || !strings.Contains(got.warned[0], "lost 1 of the backups") || !strings.Contains(got.warned[0], runbook.BackupStore) {
				t.Errorf("warned %q, want first the loss, with the runbook", got.warned)
			}
			if asked.warnedBefore != 1 {
				t.Errorf("the host was asked after %d warnings, want after the loss's", asked.warnedBefore)
			}
			if len(away.Trims) != 0 || !reflect.DeepEqual(away.All, before) {
				t.Errorf("the offsite store went from %+v to %+v, trimmed to %+v, want it as it was", before, away.All, away.Trims)
			}
		})
	}
}

// slowCopy is an offsite store whose copy takes an hour of the clock.
type slowCopy struct {
	*offsitetest.Store
	clock *time.Time
}

func (s slowCopy) Copy(ctx context.Context, ids []string) error {
	*s.clock = s.clock.Add(time.Hour)
	return s.Store.Copy(ctx, ids)
}

func TestTheHostIsToldWhenTheCopyWasMade(t *testing.T) {
	c, _, away := newCopier()
	now := offsitetest.Night(24).In(time.FixedZone("the owner's", -5*60*60))
	began := now
	c.Offsite = slowCopy{away, &now}
	host := &offsitetest.Host{}
	var got told
	r := newRun(c, host, &got)
	r.Now = func() time.Time { return now }
	if err := r.Do(t.Context()); err != nil {
		t.Fatal(err)
	}
	want := []wire.Copied{{At: began.Add(time.Hour), BackupAt: offsitetest.Night(22)}}
	if !reflect.DeepEqual(host.Recorded, want) {
		t.Errorf("the host was told of %+v, want %+v", host.Recorded, want)
	}
}
