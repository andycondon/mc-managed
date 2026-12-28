package selfupdate_test

import (
	"context"
	"errors"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/andycondon/mc-managed/internal/selfupdate"
	"github.com/andycondon/mc-managed/internal/selfupdate/selfupdatetest"
)

const (
	old  = "the program of v0.1.0"
	next = "the program of v0.2.0"
)

// release is a stand-in whose newest release is v0.2.0.
func release() *selfupdatetest.GitHub {
	return selfupdatetest.Release("v0.2.0", map[string][]byte{
		"mcplay-darwin-arm64": []byte("mcplay of v0.2.0"),
		"mcsctl-darwin-arm64": []byte(next),
	})
}

// installed is mcsctl of v0.1.0 in a folder of its own, with a file beside it.
func installed(t *testing.T) selfupdate.Copy {
	t.Helper()
	folder := t.TempDir()
	file := filepath.Join(folder, "mcsctl")
	for name, data := range map[string]string{file: old, filepath.Join(folder, "mcplay"): "another"} {
		if err := os.WriteFile(name, []byte(data), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	return selfupdate.Copy{Program: "mcsctl", Version: "v0.1.0", Released: true, Chip: "arm64", Path: file}
}

// folderOf is what each file beside a copy holds, and its permissions.
func folderOf(t *testing.T, c selfupdate.Copy) map[string]string {
	t.Helper()
	folder := filepath.Dir(c.Path)
	entries, err := os.ReadDir(folder)
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{}
	for _, entry := range entries {
		info, err := entry.Info()
		if err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(filepath.Join(folder, entry.Name()))
		if err != nil {
			t.Fatal(err)
		}
		files[entry.Name()] = info.Mode().String() + " " + string(data)
	}
	return files
}

func TestANewVersionIsOut(t *testing.T) {
	g, c := release(), installed(t)
	want := folderOf(t, c)
	want["mcsctl"] = "-rwxr-xr-x " + next

	newest, err := g.Site().Update(t.Context(), c)
	if err != nil || newest != "v0.2.0" {
		t.Fatalf("got %q, %v, want v0.2.0", newest, err)
	}
	if got := folderOf(t, c); !maps.Equal(got, want) {
		t.Errorf("the folder has %q, want %q", got, want)
	}
	// Each file is taken from the one release's folder, not from "the newest".
	var asked []string
	for _, r := range g.Asked {
		if r.URL.Host == "github.example" {
			asked = append(asked, r.URL.Path)
		}
	}
	wantAsked := []string{
		"/releases/latest/download/checksums.txt",
		"/releases/download/v0.2.0/checksums.txt",
		"/releases/download/v0.2.0/mcsctl-darwin-arm64",
	}
	if !slices.Equal(asked, wantAsked) {
		t.Errorf("asked %q, want %q", asked, wantAsked)
	}
	for _, r := range g.Asked {
		if _, ok := r.Context().Deadline(); !ok {
			t.Errorf("asked for %s without a time limit", r.URL)
		}
	}
}

func TestARenamedRepositoryIsFollowed(t *testing.T) {
	g, c := release(), installed(t)
	g.Renamed = true
	want := folderOf(t, c)
	want["mcsctl"] = "-rwxr-xr-x " + next

	newest, err := g.Site().Update(t.Context(), c)
	if err != nil || newest != "v0.2.0" {
		t.Fatalf("got %q, %v, want v0.2.0", newest, err)
	}
	if got := folderOf(t, c); !maps.Equal(got, want) {
		t.Errorf("the folder has %q, want %q", got, want)
	}
	var asked []string
	for _, r := range g.Asked {
		if r.URL.Host == "github.example" {
			asked = append(asked, r.URL.Path)
		}
		if _, ok := r.Context().Deadline(); !ok {
			t.Errorf("asked for %s without a time limit", r.URL)
		}
	}
	wantAsked := []string{
		"/releases/latest/download/checksums.txt",
		"/renamed/releases/latest/download/checksums.txt",
		"/renamed/releases/download/v0.2.0/checksums.txt",
		"/renamed/releases/download/v0.2.0/mcsctl-darwin-arm64",
	}
	if !slices.Equal(asked, wantAsked) {
		t.Errorf("asked %q, want %q", asked, wantAsked)
	}
}

func TestAlreadyTheNewest(t *testing.T) {
	g, c := release(), installed(t)
	c.Version = "v0.2.0"
	want := folderOf(t, c)

	newest, err := g.Site().Update(t.Context(), c)
	if err != nil || newest != "v0.2.0" {
		t.Fatalf("got %q, %v, want v0.2.0", newest, err)
	}
	if len(g.Asked) != 1 {
		t.Errorf("made %d requests, want only the look", len(g.Asked))
	}
	if got := folderOf(t, c); !maps.Equal(got, want) {
		t.Errorf("the folder has %q, want %q", got, want)
	}
}

func TestAnUpdateThatGoesWrongLeavesTheProgram(t *testing.T) {
	const program = "mcsctl-darwin-arm64"
	for problem, tt := range map[string]struct {
		make func(*testing.T, *selfupdatetest.GitHub, selfupdate.Copy)
		says string
	}{
		"the download stops partway": {
			make: func(_ *testing.T, g *selfupdatetest.GitHub, _ selfupdate.Copy) { g.Cut = program },
			says: "couldn't download mcsctl-darwin-arm64 of release v0.2.0: the download stopped partway",
		},
		"the download doesn't match the release's checksum": {
			make: func(_ *testing.T, g *selfupdatetest.GitHub, _ selfupdate.Copy) { g.Files[program] = []byte("other") },
			says: "the download of mcsctl-darwin-arm64 doesn't match the release's checksum",
		},
		"the release has no checksum for the program": {
			make: func(_ *testing.T, g *selfupdatetest.GitHub, _ selfupdate.Copy) {
				g.Files["checksums.txt"] = []byte(strings.Repeat("0", 64) + "  mcplay-darwin-arm64\n")
			},
			says: "release v0.2.0 doesn't have one checksum for mcsctl-darwin-arm64",
		},
		"GitHub can't be reached": {
			make: func(_ *testing.T, g *selfupdatetest.GitHub, _ selfupdate.Copy) { g.Down = true },
			says: "couldn't look for the newest release, so try again later: couldn't reach github.example: no network",
		},
		"the release's checksums are too big": {
			make: func(_ *testing.T, g *selfupdatetest.GitHub, _ selfupdate.Copy) {
				g.Files["checksums.txt"] = []byte(strings.Repeat("0", 64<<10+1))
			},
			says: "couldn't download the checksums of release v0.2.0: github.example answered with too much",
		},
		"the program's folder can't be written to": {
			make: func(t *testing.T, _ *selfupdatetest.GitHub, c selfupdate.Copy) {
				folder := filepath.Dir(c.Path)
				if err := os.Chmod(folder, 0o500); err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = os.Chmod(folder, 0o700) })
			},
			says: "couldn't put the new mcsctl in place, so check that its folder can be written to: ",
		},
	} {
		t.Run(problem, func(t *testing.T) {
			g, c := release(), installed(t)
			want := folderOf(t, c)
			tt.make(t, g, c)

			_, err := g.Site().Update(t.Context(), c)
			if err == nil || !strings.HasPrefix(err.Error(), tt.says) {
				t.Errorf("got error %v, want %q", err, tt.says)
			}
			if got := folderOf(t, c); !maps.Equal(got, want) {
				t.Errorf("the folder has %q, want %q", got, want)
			}
		})
	}
}

