// Package worldtest makes the files of a small world for tests.
package worldtest

import (
	"bytes"
	"compress/gzip"
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"

	"github.com/andycondon/mc-managed/internal/wire"
)

// A game's log up to where a stop began, and the line that says the world was saved.
const (
	Stopping = "[04:00:00] [Server thread/INFO]: Done (12.345s)! For help, type \"help\"\n" +
		"[04:05:00] [Server thread/INFO]: Stopping the server\n" +
		"[04:05:00] [Server thread/INFO]: Stopping server\n" +
		"[04:05:00] [Server thread/INFO]: Saving worlds\n"
	Saved = "[04:05:02] [Server thread/INFO]: ThreadedAnvilChunkStorage: All dimensions are saved\n"
	// RCONEnded is what Minecraft 26.3 and newer have in place of Saved, with RCON on.
	RCONEnded = "[04:05:02] [Server thread/INFO]: Thread RCON Listener stopped\n"
)

// Write writes a file at the path that the parts make, and the folders it is in.
func Write(t *testing.T, text string, parts ...string) {
	t.Helper()
	path := filepath.Join(parts...)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

// LevelDat returns a level.dat saved by a version, with a value of each kind before
// the version.
func LevelDat(t *testing.T, version wire.GameVersion) string {
	t.Helper()
	var nbt bytes.Buffer
	put := func(values ...any) {
		for _, value := range values {
			if text, ok := value.(string); ok {
				value = append(binary.BigEndian.AppendUint16(nil, uint16(len(text))), text...)
			}
			if err := binary.Write(&nbt, binary.BigEndian, value); err != nil {
				t.Fatal(err)
			}
		}
	}
	const end, compound = byte(0), byte(10)
	put(compound, "", compound, "Data")
	put(byte(1), "hardcore", byte(0))
	put(byte(2), "short", int16(2))
	put(byte(3), "SpawnX", int32(-3))
	put(byte(4), "Time", int64(4))
	put(byte(5), "angle", float32(5))
	put(byte(6), "BorderSize", float64(6))
	put(byte(7), "bytes", int32(2), []byte{1, 2})
	put(byte(8), "LevelName", "world")
	put(byte(9), "ServerBrands", byte(8), int32(2), "fabric", "vanilla")
	put(byte(9), "ScheduledEvents", end, int32(0))
	put(byte(9), "players", compound, int32(1), byte(3), "Id", int32(7), end)
	put(byte(11), "ints", int32(1), int32(1))
	put(byte(12), "longs", int32(1), int64(1))
	put(compound, "Version", byte(3), "Id", int32(version.DataVersion), byte(8), "Name", version.Name, end)
	put(end, end)
	var zipped bytes.Buffer
	zip := gzip.NewWriter(&zipped)
	if _, err := zip.Write(nbt.Bytes()); err != nil {
		t.Fatal(err)
	}
	if err := zip.Close(); err != nil {
		t.Fatal(err)
	}
	return zipped.String()
}
