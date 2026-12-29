package job

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/andycondon/mc-managed/internal/wire"
)

// BackUp has h run the backup job, and says when the backup was made. It returns
// an error when the host's records don't show one, whatever the job says, and also
// when they show one but the job failed, as the game may then not be running again.
// So an error doesn't always mean there is no backup. hostName is what messages call the host, and when gives a time as they show it.
func BackUp(ctx context.Context, h Host, hostName string, when func(time.Time) string) (string, error) {
	ended, err := h.RunJob(ctx, wire.RunBackup)
	switch {
	case errors.Is(err, ErrUnknown):
		return "", fmt.Errorf("it isn't known how the backup on %s went: %w\n`mcsctl status` shows the last backup", hostName, err)
	case err != nil:
		return "", fmt.Errorf("the backup on %s didn't start: %w", hostName, err)
	}
	run, ok := ended.Run(wire.RunBackup)
	switch {
	case !ok && ended.Succeeded:
		return "", fmt.Errorf("Doco-CD on %s says that the backup succeeded, but mcs-guard has no record of it: the job's log says more, and `journalctl -n 50 -t mcs-guard` there shows it", hostName)
	case !ok:
		return "", fmt.Errorf("the backup on %s failed, and mcs-guard has no record of it, so it may not have run at all: Doco-CD's log says why, and `sudo docker compose -p doco-cd logs` there shows it", hostName)
	case run.Outcome == wire.OutcomeRefused:
		return "", fmt.Errorf("the backup on %s refused: %s", hostName, Why(run.Failure))
	case run.Outcome != wire.OutcomeDone && run.Failure == wire.FailureOther && run.Backup != "":
		return "", fmt.Errorf("the backup on %s saved the world, but cleaning up or checking the store after it failed: %s", hostName, Why(run.Failure))
	case run.Outcome != wire.OutcomeDone:
		return "", fmt.Errorf("the backup on %s failed: %s", hostName, Why(run.Failure))
	}
	i := slices.IndexFunc(ended.Status.Snapshots, func(s wire.Snapshot) bool { return s.ID == run.Backup })
	if i < 0 {
		return "", fmt.Errorf("mcs-guard on %s says that the backup is done, but its report shows no such backup: see `mcsctl status`", hostName)
	}
	if !ended.Succeeded { // as when Doco-CD can't start the game again after the backup
		return "", fmt.Errorf("the world on %s is backed up, but Doco-CD there says that the job failed, so the game may not be running again: see `mcsctl status`", hostName)
	}
	made := ended.Status.Snapshots[i].Time
	if made.Before(ended.Started) {
		return fmt.Sprintf("The world hasn't changed since the backup made at %s, so that one still holds all of it.", when(made)), nil
	}
	return fmt.Sprintf("The backup was made at %s.", when(made)), nil
}
