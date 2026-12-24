package ping

import (
	"context"
	"errors"
	"net"
	"testing"
	"testing/synctest"
	"time"
)

// The caller sets no limit here, as the status job sets none.
func TestAFrozenGameIsWaitedForThreeSeconds(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ours, frozen := net.Pipe() // nothing reads or writes the game's end
		defer frozen.Close()
		dial := func(context.Context, string, string) (net.Conn, error) { return ours, nil }
		start := time.Now()
		err := game(context.Background(), "minecraft:25565", dial)
		if waited := time.Since(start); !errors.Is(err, context.DeadlineExceeded) || waited != 3*time.Second {
			t.Errorf("got %v after %s, want that the time ran out after 3s", err, waited)
		}
	})
}