func TestBuiltByHand(t *testing.T) {
	readme, err := os.ReadFile("../../README.md")
	if err != nil {
		t.Fatal(err)
	}
	for when, tt := range map[string]struct{ program, version string }{
		"from a commit after the newest release":   {"mcplay", "v0.2.0-3-g1a2b3c4"},
		"from the very commit of an older release": {"mcsctl", "v0.1.0"},
	} {
		g, c := release(), installed(t)
		c.Program, c.Version, c.Released = tt.program, tt.version, false
		want := folderOf(t, c)

		_, err := g.Site().Update(t.Context(), c)
		var byHand selfupdate.ByHandError
		if !errors.As(err, &byHand) || byHand != (selfupdate.ByHandError{Program: tt.program, Version: tt.version}) {
			t.Fatalf("%s: got %v", when, err)
		}
		lines := strings.Split(err.Error(), "\n")
		line := strings.TrimSpace(lines[len(lines)-1])
		if !strings.Contains(line, "install-"+tt.program+".sh") || !strings.Contains(string(readme), "\n"+line+"\n") {
			t.Errorf("%s: the message gives %q, which isn't the README's line for %s", when, line, tt.program)
		}
		if !strings.Contains(err.Error(), "built from the code by hand") {
			t.Errorf("%s: got %q, want it to say the copy was built by hand", when, err)
		}
		if len(g.Asked) != 0 {
			t.Errorf("%s: asked %d times", when, len(g.Asked))
		}
		if got := folderOf(t, c); !maps.Equal(got, want) {
			t.Errorf("%s: the folder has %q, want %q", when, got, want)
		}
	}
}

