package catalog

import (
	"archive/zip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"github.com/andycondon/mc-managed/internal/wire"
)

// Game is release.Catalog's.
func (s Sites) Game(ctx context.Context, version string) (wire.GameVersion, int, error) {
	what := "Minecraft " + version
	var list struct {
		Versions []struct {
			ID   string `json:"id"`
			Type string `json:"type"` // release or snapshot
			URL  string `json:"url"`
		} `json:"versions"`
	}
	if err := s.web().JSON(ctx, "Mojang's list of versions", mojang+"/mc/game/version_manifest_v2.json", &list); err != nil {
		return wire.GameVersion{}, 0, err
	}
	address := ""
	for _, v := range list.Versions {
		if v.ID == version && v.Type == "release" {
			address = v.URL
		}
	}
	if address == "" {
		return wire.GameVersion{}, 0, fmt.Errorf("%s: Mojang lists no such release, so check the version", what)
	}
	var about struct {
		Java struct {
			Major int `json:"majorVersion"`
		} `json:"javaVersion"`
		Downloads struct {
			Server struct {
				URL  string `json:"url"`
				Size int64  `json:"size"`
			} `json:"server"`
		} `json:"downloads"`
	}
	if err := s.web().JSON(ctx, what, address, &about); err != nil {
		return wire.GameVersion{}, 0, err
	}
	server := about.Downloads.Server
	if server.URL == "" || about.Java.Major == 0 {
		return wire.GameVersion{}, 0, fmt.Errorf("%s: Mojang has no server file or no Java version for it, so release another version", what)
	}
	game, err := versionRecord(remoteFile{ctx, s, server.URL, server.Size}, server.Size)
	if err == nil && game.Name != version {
		err = fmt.Errorf("it is for %s", game.Name)
	}
	if err != nil {
		return wire.GameVersion{}, 0, fmt.Errorf("the version record in the server file of %s: %w", what, err)
	}
	return game, about.Java.Major, nil
}

// versionRecord reads version.json in Mojang's server file, which is a zip file.
func versionRecord(file remoteFile, size int64) (wire.GameVersion, error) {
	server, err := zip.NewReader(file, size)
	if err != nil {
		return wire.GameVersion{}, err
	}
	record, err := server.Open("version.json")
	if err != nil {
		return wire.GameVersion{}, err
	}
	defer record.Close()
	var about struct {
		Name        string `json:"id"`
		DataVersion int    `json:"world_version"`
	}
	if err := json.NewDecoder(record).Decode(&about); err != nil {
		return wire.GameVersion{}, err
	}
	if about.DataVersion == 0 {
		return wire.GameVersion{}, errors.New("it has no data version")
	}
	return wire.GameVersion{Name: about.Name, DataVersion: about.DataVersion}, nil
}

// remoteFile is a file on a site, read a part at a time, so that the version
// record can be read without a download of the whole server file.
type remoteFile struct {
	ctx     context.Context
	sites   Sites
	address string
	size    int64
}

// ReadAt is io.ReaderAt's.
func (f remoteFile) ReadAt(p []byte, off int64) (int, error) {
	end := min(off+int64(len(p)), f.size)
	if off >= end {
		return 0, io.EOF
	}
	part, err := f.sites.web().Bytes(f.ctx, f.address, fmt.Sprintf("bytes=%d-%d", off, end-1))
	if err != nil {
		return 0, err
	}
	n := copy(p, part)
	if n < len(p) {
		return n, io.EOF
	}
	return n, nil
}
