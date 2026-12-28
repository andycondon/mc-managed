// Package site asks a web site for JSON or for bytes, with a limit on the time
// and on the size of the answer.
package site

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"
)

// Client asks web sites with HTTP, and calls itself Agent.
type Client struct {
	HTTP  *http.Client
	Agent string
}

const (
	askLimit   = 30 * time.Second // for one answer
	replyLimit = 16 << 20         // bytes in one answer
)

// ErrNotFound is the error for something that a site doesn't have.
var ErrNotFound = errors.New("there is no such thing, so check its name")

// StatusError is the error for a status that isn't the one asked for.
type StatusError struct {
	Host   string
	Code   int
	Status string // Code, with its words
}

func (e StatusError) Error() string { return e.Host + " answered " + e.Status + ", so try again later" }

// JSON reads the JSON at address into reply. what says what was asked for, in the
// error.
func (c Client) JSON(ctx context.Context, what, address string, reply any) error {
	body, err := c.Bytes(ctx, address, "")
	if err == nil && json.Unmarshal(body, reply) != nil {
		err = errors.New("the answer can't be read")
	}
	if err != nil {
		return fmt.Errorf("%s: %w", what, err)
	}
	return nil
}

// Bytes returns what is at address, or only the bytes that span names, such as
// "bytes=0-99", when it isn't empty.
func (c Client) Bytes(ctx context.Context, address, span string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, askLimit)
	defer cancel()
	ask, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	ask.Header.Set("User-Agent", c.Agent)
	want := http.StatusOK
	if span != "" {
		ask.Header.Set("Range", span)
		want = http.StatusPartialContent
	}
	answer, err := c.HTTP.Do(ask)
	if err != nil {
		return nil, err
	}
	defer answer.Body.Close()
	switch answer.StatusCode {
	case want:
	case http.StatusNotFound:
		return nil, ErrNotFound
	default: // a whole file in place of a span is one, and isn't read
		return nil, StatusError{Host: ask.URL.Host, Code: answer.StatusCode, Status: answer.Status}
	}
	body, err := io.ReadAll(io.LimitReader(answer.Body, replyLimit+1))
	if err == nil && len(body) > replyLimit {
		err = fmt.Errorf("%s answered with too much", ask.URL.Host)
	}
	return body, err
}