func TestWent(t *testing.T) {
	from := selfupdate.Copy{Program: "mcplay", Version: "v0.1.0"}
	for newest, want := range map[string]string{
		"v0.2.0": "mcplay went from v0.1.0 to v0.2.0.",
		"v0.1.0": "mcplay is already the newest, v0.1.0.",
	} {
		if got := selfupdate.Went(from, newest); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}

func TestNotUpdatedKeepsTheCause(t *testing.T) {
	cause := selfupdate.ByHandError{Program: "mcsctl", Version: "v0.1.0"}
	err := selfupdate.NotUpdated("mcsctl", cause)
	if want := "not updated, so mcsctl is as it was: " + cause.Error(); err.Error() != want {
		t.Errorf("got %q, want %q", err, want)
	}
	var byHand selfupdate.ByHandError
	if !errors.As(err, &byHand) || byHand != cause {
		t.Errorf("the cause isn't found in %v", err)
	}
}

// redirecting answers every request with one status and Location.
type redirecting struct {
	code int
	to   string
}

func (a redirecting) RoundTrip(r *http.Request) (*http.Response, error) {
	return &http.Response{
		StatusCode: a.code,
		Status:     http.StatusText(a.code),
		Header:     http.Header{"Location": {a.to}},
		Body:       http.NoBody,
		Request:    r,
	}, nil
}

// redirectingAway redirects the first request to another host, which answers with
// one status.
type redirectingAway struct{ then int }

func (a redirectingAway) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Host == "signin.example" {
		return redirecting{code: a.then}.RoundTrip(r)
	}
	return redirecting{code: http.StatusFound, to: "https://signin.example/"}.RoundTrip(r)
}

func TestASiteThatDoesNotSayWhichReleaseIsNewestIsAnError(t *testing.T) {
	for name, tt := range map[string]struct {
		answer http.RoundTripper
		says   string
	}{
		"no release":            {redirecting{code: http.StatusNotFound}, "there is no release yet"},
		"no redirect":           {redirecting{code: http.StatusOK}, "github.example answered OK, not with where the newest release is"},
		"redirects without end": {redirecting{code: http.StatusFound, to: "/sign-in"}, "github.example didn't say which release is the newest"},
		"a sign-in page":        {redirectingAway{then: http.StatusOK}, "signin.example answered OK, not with where the newest release is"},
		"gone after a redirect": {redirectingAway{then: http.StatusNotFound}, "there is no release yet"},
		"no location":           {redirecting{code: http.StatusFound}, "github.example didn't say which release is the newest"},
	} {
		s := selfupdate.Site{Client: &http.Client{Transport: tt.answer}, Address: "https://github.example/latest"}
		_, err := s.Update(t.Context(), installed(t))
		if err == nil || err.Error() != "couldn't look for the newest release, so try again later: "+tt.says {
			t.Errorf("%s: got %v, want %q", name, err, tt.says)
		}
	}
}

func TestAShorterDeadlineStillCounts(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 0)
	defer cancel()
	g := release()
	g.Silent = "all"
	_, err := g.Site().Update(ctx, installed(t))
	if !errors.Is(err, context.DeadlineExceeded) || !strings.Contains(err.Error(), "github.example didn't answer in time") {
		t.Errorf("got %v", err)
	}
}

