// Package listping is the server-list ping that a player's own game sends to each
// server in its list, over a connection that is already open. It opens none and
// sets no time limit: its callers do.
package listping

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
)

// largest is the longest message that Minecraft sends, in bytes.
const largest = 1<<21 - 1

// ErrNotAGame is the error for an answer that no game gives.
var ErrNotAGame = errors.New("what answers isn't a Minecraft server, so check the address")

// Ask sends the ping, reads the whole answer and returns its text, which is valid
// JSON. The host and port are the name the asker knows the server by.
func Ask(conn io.ReadWriter, host string, port uint16) ([]byte, error) {
	const hello, status = 0, 0 // the number of each message, and of the answer
	hail := binary.AppendUvarint(nil, hello)
	hail = binary.AppendUvarint(hail, 0) // the version of the asker's game, which a ping needn't say
	hail = binary.AppendUvarint(hail, uint64(len(host)))
	hail = append(hail, host...)
	hail = binary.BigEndian.AppendUint16(hail, port)
	hail = binary.AppendUvarint(hail, 1) // what comes next is a ping, not a player
	if _, err := conn.Write(append(message(hail), message([]byte{status})...)); err != nil {
		return nil, err
	}
	in := bufio.NewReader(conn)
	length, err := binary.ReadUvarint(in)
	if err != nil {
		return nil, err
	}
	if length > largest {
		return nil, ErrNotAGame
	}
	answer := make([]byte, length)
	if _, err := io.ReadFull(in, answer); err != nil {
		return nil, err
	}
	body := bytes.NewReader(answer)
	number, err := binary.ReadUvarint(body)
	if err != nil || number != status {
		return nil, ErrNotAGame
	}
	size, err := binary.ReadUvarint(body)
	if err != nil || size != uint64(body.Len()) {
		return nil, ErrNotAGame
	}
	text := answer[len(answer)-body.Len():]
	if !json.Valid(text) {
		return nil, ErrNotAGame
	}
	return text, nil
}

// message puts the length of a message before it.
func message(body []byte) []byte {
	return append(binary.AppendUvarint(nil, uint64(len(body))), body...)
}
