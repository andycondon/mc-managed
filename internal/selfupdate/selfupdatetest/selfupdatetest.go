// Package selfupdatetest is a stand-in for the releases on GitHub, and for an
// installed copy to update. The stand-in answers inside the process, with no
// server.
package selfupdatetest

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/andycondon/mc-managed/internal/selfupdate"
)

const (
	latest    = "/releases/latest/download/"
	address   = "https://github.example" + latest
	filesHost = "files.example"
	renamed   = "/renamed" // where a renamed repository is now
)

// GitHub is a stand-in with one release, the newest. As GitHub does, it redirects
// the newest release's files to that release's folder, and each file there to
// another host.
type GitHub struct {
	Version string            // empty when there is no release
	Files   map[string][]byte // by name

	Renamed bool // the repository was renamed since Site's address was built in

	Down bool   // nothing answers
	Cut  string // the name of a file whose download stops partway
	// Silent is "all" when nothing is ever answered, or the name of a file that
	// never comes. A request with no answer ends when its context does.
	Silent   string
	Nonsense bool            // the newest release is asked for, and the answer isn't where one is
	Asked    []*http.Request // every request, in order
}

// Release is a stand-in whose newest release is version, with programs, by file
// name, and their checksums.
func Release(version string, programs map[string][]byte) *GitHub {
	files := maps.Clone(programs)
	var sums strings.Builder
	for _, name := range slices.Sorted(maps.Keys(programs)) {
		fmt.Fprintf(&sums, "%x  %s\n", sha256.Sum256(programs[name]), name)
	}
	files["checksums.txt"] = []byte(sums.String())
	return &GitHub{Version: version, Files: files}
}

// Installed puts a made-up copy of program at version in a folder of its own,
// for the chip arm64, and returns it. The folder has a made-up mcplay and mcsctl,
// which hold "old mcplay" and "old mcsctl".
func Installed(t *testing.T, program, version string, released bool) selfupdate.Copy {
	t.Helper()
	folder := t.TempDir()
	for _, name := range []string{"mcplay", "mcsctl"} {
		if err := os.WriteFile(filepath.Join(folder, name), []byte("old "+name), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return selfupdate.Copy{Program: program, Version: version, Released: released, Chip: "arm64", Path: filepath.Join(folder, program)}
}

// Newer is a stand-in whose newest release is 0.2.0, with "new mcplay" and
// "new mcsctl" for arm64.
func Newer() *GitHub {
	return Release("0.2.0", map[string][]byte{
		"mcplay-darwin-arm64": []byte("new mcplay"),
		"mcsctl-darwin-arm64": []byte("new mcsctl"),
	})
}

// Holds reports an error unless the file at path holds want.
func Holds(t *testing.T, path, want string) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil || string(data) != want {
		t.Errorf("%s holds %q (%v), not %q", path, data, err, want)
	}
}

// Site is this stand-in as the place where releases are.
func (g *GitHub) Site() selfupdate.Site {
	return selfupdate.Site{Client: &http.Client{Transport: g}, Address: strings.TrimSuffix(address, "/")}
}

// RoundTrip answers a request, as http.RoundTripper.
func (g *GitHub) RoundTrip(r *http.Request) (*http.Response, error) {
	g.Asked = append(g.Asked, r)
	if g.Down {
		return nil, errors.New("no network")
	}
	if g.Silent == "all" {
		return unanswered(r)
	}
	if g.Nonsense && strings.Contains(r.URL.Path, latest) {
		return answer(r, http.StatusOK, []byte("<html>")), nil
	}
	at, repository := r.URL.Path, ""
	if g.Renamed && r.URL.Host != filesHost {
		rest, atNew := strings.CutPrefix(at, renamed)
		if !atNew {
			// As GitHub does, the old address leads to the new one's "newest".
			if name, ok := strings.CutPrefix(at, latest); ok {
				return redirect(r, http.StatusMovedPermanently, renamed+latest+name), nil
			}
			return answer(r, http.StatusNotFound, nil), nil
		}
		at, repository = rest, renamed
	}
	if name, ok := strings.CutPrefix(at, latest); ok && g.Version != "" {
		return redirect(r, http.StatusFound, repository+"/releases/download/"+g.Version+"/"+name), nil
	}
	if name, ok := strings.CutPrefix(at, "/releases/download/"+g.Version+"/"); ok {
		return redirect(r, http.StatusFound, "https://"+filesHost+"/"+g.Version+"/"+name), nil
	}
	name, ok := strings.CutPrefix(at, "/"+g.Version+"/")
	data, has := g.Files[name]
	if r.URL.Host != filesHost || !ok || !has {
		return answer(r, http.StatusNotFound, nil), nil
	}
	if name == g.Silent {
		return unanswered(r)
	}
	reply := answer(r, http.StatusOK, data)
	if name == g.Cut {
		reply.Body = io.NopCloser(io.MultiReader(bytes.NewReader(data[:len(data)/2]), cut{}))
	}
	return reply, nil
}

// unanswered is the end of a request that gets no answer.
func unanswered(r *http.Request) (*http.Response, error) {
	<-r.Context().Done()
	return nil, r.Context().Err()
}

func redirect(r *http.Request, code int, to string) *http.Response {
	reply := answer(r, code, nil)
	reply.Header.Set("Location", to)
	return reply
}

func answer(r *http.Request, code int, body []byte) *http.Response {
	return &http.Response{
		StatusCode: code,
		Status:     fmt.Sprintf("%d %s", code, http.StatusText(code)),
		Header:     http.Header{},
		Body:       io.NopCloser(bytes.NewReader(body)),
		Request:    r,
	}
}

// cut is a body whose connection is lost.
type cut struct{}

func (cut) Read([]byte) (int, error) { return 0, io.ErrUnexpectedEOF }
