// Package console runs a command on the console of a running game, over the network,
// with the protocol called RCON.
package console

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"time"
)

// limit is how long the game has to answer. It answers between two ticks, and a busy
// one can be seconds late.
const limit = 10 * time.Second

// The kinds of packet. The answer to a password has the kind that a command has.
const (
	replyKind    = 0
	commandKind  = 2
	passwordKind = 3
)

const (
	// shortest is the length of a packet with no text: its id, its kind and two zero
	// bytes.
	shortest = 10
	// longest is more than any packet that the game sends.
	longest = 1 << 16
)

var (
	errRefused     = errors.New("the game's console refused the password: RCON_PASSWORD has to be the one the game has")
	errNotAConsole = errors.New("what answers isn't a Minecraft server's console")
)

// Run runs command on the console of the game at address, a host and a port, and
// returns the game's reply.
func Run(ctx context.Context, address, password, command string) (string, error) {
	return run(ctx, address, password, command, (&net.Dialer{}).DialContext)
}

// run is Run over a connection that dial makes.
func run(ctx context.Context, address, password, command string, dial func(ctx context.Context, network, address string) (net.Conn, error)) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	conn, err := dial(ctx, "tcp", address)
	if err != nil {
		return "", fmt.Errorf("the game's console can't be reached: %w", err)
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	reply, err := ask(conn, password, command)
	switch {
	case err == nil:
		return reply, nil
	case errors.Is(err, errRefused):
		return "", err
	case ctx.Err() != nil:
		err = ctx.Err()
	}
	return "", fmt.Errorf("the game's console doesn't answer: %w", err)
}

// ask gives the password, then the command, and returns the reply to the command. The
// game reads one packet at a time, so each is answered before the next is sent. A reply
// over 4096 bytes comes in more packets, of which only the first is read: no command
// asked here has one.
func ask(conn io.ReadWriter, password, command string) (string, error) {
	const passwordID, commandID, refusedID = 1, 2, -1
	if err := send(conn, passwordID, passwordKind, password); err != nil {
		return "", err
	}
	id, kind, _, err := receive(conn)
	switch {
	case err != nil:
		return "", err
	case id == refusedID && kind == commandKind:
		return "", errRefused
	case id != passwordID || kind != commandKind:
		return "", errNotAConsole
	}
	if err := send(conn, commandID, commandKind, command); err != nil {
		return "", err
	}
	id, kind, reply, err := receive(conn)
	switch {
	case err != nil:
		return "", err
	case id != commandID || kind != replyKind:
		return "", errNotAConsole
	}
	return reply, nil
}

// send writes a packet in a single Write: the length of all that follows, the id, the
// kind, the text and two zero bytes.
func send(out io.Writer, id, kind int32, text string) error {
	packet := binary.LittleEndian.AppendUint32(nil, uint32(shortest+len(text)))
	packet = binary.LittleEndian.AppendUint32(packet, uint32(id))
	packet = binary.LittleEndian.AppendUint32(packet, uint32(kind))
	packet = append(packet, text...)
	_, err := out.Write(append(packet, 0, 0))
	return err
}

// receive reads one packet.
func receive(in io.Reader) (id, kind int32, text string, err error) {
	var length int32
	if err := binary.Read(in, binary.LittleEndian, &length); err != nil {
		return 0, 0, "", err
	}
	if length < shortest || length > longest {
		return 0, 0, "", errNotAConsole
	}
	rest := make([]byte, length)
	if _, err := io.ReadFull(in, rest); err != nil {
		return 0, 0, "", err
	}
	id = int32(binary.LittleEndian.Uint32(rest))
	kind = int32(binary.LittleEndian.Uint32(rest[4:]))
	return id, kind, string(rest[8 : length-2]), nil
}
