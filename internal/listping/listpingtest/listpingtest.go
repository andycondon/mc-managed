// Package listpingtest helps tests that stand in for a game that is sent the
// server-list ping.
package listpingtest

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
)

// Read reads one ping as a game does, and returns the host and port that the asker
// named. It fails when what came isn't a status ping.
func Read(conn io.Reader) (host string, port uint16, err error) {
	hail, err := read(conn)
	if err != nil {
		return "", 0, err
	}
	request, err := read(conn)
	if err != nil {
		return "", 0, err
	}
	notAPing := errors.New("that isn't a status ping")
	body := bytes.NewReader(hail)
	number, err := binary.ReadUvarint(body)
	if err != nil || number != 0 {
		return "", 0, notAPing
	}
	// The version of the asker's game, which a game ignores.
	if _, err := binary.ReadUvarint(body); err != nil {
		return "", 0, notAPing
	}
	length, err := binary.ReadUvarint(body)
	if err != nil || length > uint64(body.Len()) {
		return "", 0, notAPing
	}
	name := make([]byte, length)
	_, _ = body.Read(name) // the length is checked above
	if err := binary.Read(body, binary.BigEndian, &port); err != nil {
		return "", 0, notAPing
	}
	// 1 says that a ping comes next, and the request for the status is number 0.
	next, err := binary.ReadUvarint(body)
	if err != nil || next != 1 || body.Len() != 0 || string(request) != "\x00" {
		return "", 0, notAPing
	}
	return string(name), port, nil
}

// Answer is a game's answer with that text, framed as a game sends it.
func Answer(text string) []byte {
	return message(append([]byte{0}, message([]byte(text))...))
}

// read reads one message, and no byte past it.
func read(conn io.Reader) ([]byte, error) {
	length, err := binary.ReadUvarint(oneByOne{conn})
	if err != nil {
		return nil, err
	}
	if length > 1<<21-1 {
		return nil, fmt.Errorf("a message of %d bytes is longer than any that Minecraft sends", length)
	}
	body := make([]byte, length)
	if _, err := io.ReadFull(conn, body); err != nil {
		return nil, err
	}
	return body, nil
}

// message puts the length of a message before it.
func message(body []byte) []byte {
	return append(binary.AppendUvarint(nil, uint64(len(body))), body...)
}

// oneByOne reads a byte at a time, so that nothing is taken from what follows.
type oneByOne struct{ io.Reader }

func (r oneByOne) ReadByte() (byte, error) {
	var b [1]byte
	_, err := io.ReadFull(r.Reader, b[:])
	return b[0], err
}
