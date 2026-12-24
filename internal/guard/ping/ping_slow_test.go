//go:build slow

package ping

import (
	"context"
	"errors"
	"net"
	"testing"
	"time"

	"github.com/andycondon/mc-managed/internal/listping/listpingtest"
)

// listen stands in for a game's port, and gives play each connection to it. A frozen
// game's port still takes connections, since the kernel does that.
func listen(t *testing.T, play func(net.Conn)) (address string) {
	t.Helper()
	port, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { port.Close() })
	go func() {
		for {
			conn, err := port.Accept()
			if err != nil {
				return
			}
			play(conn)
		}
	}()
	return port.Addr().String()
}

func TestAGameThatAnswers(t *testing.T) {
	t.Parallel()
	address := listen(t, func(conn net.Conn) {
		defer conn.Close()
		host, port, err := listpingtest.Read(conn)
		if err != nil {
			t.Error(err)
		} else if host != "minecraft" || port != 25565 {
			t.Errorf("the game was asked for as %q, port %d", host, port)
		}
		_, _ = conn.Write(listpingtest.Answer(`{"version":{"name":"1.21.11"}}`))
	})
	if err := Game(t.Context(), address); err != nil {
		t.Error(err)
	}
}

func TestAGameThatDoesNotAnswer(t *testing.T) {
	t.Parallel()
	t.Run("it is frozen", func(t *testing.T) {
		address := listen(t, func(conn net.Conn) { t.Cleanup(func() { conn.Close() }) })
		ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
		defer cancel()
		if err := Game(ctx, address); !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("got %v, want that the time ran out", err)
		}
	})
	t.Run("its port isn't open yet", func(t *testing.T) {
		port, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		address := port.Addr().String()
		port.Close()
		if err := Game(t.Context(), address); err == nil {
			t.Error("got an answer from a port that nothing listens on")
		}
	})
}
