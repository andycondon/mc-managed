package host

import (
	"context"
	"errors"
	"fmt"
	"path"
	"time"

	"github.com/andycondon/mc-managed/internal/exchangefile"
	"github.com/andycondon/mc-managed/internal/mcsctl/offsite"
	"github.com/andycondon/mc-managed/internal/versioned"
	"github.com/andycondon/mc-managed/internal/wire"
)

// recordCopyJob is the job that puts the newest offsite copy's date in the join message.
// It takes a few seconds, unless another job or a deploy is ahead of it.
const (
	recordCopyJob   = "record-copy"
	recordCopyLimit = 30 * time.Second
)

// RecordCopy is offsite.Host's. It leaves the date in the exchange folder.
func (h Host) RecordCopy(ctx context.Context, copied wire.Copied) error {
	if err := h.leaveCopied(ctx, exchangefile.Copied, copied); err != nil {
		return err
	}

	code, _, err := h.api(ctx, "POST", "/v1/api/job/"+h.Stack+"-"+recordCopyJob+"-1/run?wait=true", recordCopyLimit)
	switch {
	case errors.Is(err, errSlow):
		return &offsite.NotTold{Why: fmt.Sprintf("its %s job didn't end within %s: another job or a deploy may be ahead of it", recordCopyJob, recordCopyLimit)}
	case err != nil:
		return &offsite.NotTold{Why: err.Error()}
	case code == "404":
		return &offsite.NotTold{Why: fmt.Sprintf("Doco-CD on it has no %s job for the game's stack: check the stack setting", recordCopyJob)}
	case code != "200":
		return &offsite.NotTold{Why: fmt.Sprintf("its %s job failed (HTTP %s): the job's log says why, and `journalctl -n 50 -t mcs-guard` there shows it", recordCopyJob, code)}
	}
	return nil
}

// RecordTerrainCopy leaves the date of the terrain's offsite copy in the exchange
// folder. It starts no job: the next nightly backup reads the date.
func (h Host) RecordTerrainCopy(ctx context.Context, copied wire.Copied) error {
	return h.leaveCopied(ctx, exchangefile.TerrainCopied, copied)
}

// leaveCopied puts the record of an offsite copy in the named file of the exchange folder.
func (h Host) leaveCopied(ctx context.Context, name string, copied wire.Copied) error {
	data, err := versioned.Encode(wire.CopiedFormat, copied)
	if err != nil {
		return err
	}
	// The date is in the script, not in its input: a connection that is lost partway would
	// end the input early, and half of it would pass for all. The jobs run as another user,
	// so everyone may read the file.
	file := path.Join(h.ExchangeFolder, name)
	script := fmt.Sprintf("umask 022 && printf %%s %s > %s && mv %s %s", quote(string(data)), quote(file+".new"), quote(file+".new"), quote(file))
	got, err := h.remote(ctx, listLimit, script, "")
	if err != nil {
		return err
	}
	if got.ExitCode != 0 {
		return errors.New("this login can't write in its exchange folder: check the exchange-folder setting, and who may write there")
	}
	return nil
}
