package site_test

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/andycondon/mc-managed/internal/site"
)

// answering is a site that answers every address the same way, and keeps the last
// request.
type answering struct {
	code  int
	body  string
	asked *http.Request
}

func (a *answering) RoundTrip(r *http.Request) (*http.Response, error) {
	a.asked = r
	return &http.Response{
		StatusCode: a.code,
		Status:     http.StatusText(a.code),
		Header:     http.Header{},
		Body:       io.NopCloser(strings.NewReader(a.body)),
		Request:    r,
	}, nil
}

func client(a *answering) site.Client {
	return site.Client{HTTP: &http.Client{Transport: a}, Agent: "made-up"}
}

const address = "https://made-up.example/thing"

func TestJSONIsReadUnderTheAgentsNameAndWithATimeLimit(t *testing.T) {
	a := &answering{code: http.StatusOK, body: `{"name":"stairs"}`}
	var reply struct{ Name string }
	if err := client(a).JSON(t.Context(), "the thing", address, &reply); err != nil || reply.Name != "stairs" {
		t.Fatalf("got %+v, %v", reply, err)
	}
	if _, ok := a.asked.Context().Deadline(); !ok {
		t.Error("asked without a time limit")
	}
	if got := a.asked.Header.Get("User-Agent"); got != "made-up" {
		t.Errorf("called itself %q", got)
	}
}

func TestASpanIsAskedForAsAPart(t *testing.T) {
	a := &answering{code: http.StatusPartialContent, body: "abc"}
	got, err := client(a).Bytes(t.Context(), address, "bytes=0-2")
	if err != nil || string(got) != "abc" || a.asked.Header.Get("Range") != "bytes=0-2" {
		t.Errorf("got %q, %v, asking for %q", got, err, a.asked.Header.Get("Range"))
	}
}

func TestWhatASiteDoesNotHaveIsNotFound(t *testing.T) {
	err := client(&answering{code: http.StatusNotFound}).JSON(t.Context(), "the thing", address, new(any))
	if !errors.Is(err, site.ErrNotFound) || err.Error() != "the thing: there is no such thing, so check its name" {
		t.Errorf("got %v", err)
	}
}

func TestAnAnswerThatCannotBeUsedIsAnError(t *testing.T) {
	for name, tt := range map[string]struct {
		code       int
		body, span string
		want       string
	}{
		"another status": {code: http.StatusBadGateway, want: "made-up.example answered Bad Gateway, so try again later"},
		"a whole file":   {code: http.StatusOK, body: "abc", span: "bytes=0-1", want: "made-up.example answered OK, so try again later"},
		"too much":       {code: http.StatusOK, body: strings.Repeat(" ", 16<<20+1), want: "made-up.example answered with too much"},
	} {
		_, err := client(&answering{code: tt.code, body: tt.body}).Bytes(t.Context(), address, tt.span)
		if err == nil || err.Error() != tt.want {
			t.Errorf("%s: got %v, want %q", name, err, tt.want)
		}
	}
	err := client(&answering{code: http.StatusBadGateway}).JSON(t.Context(), "the thing", address, new(any))
	if bad := (site.StatusError{}); !errors.As(err, &bad) || bad.Code != http.StatusBadGateway {
		t.Errorf("got %v, want the status", err)
	}
	err = client(&answering{code: http.StatusOK, body: "<html>"}).JSON(t.Context(), "the thing", address, new(any))
	if err == nil || err.Error() != "the thing: the answer can't be read" {
		t.Errorf("got %v for what isn't JSON", err)
	}
}
