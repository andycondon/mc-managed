package versioned

import (
	"errors"
	"strings"
	"testing"
)

type note struct {
	Text string `json:"text"`
}

func TestDecodeRefusesANewerFormat(t *testing.T) {
	for name, data := range map[string]string{
		"the same shape": `{"format": 3, "body": {"text": "new"}}`,
		"another shape":  `{"format": 3, "body": ["new"]}`,
		"no body":        `{"format": 3, "pages": []}`,
	} {
		got := note{Text: "old"}
		err := Decode([]byte(data), 2, &got)
		var newer *NewerError
		if !errors.As(err, &newer) || newer.Format != 3 || newer.Known != 2 {
			t.Errorf("%s: got error %v, want a NewerError for format 3, knowing 2", name, err)
			continue
		}
		if !strings.Contains(err.Error(), "this program needs updating") {
			t.Errorf("%s: %q doesn't say the program needs updating", name, err)
		}
		if got.Text != "old" {
			t.Errorf("%s: the refused body was read: %+v", name, got)
		}
	}
}

func TestDecodeReadsAFormatItKnows(t *testing.T) {
	for _, format := range []int{1, 2} {
		data, err := Encode(format, note{Text: "hello"})
		if err != nil {
			t.Fatal(err)
		}
		var got note
		if err := Decode(data, 2, &got); err != nil || got.Text != "hello" {
			t.Errorf("format %d: got %+v, %v", format, got, err)
		}
	}
}

func TestDecodeRefusesWhatEncodeNeverWrites(t *testing.T) {
	for data, want := range map[string]string{
		`{"text": "hello"}`:               "no format number",
		`{"format": 1}`:                   "no body",
		`{"format": 1, "body": null}`:     "no body",
		`{"format": 1, "body": {"text": `: "unexpected end of JSON input",
	} {
		var got note
		if err := Decode([]byte(data), 1, &got); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: got error %v, want one with %q", data, err, want)
		}
	}
}
