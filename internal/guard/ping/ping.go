// Package ping asks a game whether it answers, with the server-list ping that a
// player's own game sends to each server in its list.
package ping

import (
	"context"
	"fmt"
	"net"
	"time"

	"github.com/andycondon/mc-managed/internal/listping"
)

// limit is how long the game has to answer. One that answers does so in milliseconds,
// and whoever asks for a report waits for this.
const limit = 3 * time.Second

// Game asks the game at address, a host and a port, and returns why there was no
// answer, or nil when there was one.
func Game(ctx context.Context, address string) error {
	return game(ctx, address, (&net.Dialer{}).DialContext)
}

// game is Game over a connection that dial makes.
func game(ctx context.Context, address string, dial func(ctx context.Context, network, address string) (net.Conn, error)) error {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	conn, err := dial(ctx, "tcp", address)
	if err != nil {
		return fmt.Errorf("the game can't be reached: %w", err)
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	if _, err := listping.Ask(conn, "minecraft", 25565); err != nil { // the game ignores both
		if ctx.Err() != nil {
			err = ctx.Err()
		}
		return fmt.Errorf("the game doesn't answer: %w", err)
	}
	return nil
}
