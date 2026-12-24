//go:build slow

package console

import (
	"net"
	"testing"
)

// listen stands in for a game's console port, and gives serve each connection to it.
func listen(t *testing.T, serve func(net.Conn)) (address string) {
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
			serve(conn)
		}
	}()
	return port.Addr().String()
}

func TestTheConsoleOverTheNetwork(t *testing.T) {
	t.Parallel()
	address := listen(t, func(conn net.Conn) {
		defer conn.Close()
		if err := play(conn); err != nil {
			t.Error(err)
		}
	})
	got, err := Run(t.Context(), address, password, command)
	if err != nil || got != reply {
		t.Errorf("got %q and %v, want %q", got, err, reply)
	}
}
