package console

import (
	"context"
	"errors"
	"io"
	"net"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

// The packets of one exchange, byte by byte, so that the tests don't rest on the
// code's own packets.
const (
	password = "secret"
	command  = "data get storage mcs:join copy"
	reply    = `Storage mcs:join has the following contents: "Dec 22"`

	passwordSent = "\x10\x00\x00\x00" + "\x01\x00\x00\x00" + "\x03\x00\x00\x00" + password + "\x00\x00"
	accepted     = "\x0a\x00\x00\x00" + "\x01\x00\x00\x00" + "\x02\x00\x00\x00" + "\x00\x00"
	refused      = "\x0a\x00\x00\x00" + "\xff\xff\xff\xff" + "\x02\x00\x00\x00" + "\x00\x00"
	commandSent  = "\x28\x00\x00\x00" + "\x02\x00\x00\x00" + "\x02\x00\x00\x00" + command + "\x00\x00"
	answered     = "\x3f\x00\x00\x00" + "\x02\x00\x00\x00" + "\x00\x00\x00\x00" + reply + "\x00\x00"
)

// read takes one packet as the game does, with a single read, and returns what is
// wrong with it.
func read(conn io.Reader, want string) error {
	packet := make([]byte, 1024)
	n, err := conn.Read(packet)
	if err != nil {
		return err
	}
	if got := string(packet[:n]); got != want {
		return errors.New("the game was sent " + got)
	}
	return nil
}

// play answers the password and then the command as the game does, and returns what is
// wrong with what it was sent.
func play(conn io.ReadWriter) error {
	for _, turn := range []struct{ want, answer string }{{passwordSent, accepted}, {commandSent, answered}} {
		if err := read(conn, turn.want); err != nil {
			return err
		}
		if _, err := io.WriteString(conn, turn.answer); err != nil {
			return err
		}
	}
	return nil
}

func TestACommandGetsTheGamesReply(t *testing.T) {
	ours, game := net.Pipe()
	defer ours.Close()
	wrong := make(chan error, 1)
	go func() {
		defer game.Close()
		wrong <- play(game)
	}()
	got, err := ask(ours, password, command)
	if err != nil || got != reply {
		t.Errorf("got %q and %v, want %q", got, err, reply)
	}
	if err := <-wrong; err != nil {
		t.Error(err)
	}
}

func TestAWrongPasswordIsRefused(t *testing.T) {
	ours, game := net.Pipe()
	more := make(chan error, 1)
	go func() {
		defer game.Close()
		if err := read(game, passwordSent); err != nil {
			t.Error(err)
		}
		_, _ = io.WriteString(game, refused)
		_, err := game.Read(make([]byte, 1))
		more <- err
	}()
	_, err := ask(ours, password, command)
	ours.Close()
	if !errors.Is(err, errRefused) || strings.Contains(err.Error(), password) {
		t.Errorf("got %v, want that the password was refused, without the password", err)
	}
	if err := <-more; err != io.EOF {
		t.Errorf("got %v from the game's end, want nothing more sent", err)
	}
}

func TestOnlyAConsolesAnswerIsAnAnswer(t *testing.T) {
	for name, tt := range map[string]struct {
		answer string
		want   error
	}{
		"nothing":             {"", io.EOF},
		"half a packet":       {accepted[:len(accepted)/2], io.ErrUnexpectedEOF},
		"a web server's text": {"HTTP/1.1 400 Bad Request\r\n\r\n", errNotAConsole},
		"another id":          {"\x0a\x00\x00\x00\x07\x00\x00\x00\x02\x00\x00\x00\x00\x00", errNotAConsole},
		"a length of 9":       {"\x09\x00\x00\x00\x01\x00\x00\x00\x02\x00\x00\x00\x00", errNotAConsole},
	} {
		t.Run(name, func(t *testing.T) {
			ours, game := net.Pipe()
			defer ours.Close()
			wrong := make(chan error, 1)
			go func() {
				wrong <- read(game, passwordSent)
				_, _ = io.WriteString(game, tt.answer)
				game.Close()
			}()
			if _, err := ask(ours, password, command); !errors.Is(err, tt.want) {
				t.Errorf("got %v, want %v", err, tt.want)
			}
			if err := <-wrong; err != nil {
				t.Error(err)
			}
		})
	}
}

// The caller sets no limit here.
func TestAFrozenGameIsWaitedForTenSeconds(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ours, frozen := net.Pipe() // nothing reads or writes the game's end
		defer frozen.Close()
		dial := func(context.Context, string, string) (net.Conn, error) { return ours, nil }
		start := time.Now()
		_, err := run(context.Background(), "minecraft:25575", password, command, dial)
		if waited := time.Since(start); !errors.Is(err, context.DeadlineExceeded) || waited != 10*time.Second {
			t.Errorf("got %v after %s, want that the time ran out after 10s", err, waited)
		}
	})
}
