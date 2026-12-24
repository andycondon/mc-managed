//go:build slow

package gameserver

import (
	"net"
	"testing"

	"github.com/andycondon/mc-managed/internal/listping/listpingtest"
)

// overTheNetwork asks as main does, with no SRV lookup: an IP address needs none.
func overTheNetwork() Asker {
	return Asker{Dial: (&net.Dialer{}).DialContext}
}

// listen stands in for a game's port, and gives play the first connection to it.
func listen(t *testing.T, play func(net.Conn)) (address string) {
	t.Helper()
	port, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { port.Close() })
	go func() {
		conn, err := port.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		play(conn)
	}()
	return port.Addr().String()
}

func TestAServerThatAnswersOverTheNetwork(t *testing.T) {
	t.Parallel()
	address := listen(t, func(conn net.Conn) {
		if _, _, err := listpingtest.Read(conn); err != nil {
			t.Error(err)
			return
		}
		_, _ = conn.Write(listpingtest.Answer(`{"version":{"name":"1.21.11"}}`))
	})
	got, err := overTheNetwork().Ask(t.Context(), address)
	if err != nil || got.Minecraft != "1.21.11" {
		t.Errorf("got %+v and %v", got, err)
	}
}

func TestNoAnswerOverTheNetwork(t *testing.T) {
	t.Parallel()
	t.Run("nothing listens on the port", func(t *testing.T) {
		port, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		address := port.Addr().String()
		port.Close()
		if _, err := overTheNetwork().Ask(t.Context(), address); err == nil {
			t.Error("got an answer from a port that nothing listens on")
		}
	})
	t.Run("the connection is closed with no data", func(t *testing.T) {
		address := listen(t, func(net.Conn) {})
		if _, err := overTheNetwork().Ask(t.Context(), address); err == nil {
			t.Error("got an answer from a connection that was closed")
		}
	})
}