// sinceThen answers for the files of an earlier release from that release, and
// all else as the site does now.
type sinceThen struct{ earlier, now *selfupdatetest.GitHub }

func (s *sinceThen) RoundTrip(r *http.Request) (*http.Response, error) {
	if strings.Contains(r.URL.Path, "/"+s.earlier.Version+"/") {
		return s.earlier.RoundTrip(r)
	}
	return s.now.RoundTrip(r)
}

func TestInstallTakesTheReleaseThatWasFound(t *testing.T) {
	found, c := release(), installed(t)
	want := folderOf(t, c)
	want["mcsctl"] = "-rwxr-xr-x " + next
	out := &sinceThen{earlier: found, now: found}
	s := found.Site()
	s.Client = &http.Client{Transport: out}

	r, err := s.Newest(t.Context())
	if err != nil || r.Version != "v0.2.0" {
		t.Fatalf("got %q, %v, want v0.2.0", r.Version, err)
	}
	out.now = selfupdatetest.Release("v0.3.0", map[string][]byte{"mcsctl-darwin-arm64": []byte("the program of v0.3.0")})
	if err := s.Install(t.Context(), c, r); err != nil {
		t.Fatal(err)
	}
	if got := folderOf(t, c); !maps.Equal(got, want) {
		t.Errorf("the folder has %q, want %q", got, want)
	}
}

func TestInstallLeavesACopyBuiltByHand(t *testing.T) {
	g, c := release(), installed(t)
	r, err := g.Site().Newest(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	c.Released, g.Asked = false, nil
	want := folderOf(t, c)

	err = g.Site().Install(t.Context(), c, r)
	var byHand selfupdate.ByHandError
	if !errors.As(err, &byHand) || byHand != (selfupdate.ByHandError{Program: c.Program, Version: c.Version}) {
		t.Errorf("got %v", err)
	}
	if len(g.Asked) != 0 {
		t.Errorf("asked %d times", len(g.Asked))
	}
	if got := folderOf(t, c); !maps.Equal(got, want) {
		t.Errorf("the folder has %q, want %q", got, want)
	}
}

func TestADeadlineEndsTheDownload(t *testing.T) {
	g, c := release(), installed(t)
	g.Silent = "mcsctl-darwin-arm64"
	want := folderOf(t, c)
	r, err := g.Site().Newest(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()

	err = g.Site().Install(ctx, c, r)
	says := "couldn't download mcsctl-darwin-arm64 of release v0.2.0: files.example didn't answer in time"
	if !errors.Is(err, context.DeadlineExceeded) || !strings.HasPrefix(err.Error(), says) {
		t.Errorf("got %v, want %q", err, says)
	}
	if got := folderOf(t, c); !maps.Equal(got, want) {
		t.Errorf("the folder has %q, want %q", got, want)
	}
}

func TestALookThatComesToNothing(t *testing.T) {
	for problem, tt := range map[string]struct {
		make func(*selfupdatetest.GitHub)
		says string
	}{
		"GitHub doesn't answer": {
			make: func(g *selfupdatetest.GitHub) { g.Silent = "all" },
			says: "couldn't look for the newest release, so try again later: github.example didn't answer in time",
		},
		"GitHub's answer makes no sense": {
			make: func(g *selfupdatetest.GitHub) { g.Nonsense = true },
			says: "couldn't look for the newest release, so try again later: github.example answered 200 OK, not with where the newest release is",
		},
	} {
		t.Run(problem, func(t *testing.T) {
			g := release()
			tt.make(g)
			ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
			defer cancel()

			_, err := g.Site().Newest(ctx)
			if err == nil || !strings.HasPrefix(err.Error(), tt.says) {
				t.Errorf("got %v, want %q", err, tt.says)
			}
		})
	}
}

func TestRunningIsTheCopyThatRuns(t *testing.T) {
	file, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	got, err := selfupdate.Running("mcplay", "v0.1.0", true)
	want := selfupdate.Copy{Program: "mcplay", Version: "v0.1.0", Released: true, Chip: runtime.GOARCH, Path: file}
	if err != nil || got != want {
		t.Errorf("got %+v, %v, want %+v", got, err, want)
	}
}
