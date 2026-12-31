// Package exchangefile names the files in the exchange folder, through which mcs-guard
// and mcsctl pass each other the messages of package wire. Each file has one writer.
package exchangefile

const (
	Status = "status" // a wire.Status, which mcs-guard writes
	Copied = "copied" // a wire.Copied, which mcsctl writes

	TerrainCopied = "terrain-copied" // a wire.Copied of the terrain's copy, which mcsctl writes
)
