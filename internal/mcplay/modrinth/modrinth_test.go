package modrinth_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/andycondon/mc-managed/internal/mcplay/modrinth"
	"github.com/andycondon/mc-managed/internal/pack"
	"github.com/andycondon/mc-managed/internal/pack/packtest"
)

// web stands in for Modrinth. It answers an address, without its query, with
// what is there.
type web struct {
	pages map[string]string
	asked []string // each address in full
	as    []string // what each question said was asking
}

func (w *web) RoundTrip(r *http.Request) (*http.Response, error) {
	if _, ok := r.Context().Deadline(); !ok {
		return nil, errors.New("asked without a time limit")
	}
	w.asked = append(w.asked, r.URL.String())
	w.as = append(w.as, r.Header.Get("User-Agent"))
	page, ok := w.pages[r.URL.Scheme+"://"+r.URL.Host+r.URL.Path]
	answer := &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Request: r}
	if !ok {
		answer.StatusCode = http.StatusNotFound
	}
	answer.Status = fmt.Sprint(answer.StatusCode)
	answer.Body = io.NopCloser(strings.NewReader(page))
	return answer, nil
}

func text(t *testing.T, value any) string {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

type object = map[string]any

func site(w *web) modrinth.Site { return modrinth.Site{Client: &http.Client{Transport: w}} }

// holding is a web whose Modrinth has what is does. It lists the main file of
// the version after another.
func holding(t *testing.T, is *packtest.Modrinth) *web {
	t.Helper()
	var files []object
	for i, file := range is.Versions["apiNew01"] {
		files = append(files, object{"filename": file.Name, "url": file.Address, "primary": i == 0, "hashes": object{"sha1": "abc", "sha512": file.SHA512}})
	}
	slices.Reverse(files)
	mods, err := is.Mods(t.Context(), []string{"apiNew01"})
	if err != nil {
		t.Fatal(err)
	}
	var versions, projects []object
	for _, mod := range mods {
		versions = append(versions, object{"id": mod.Version, "project_id": mod.ID})
		projects = append(projects, object{"id": mod.ID, "slug": mod.Name})
	}
	w := &web{pages: map[string]string{
		"https://api.modrinth.com/v2/version/apiNew01": text(t, object{"files": files}),
		"https://api.modrinth.com/v2/versions":         text(t, versions),
		"https://api.modrinth.com/v2/projects":         text(t, projects),
	}}
	for address, content := range is.Contents {
		page, err := url.PathUnescape(address)
		if err != nil {
			t.Fatal(err)
		}
		w.pages[page] = content
	}
	return w
}

func TestModrinthKeepsTheContract(t *testing.T) {
	packtest.TestModrinth(t, func(known *packtest.Modrinth) pack.Modrinth { return site(holding(t, known)) })
}

func TestTheModsOfManyVersionsTakeTwoQuestions(t *testing.T) {
	w := &web{pages: map[string]string{
		"https://api.modrinth.com/v2/versions": text(t, []object{
			{"id": "liNew001", "project_id": "gvQqBUqZ"},
			{"id": "apiNew01", "project_id": "P7dR8mSH"},
			{"id": "apiOld01", "project_id": "P7dR8mSH"},
		}),
		"https://api.modrinth.com/v2/projects": text(t, []object{
			{"id": "P7dR8mSH", "slug": "fabric-api"},
			{"id": "gvQqBUqZ", "slug": "lithium"},
		}),
	}}
	got, err := site(w).Mods(t.Context(), []string{"liNew001", "apiNew01", "apiOld01"})
	want := []pack.ModVersion{
		{Version: "liNew001", ID: "gvQqBUqZ", Name: "lithium"},
		{Version: "apiNew01", ID: "P7dR8mSH", Name: "fabric-api"},
		{Version: "apiOld01", ID: "P7dR8mSH", Name: "fabric-api"},
	}
	if err != nil || !slices.Equal(got, want) {
		t.Errorf("got %+v, %v, want %+v", got, err, want)
	}
	var asked []string
	for _, address := range w.asked {
		plain, err := url.QueryUnescape(address)
		if err != nil {
			t.Fatal(err)
		}
		asked = append(asked, plain)
	}
	if !slices.Equal(asked, []string{
		`https://api.modrinth.com/v2/versions?ids=["liNew001","apiNew01","apiOld01"]`,
		`https://api.modrinth.com/v2/projects?ids=["P7dR8mSH","gvQqBUqZ"]`,
	}) {
		t.Errorf("asked %v", asked)
	}
}

func TestNoVersionsAskModrinthNothing(t *testing.T) {
	w := &web{}
	if got, err := site(w).Mods(t.Context(), nil); err != nil || got != nil || w.asked != nil {
		t.Errorf("got %+v, %v after asking %v", got, err, w.asked)
	}
}

// elsewhere answers every address with a redirect to another host, and keeps the
// hosts it was asked for.
type elsewhere struct{ hosts []string }

func (e *elsewhere) RoundTrip(r *http.Request) (*http.Response, error) {
	e.hosts = append(e.hosts, r.URL.Host)
	return &http.Response{
		StatusCode: http.StatusFound,
		Status:     "302 Found",
		Header:     http.Header{"Location": {"https://made-up.example/main.jar"}},
		Body:       io.NopCloser(strings.NewReader("")),
		Request:    r,
	}, nil
}

func TestADownloadFollowsNoRedirect(t *testing.T) {
	e := &elsewhere{}
	s := modrinth.Site{Client: &http.Client{Transport: e}}
	err := s.Download(t.Context(), pack.File{Address: "https://cdn.modrinth.com/data/made-up/main.jar"}, io.Discard)
	if err == nil || err.Error() != "cdn.modrinth.com answered 302 Found, so try again later" {
		t.Errorf("got the error %v", err)
	}
	if !slices.Equal(e.hosts, []string{"cdn.modrinth.com"}) {
		t.Errorf("asked %v, want only cdn.modrinth.com", e.hosts)
	}
}

func TestModrinthIsToldThatMcplayAsks(t *testing.T) {
	is := packtest.Known()
	w := holding(t, is)
	s := site(w)
	if _, err := s.Files(t.Context(), "apiNew01"); err != nil {
		t.Fatal(err)
	}
	if err := s.Download(t.Context(), is.Versions["apiNew01"][0], io.Discard); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(w.as, []string{"mcplay", "mcplay"}) {
		t.Errorf("asked as %v", w.as)
	}
}
