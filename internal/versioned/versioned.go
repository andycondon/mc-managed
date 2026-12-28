// Package versioned writes and reads JSON that carries a format number, so a
// program refuses what a newer one wrote instead of misreading it.
package versioned

import (
	"encoding/json"
	"errors"
	"fmt"
)

// envelope is what is written: the format number beside the body. The body is
// read only once its format is known, since a newer one may have any shape.
type envelope struct {
	Format int             `json:"format"`
	Body   json.RawMessage `json:"body"`
}

// NewerError says that what was read is in a newer format than the program knows.
type NewerError struct {
	Format int // the format it is in
	Known  int // the newest format the program knows
}

func (e *NewerError) Error() string {
	return fmt.Sprintf("it is in format %d, and this program knows none newer than %d: this program needs updating, by `mcsctl update`, `mcplay update` or a newer mcs-guard image in the compose file", e.Format, e.Known)
}

// Encode returns body as JSON in the given format, which counts from 1.
func Encode(format int, body any) ([]byte, error) {
	raw, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	data, err := json.MarshalIndent(envelope{Format: format, Body: raw}, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}

// Decode reads into body, a pointer, what Encode wrote. known is the newest
// format the program knows; it returns a *NewerError for a newer one, and
// leaves body as it was.
func Decode(data []byte, known int, body any) error {
	var e envelope
	if err := json.Unmarshal(data, &e); err != nil {
		return err
	}
	switch {
	case e.Format < 1:
		return errors.New("it has no format number")
	case e.Format > known:
		return &NewerError{Format: e.Format, Known: known}
	case e.Body == nil || string(e.Body) == "null":
		return errors.New("it has no body")
	}
	return json.Unmarshal(e.Body, body)
}
