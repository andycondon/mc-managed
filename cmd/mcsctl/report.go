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
	"github.com/andycondon/mc-managed/internal/mcsctl/records"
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
	r := report.Fetch(ctx, out.host(c, key), last, keeper(env, places.LastReport))
	r.Held, r.HeldErr = out.infra(c).Held(ctx)
	if r.TerrainCopy, err = records.TerrainCopy(places.TerrainCopy).Last(); err != nil {
		env.Warnf("the failed offsite copy of the terrain, in %s, can't be read, and deleting that file stops this warning: %v", places.TerrainCopy, err)
	}
	if !r.New && lastErr != nil {
		env.Warnf("the last report, in %s, can't be read, and the next new one replaces it: %v", places.LastReport, lastErr)
	}
	return r, nil
}

// keeper returns what keeps each report it is given, in the file at path.
func keeper(env *cli.Env, path string) func(wire.Status) {
	return func(status wire.Status) { keepReport(env, path, status) }
}

// keepReport keeps a report for when the host can't be asked. The owner hears of
// it when that fails, but nothing else does.
func keepReport(env *cli.Env, path string, status wire.Status) {
	if err := writeLastReport(path, status); err != nil {
		env.Warnf("the report wasn't kept for next time: %v", err)
	}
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
