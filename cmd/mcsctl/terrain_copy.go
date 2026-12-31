package main

import (
	"errors"
	"io/fs"
	"os"
	"time"

	"github.com/andycondon/mc-managed/internal/atomicfile"
	"github.com/andycondon/mc-managed/internal/mcsctl/report"
	"github.com/andycondon/mc-managed/internal/versioned"
)

const terrainFailureFormat = 1

// terrainFailure is the form on disk of the last try at the terrain's offsite
// copy, when that failed.
type terrainFailure struct {
	At  time.Time `json:"at"`
	Why string    `json:"why"`
}

// readTerrainFailure returns what writeTerrainFailure kept, or nil when there is
// none.
func readTerrainFailure(path string) (*report.FailedCopy, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var failed terrainFailure
	if err := versioned.Decode(data, terrainFailureFormat, &failed); err != nil {
		return nil, err
	}
	return (*report.FailedCopy)(&failed), nil
}

func writeTerrainFailure(path string, failed report.FailedCopy) error {
	data, err := versioned.Encode(terrainFailureFormat, terrainFailure(failed))
	if err != nil {
		return err
	}
	return atomicfile.Replace(path, data)
}

// removeTerrainFailure forgets the failed try. There need not be one.
func removeTerrainFailure(path string) error {
	if err := os.Remove(path); !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}
