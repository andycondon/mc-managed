package resticcli_test

import (
	"testing"

	"github.com/andycondon/mc-managed/internal/resticcli"
)

func TestIDReadsTheStoreIDFromWhatResticPrints(t *testing.T) {
	for name, tt := range map[string]struct {
		stdout  []byte
		want    string
		wantErr bool
	}{
		"an ID is there":    {[]byte(`{"version":2,"id":"abc123"}`), "abc123", false},
		"there is no ID":    {[]byte(`{"version":2}`), "", true},
		"output isn't JSON": {[]byte("repository is locked"), "", true},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := resticcli.ID(tt.stdout)
			if got != tt.want || (err != nil) != tt.wantErr {
				t.Errorf("got %q, %v, want %q, error %t", got, err, tt.want, tt.wantErr)
			}
		})
	}
}

func TestSaidReturnsTheMessageResticLastSaidInOneLine(t *testing.T) {
	for name, tt := range map[string]struct {
		stderr []byte
		want   string
	}{
		"a JSON message":        {[]byte(`{"message_type":"exit_error","code":1,"message":"Fatal: no"}`), "Fatal: no"},
		"a plain line":          {[]byte("it is broken\n"), "it is broken"},
		"a stack trace follows": {[]byte(`{"message_type":"exit_error","code":1,"message":"Fatal: no\ngithub.com/restic/x.go:57"}`), "Fatal: no"},
		"nothing at all":        {nil, "it doesn't say why, so look the store over with `restic check`"},
		"two JSON lines":        {[]byte("{\"message\":\"first\"}\n{\"message\":\"last\"}\n"), "last"},
	} {
		t.Run(name, func(t *testing.T) {
			if got := resticcli.Said(tt.stderr); got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}
