package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"

	"github.com/andycondon/mc-managed/internal/atomicfile"
	"github.com/andycondon/mc-managed/internal/cli"
	"github.com/andycondon/mc-managed/internal/mcsctl/config"
	"github.com/andycondon/mc-managed/internal/mcsctl/files"
	"github.com/andycondon/mc-managed/internal/mcsctl/job"
	"github.com/andycondon/mc-managed/internal/mcsctl/report"
	"github.com/andycondon/mc-managed/internal/versioned"
	"github.com/andycondon/mc-managed/internal/wire"
)

// fetchReport asks the host how it is, and keeps the answer for when it can't
// be asked. It fails only when there is no key to ask with. A host that gives no
// answer is in the report's Err, and an infra repo that can't be read in its
// HeldErr, so that neither hides what the other says.
func fetchReport(ctx context.Context, env *cli.Env, out outside, c config.Config, places files.Places) (report.Report, error) {
	key, err := readAPIKey(places.APIKey)
	if err != nil {
		return report.Report{}, err
	}
	last, lastErr := readLastReport(places.LastReport)
	r := report.Fetch(ctx, out.host(c, key), last)
	r.Held, r.HeldErr = out.infra(c).Held(ctx)
	switch {
	case r.New:
		keepReport(env, places.LastReport, *r.Guard)
	case lastErr != nil:
		env.Warnf("the last report, in %s, can't be read, and the next new one replaces it: %v", places.LastReport, lastErr)
	}
	return r, nil
}

// keepReport keeps a report for when the host can't be asked. The owner hears of
// it when that fails, but nothing else does.
func keepReport(env *cli.Env, path string, status wire.Status) {
	if err := writeLastReport(path, status); err != nil {
		env.Warnf("the report wasn't kept for next time: %v", err)
	}
}

// keepingHost is a gameHost that keeps each report it gets, in the file at path.
type keepingHost struct {
	gameHost
	env  *cli.Env
	path string
}

func (h keepingHost) Ask(ctx context.Context) (string, wire.Status, error) {
	job, status, err := h.gameHost.Ask(ctx)
	if err == nil && job == "" {
		keepReport(h.env, h.path, status)
	}
	return job, status, err
}

func (h keepingHost) RunJob(ctx context.Context, kind wire.RunKind) (job.Ended, error) {
	ended, err := h.gameHost.RunJob(ctx, kind)
	if err == nil {
		keepReport(h.env, h.path, ended.Status)
	}
	return ended, err
}

// readAPIKey reads Doco-CD's API key. Its errors never have what the file holds.
func readAPIKey(path string) (string, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return "", fmt.Errorf("there is no key for Doco-CD's API yet: put one with the write role in %s", path)
	}
	if err != nil {
		return "", err
	}
	words := strings.Fields(string(data))
	if len(words) != 1 {
		return "", fmt.Errorf("%s should hold the key for Doco-CD's API, and nothing else", path)
	}
	return words[0], nil
}

// readLastReport returns the Status that writeLastReport kept, or nil when there
// is none.
func readLastReport(path string) (*wire.Status, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var status wire.Status
	if err := versioned.Decode(data, wire.StatusFormat, &status); err != nil {
		return nil, err
	}
	return &status, nil
}

func writeLastReport(path string, status wire.Status) error {
	data, err := versioned.Encode(wire.StatusFormat, status)
	if err != nil {
		return err
	}
	return atomicfile.Replace(path, data)
}
