// Package selfupdate brings one program's copy to the newest release of
// mc-managed, or leaves it as it was.
package selfupdate

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"runtime"
	"strings"
	"time"

	"github.com/andycondon/mc-managed/internal/atomicfile"
	"github.com/andycondon/mc-managed/internal/site"
)

// GitHub is where the files of the newest release are.
const GitHub = "https://github.com/andycondon/mc-managed/releases/latest/download"

const (
	askLimit     = 30 * time.Second // to look for the newest release, or get its checksums
	programLimit = 5 * time.Minute  // to download a program
	sumsMost     = 64 << 10         // bytes in checksums.txt
	programMost  = 256 << 20        // bytes in a program
	redirectMost = 5                // to follow while looking for the newest release
)

// sums is the file of a release that has the checksum of each program.
const sums = "checksums.txt"

// Copy is a program's copy that is running.
type Copy struct {
	Program, Version string
	Released         bool   // false for one built from the code by hand
	Chip             string // as Go names it
	Path             string
}

// Running returns the copy that is running.
func Running(program, version string, released bool) (Copy, error) {
	file, err := os.Executable()
	if err != nil {
		return Copy{}, fmt.Errorf("can't tell which file is running: %w", err)
	}
	return Copy{Program: program, Version: version, Released: released, Chip: runtime.GOARCH, Path: file}, nil
}

// ByHandError is the error for a copy that was built from the code by hand, which
// isn't updated.
type ByHandError struct{ Program, Version string }

func (e ByHandError) Error() string {
	return fmt.Sprintf("this %s (%s) was built from the code by hand, so it isn't updated. To get the released one, paste this line into a terminal:\n\n  curl -fsSL %s/install-%s.sh | sh",
		e.Program, e.Version, GitHub, e.Program)
}

// Went is what to say of an update of from that ended at newest, with no line end.
func Went(from Copy, newest string) string {
	if newest == from.Version {
		return fmt.Sprintf("%s is already the newest, %s.", from.Program, newest)
	}
	return fmt.Sprintf("%s went from %s to %s.", from.Program, from.Version, newest)
}

// NotUpdated is the error for an update of program that failed with err.
func NotUpdated(program string, err error) error {
	return fmt.Errorf("not updated, so %s is as it was: %w", program, err)
}

// Site is where releases are.
type Site struct {
	Client  *http.Client
	Address string // GitHub, or a stand-in's
}

// Release is a release that was found.
type Release struct {
	Version string
	folder  string // where its files are, so that all are taken from this one release
}

// Update brings c to the newest release, and returns that release's version. When
// that is c's version, nothing is downloaded and nothing changes. When it fails, c
// is as it was.
func (s Site) Update(ctx context.Context, c Copy) (newest string, err error) {
	if !c.Released {
		return "", ByHandError{Program: c.Program, Version: c.Version}
	}
	r, err := s.Newest(ctx)
	if err != nil {
		return "", err
	}
	if r.Version == c.Version {
		return r.Version, nil
	}
	if err := s.Install(ctx, c, r); err != nil {
		return "", err
	}
	return r.Version, nil
}

// Install downloads c's program of release r, checks it and puts it in c's place.
// When it fails, c is as it was.
func (s Site) Install(ctx context.Context, c Copy, r Release) error {
	if !c.Released {
		return ByHandError{Program: c.Program, Version: c.Version}
	}
	list, err := s.get(ctx, r.folder+"/"+sums, askLimit, sumsMost)
	if err != nil {
		return fmt.Errorf("couldn't download the checksums of release %s: %w", r.Version, err)
	}
	file := c.Program + "-darwin-" + c.Chip
	want, ok := checksum(string(list), file)
	if !ok {
		return fmt.Errorf("release %s doesn't have one checksum for %s", r.Version, file)
	}
	program, err := s.get(ctx, r.folder+"/"+file, programLimit, programMost)
	if err != nil {
		return fmt.Errorf("couldn't download %s of release %s: %w", file, r.Version, err)
	}
	if got := sha256.Sum256(program); hex.EncodeToString(got[:]) != want {
		return fmt.Errorf("the download of %s doesn't match the release's checksum, so try again", file)
	}
	if err := atomicfile.ReplaceProgram(c.Path, program); err != nil {
		return fmt.Errorf("couldn't put the new %s in place, so check that its folder can be written to: %w", c.Program, err)
	}
	return nil
}

