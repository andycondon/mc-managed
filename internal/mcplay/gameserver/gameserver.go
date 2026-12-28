// Package gameserver asks the game at a server's address what the server runs, with
// the server-list ping, finding the server as a player's own game does.
package gameserver

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"strconv"
	"strings"
	"time"

	"github.com/andycondon/mc-managed/internal/listping"
	"github.com/andycondon/mc-managed/internal/pack"
)

// gamePort is the port of a Minecraft server whose address names none.
const gamePort = 25565

const (
	// limit is how long the whole question may take. A server that answers does so
	// well within it, and a player waits for this before their game starts.
	limit = 4 * time.Second
	// lookupLimit is how long the SRV lookup may take of that. A network that drops
	// the lookup then still leaves time to ask the game.
	lookupLimit = time.Second
)

// Asker asks a server what it runs, over connections and lookups that main gives it.
type Asker struct {
	Dial      func(ctx context.Context, network, address string) (net.Conn, error)
	LookupSRV func(ctx context.Context, service, proto, name string) (string, []*net.SRV, error)
}

// Ask asks the game at address what the server runs. The address is a host name or an
// IP address, an IPv6 one in brackets, each with or without a port. Every error
// means that the server gave no answer.
func (a Asker) Ask(ctx context.Context, address string) (pack.Running, error) {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	host, port := split(address)
	conn, err := a.Dial(ctx, "tcp", a.find(ctx, host, port))
	if err != nil {
		return pack.Running{}, failure(ctx, fmt.Errorf("nothing can be reached at the game address, so check the network and the address that `mcplay config` shows: %w", err))
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	// The game is told the name that was typed, since a server behind a proxy is
	// found by it.
	text, err := listping.Ask(conn, host, port)
	if errors.Is(err, listping.ErrNotAGame) {
		return pack.Running{}, err
	}
	if err != nil {
		return pack.Running{}, failure(ctx, fmt.Errorf("the connection ended before an answer came: %w", err))
	}
	return read(text)
}

// failure is err, or that the time ran out when that is why it happened.
func failure(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return fmt.Errorf("no answer came in time: %w", ctx.Err())
	}
	return err
}

// split takes a game address apart.
func split(address string) (host string, port uint16) {
	host, written, err := net.SplitHostPort(address)
	if err != nil { // no port is written
		return strings.Trim(address, "[]"), gamePort
	}
	number, _ := strconv.ParseUint(written, 10, 16) // the config has checked it
	return host, uint16(number)
}

// find is where to connect for the server at host and port. As Minecraft does, it
// looks for an SRV record of a name on the usual port.
func (a Asker) find(ctx context.Context, host string, port uint16) string {
	if _, err := netip.ParseAddr(host); err != nil && port == gamePort {
		ctx, cancel := context.WithTimeout(ctx, lookupLimit)
		defer cancel()
		if _, records, err := a.LookupSRV(ctx, "minecraft", "tcp", host); err == nil && len(records) > 0 {
			host, port = strings.TrimSuffix(records[0].Target, "."), records[0].Port
		}
	}
	return net.JoinHostPort(host, strconv.Itoa(int(port)))
}

// read takes what the server runs from the text of its answer.
func read(text []byte) (pack.Running, error) {
	var answer struct {
		Version struct {
			Name string `json:"name"`
		} `json:"version"`
		Description json.RawMessage `json:"description"`
	}
	if err := json.Unmarshal(text, &answer); err != nil {
		return pack.Running{}, listping.ErrNotAGame
	}
	// A description that is missing or can't be read is no text: the server did answer.
	var description any
	_ = json.Unmarshal(answer.Description, &description)
	var plain strings.Builder
	join(&plain, description)
	return pack.ReadRunning(answer.Version.Name, plain.String())
}

// join writes the text of a description, or of a part of one, in order. It is a
// string, a text object or a list of these, and anything else has no text.
func join(to *strings.Builder, part any) {
	switch part := part.(type) {
	case string:
		to.WriteString(part)
	case []any:
		for _, one := range part {
			join(to, one)
		}
	case map[string]any:
		join(to, part["text"])
		join(to, part["extra"])
	}
}
