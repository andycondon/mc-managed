// Package resticcli is what both programs know of the restic program: its exit codes,
// what it prints, and how it is told to trim a store. It runs nothing itself.
package resticcli

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// The exit codes of restic that say what is wrong with a store.
const (
	ExitNoStore = 10
	ExitInUse   = 11
)

// The tags of a backup, in the host's store and in the offsite one: the release it was
// last played on, and those of a protected one.
const (
	Release     = "release="      // the release it was last played on follows, when it has one
	Protected   = "protected"     // no trim removes a backup with this one
	ProtectedOn = "protected-on=" // the day it was protected follows, as in 2026-12-22
)

// Terrain is the tag of a backup that holds the world's terrain files and nothing else.
const Terrain = "terrain"

// Trim returns the arguments of restic forget that trim a store to these counts and
// remove no protected backup.
func Trim(daily, weekly, monthly int) []string {
	args := append([]string{"--prune"}, Counts(daily, weekly, monthly)...)
	return append(args, "--keep-tag="+Protected)
}

// Counts returns the arguments of restic forget that keep backups by these counts. The
// counts are for the whole store, whatever folder each backup is of, so they group
// nothing. It saves no protected backup: Trim adds the tag that does.
func Counts(daily, weekly, monthly int) []string {
	return []string{"--group-by=",
		fmt.Sprintf("--keep-daily=%d", daily),
		fmt.Sprintf("--keep-weekly=%d", weekly),
		fmt.Sprintf("--keep-monthly=%d", monthly)}
}

// ID returns the store's ID from what restic cat config printed.
func ID(stdout []byte) (string, error) {
	var config struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(stdout, &config); err != nil || config.ID == "" {
		return "", errors.New("restic cat config doesn't say what the store's ID is")
	}
	return config.ID, nil
}

// Said returns restic's last message for a person, cut to one line: some have a
// stack trace after the first.
func Said(stderr []byte) string {
	message := ""
	for line := range bytes.Lines(stderr) {
		var m struct {
			Message string `json:"message"`
		}
		if json.Unmarshal(line, &m) != nil {
			m.Message = string(line)
		}
		if first, _, _ := strings.Cut(strings.TrimSpace(m.Message), "\n"); first != "" {
			message = first
		}
	}
	if message == "" {
		return "it doesn't say why, so look the store over with `restic check`"
	}
	return message
}