// Newest looks for the newest release. The site says which it is, and where its
// files are, by where it redirects the checksums, at once or, for a repository
// that was renamed or moved, after other redirects.
func (s Site) Newest(ctx context.Context) (Release, error) {
	r, err := s.look(ctx)
	if err != nil {
		return Release{}, fmt.Errorf("couldn't look for the newest release, so try again later: %w", err)
	}
	return r, nil
}

// look is Newest, with errors that don't say what was being done.
func (s Site) look(ctx context.Context) (Release, error) {
	ctx, cancel := context.WithTimeout(ctx, askLimit)
	defer cancel()
	ask, err := http.NewRequestWithContext(ctx, http.MethodGet, s.Address+"/"+sums, nil)
	if err != nil {
		return Release{}, err
	}
	client := *s.Client
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	for followed := 0; ; followed++ {
		answer, err := client.Do(ask)
		if err != nil {
			return Release{}, unreached(ask.URL.Host, err)
		}
		_ = answer.Body.Close() // only the status and the Location count
		switch {
		case answer.StatusCode == http.StatusNotFound:
			return Release{}, errors.New("there is no release yet")
		case answer.StatusCode < 300 || answer.StatusCode > 399:
			return Release{}, fmt.Errorf("%s answered %s, not with where the newest release is", ask.URL.Host, answer.Status)
		}
		to, err := answer.Location()
		if err == nil {
			if version, folder, ok := releaseAt(to); ok {
				return Release{Version: version, folder: folder}, nil
			}
		}
		if err != nil || followed == redirectMost {
			return Release{}, fmt.Errorf("%s didn't say which release is the newest", ask.URL.Host)
		}
		if ask, err = http.NewRequestWithContext(ctx, http.MethodGet, to.String(), nil); err != nil {
			return Release{}, err
		}
	}
}

// releaseAt reads the version and the release's folder from the address of a
// release's checksums, <somewhere>/download/<version>/checksums.txt. It is false
// for any other address.
func releaseAt(address *url.URL) (version, folder string, ok bool) {
	release := path.Dir(address.Path)
	if path.Base(address.Path) != sums || path.Base(path.Dir(release)) != "download" {
		return "", "", false
	}
	return path.Base(release), strings.TrimSuffix(address.String(), "/"+sums), true
}

// get returns what is at address, wherever the site redirects to for it, within
// limit and no more than most bytes.
func (s Site) get(ctx context.Context, address string, limit time.Duration, most int64) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	ask, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	answer, err := s.Client.Do(ask)
	if err != nil {
		return nil, unreached(ask.URL.Host, err)
	}
	defer answer.Body.Close()
	switch answer.StatusCode {
	case http.StatusOK:
	case http.StatusNotFound:
		return nil, site.ErrNotFound
	default:
		return nil, site.StatusError{Host: ask.URL.Host, Code: answer.StatusCode, Status: answer.Status}
	}
	body, err := io.ReadAll(io.LimitReader(answer.Body, most+1))
	if err != nil {
		return nil, fmt.Errorf("the download stopped partway: %w", err)
	}
	if int64(len(body)) > most {
		return nil, fmt.Errorf("%s answered with too much", ask.URL.Host)
	}
	return body, nil
}

// unreached is the error for a request that got no answer. It names the host that
// was to answer, which after a redirect isn't the one first asked, and never the
// whole address.
func unreached(host string, err error) error {
	var failed *url.Error
	if errors.As(err, &failed) {
		if at, parseErr := url.Parse(failed.URL); parseErr == nil {
			host = at.Host
		}
		err = failed.Err
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return fmt.Errorf("%s didn't answer in time: %w", host, err)
	}
	return fmt.Errorf("couldn't reach %s: %w", host, err)
}

// checksum returns the checksum that list, as shasum prints it, has for file. It
// is false unless exactly one line names the file.
func checksum(list, file string) (sum string, ok bool) {
	lines := 0
	for line := range strings.Lines(list) {
		if fields := strings.Fields(line); len(fields) == 2 && fields[1] == file {
			sum, lines = fields[0], lines+1
		}
	}
	return sum, lines == 1
}
