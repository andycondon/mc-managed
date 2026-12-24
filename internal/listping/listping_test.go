package listping_test

import (
	"errors"
	"io"
	"net"
	"strings"
	"testing"

	"github.com/andycondon/mc-managed/internal/listping"
	"github.com/andycondon/mc-managed/internal/listping/listpingtest"
)

func TestOnlyAGamesWholeAnswerIsAnAnswer(t *testing.T) {
	text := `{"version":{"name":"1.21.11"},"description":"` + strings.Repeat("x", 300) + `"}`
	well := string(listpingtest.Answer(text))
	for name, tt := range map[string]struct {
		host   string
		port   uint16
		answer string
		text   string
		want   error
	}{
		"a game's":             {"minecraft", 25565, well, text, nil},
		"asked by a long name": {strings.Repeat("a", 200) + ".example.com", 1234, well, text, nil},
		"half of a game's":     {"minecraft", 25565, well[:len(well)/2], "", io.ErrUnexpectedEOF},
		"nothing":              {"minecraft", 25565, "", "", io.EOF},
		"another message":      {"minecraft", 25565, "\x01\x05", "", listping.ErrNotAGame},
		"text that isn't JSON": {"minecraft", 25565, string(listpingtest.Answer("hello")), "", listping.ErrNotAGame},
		"far too long":         {"minecraft", 25565, "\xff\xff\xff\xff\x0f", "", listping.ErrNotAGame},
		"a web server's":       {"minecraft", 25565, "HTTP/1.1 400 Bad Request\r\n\r\n" + strings.Repeat("x", 100), "", listping.ErrNotAGame},
	} {
		t.Run(name, func(t *testing.T) {
			ours, game := net.Pipe()
			defer ours.Close()
			wrong := make(chan error, 1)
			var host string
			var port uint16
			go func() {
				var err error
				host, port, err = listpingtest.Read(game)
				wrong <- err
				_, _ = io.WriteString(game, tt.answer)
				game.Close()
			}()
			got, err := listping.Ask(ours, tt.host, tt.port)
			if !errors.Is(err, tt.want) {
				t.Errorf("got %v, want %v", err, tt.want)
			}
			if string(got) != tt.text {
				t.Errorf("got the text %q, want %q", got, tt.text)
			}
			if err := <-wrong; err != nil {
				t.Errorf("the game was sent something else: %v", err)
			}
			if host != tt.host || port != tt.port {
				t.Errorf("the game was sent %q and %d, want %q and %d", host, port, tt.host, tt.port)
			}
		})
	}
}
