package gameserver

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"reflect"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/andycondon/mc-managed/internal/listping"
	"github.com/andycondon/mc-managed/internal/listping/listpingtest"
	"github.com/andycondon/mc-managed/internal/mcsctl/pack"
)

// plays makes a Dial that connects to a stand-in for a game, which play acts.
func plays(t *testing.T, play func(net.Conn)) func(context.Context, string, string) (net.Conn, error) {
	return func(context.Context, string, string) (net.Conn, error) {
		ours, games := net.Pipe()
		done := make(chan struct{})
		t.Cleanup(func() { games.Close(); <-done })
		go func() {
			defer close(done)
			play(games)
		}()
		return ours, nil
	}
}

// answers is a game that reads the ping and sends those bytes, then closes.
func answers(t *testing.T, sent []byte) func(net.Conn) {
	return func(conn net.Conn) {
		defer conn.Close()
		if _, _, err := listpingtest.Read(conn); err != nil {
			t.Error(err)
			return
		}
		if len(sent) > 0 {
			_, _ = conn.Write(sent)
		}
	}
}

func noRecords(context.Context, string, string, string) (string, []*net.SRV, error) {
	return "", nil, nil
}

func TestWhereTheServerIsAskedFor(t *testing.T) {
	record := []*net.SRV{{Target: "host.example.net.", Port: 25570}, {Target: "other.example.net.", Port: 1}}
	for _, c := range []struct {
		address string
		records []*net.SRV
		failed  error
		lookup  string // the name looked up, or "" for none
		dialled string
		host    string
		port    uint16
	}{
		{address: "play.example.com", lookup: "play.example.com", dialled: "play.example.com:25565", host: "play.example.com", port: 25565},
		{address: "play.example.com", records: record, lookup: "play.example.com", dialled: "host.example.net:25570", host: "play.example.com", port: 25565},
		{address: "play.example.com", failed: errors.New("no such host"), lookup: "play.example.com", dialled: "play.example.com:25565", host: "play.example.com", port: 25565},
		{address: "play.example.com:25565", records: record, lookup: "play.example.com", dialled: "host.example.net:25570", host: "play.example.com", port: 25565},
		{address: "play.example.com:25566", records: record, dialled: "play.example.com:25566", host: "play.example.com", port: 25566},
		{address: "192.0.2.7", records: record, dialled: "192.0.2.7:25565", host: "192.0.2.7", port: 25565},
		{address: "[2001:db8::7]", records: record, dialled: "[2001:db8::7]:25565", host: "2001:db8::7", port: 25565},
		{address: "[2001:db8::7]:25566", records: record, dialled: "[2001:db8::7]:25566", host: "2001:db8::7", port: 25566},
	} {
		var lookup, dialled, host string
		var port uint16
		game := plays(t, func(conn net.Conn) {
			defer conn.Close()
			var err error
			if host, port, err = listpingtest.Read(conn); err != nil {
				t.Error(err)
				return
			}
			_, _ = conn.Write(listpingtest.Answer(`{"version":{"name":"1.21.11"}}`))
		})
		asker := Asker{
			Dial: func(ctx context.Context, network, address string) (net.Conn, error) {
				dialled = network + " " + address
				return game(ctx, network, address)
			},
			LookupSRV: func(_ context.Context, service, proto, name string) (string, []*net.SRV, error) {
				lookup = "_" + service + "._" + proto + "." + name
				return "", c.records, c.failed
			},
		}
		if _, err := asker.Ask(t.Context(), c.address); err != nil {
			t.Errorf("%s: %v", c.address, err)
			continue
		}
		want := ""
		if c.lookup != "" {
			want = "_minecraft._tcp." + c.lookup
		}
		if lookup != want || dialled != "tcp "+c.dialled || host != c.host || port != c.port {
			t.Errorf("%s: looked up %q, dialled %q and told %q port %d", c.address, lookup, dialled, host, port)
		}
	}
}

func ask(t *testing.T, answer string) (pack.Running, error) {
	t.Helper()
	asker := Asker{Dial: plays(t, answers(t, listpingtest.Answer(answer))), LookupSRV: noRecords}
	return asker.Ask(t.Context(), "play.example.com")
}

func TestWhatTheServerRuns(t *testing.T) {
	given := pack.Running{Minecraft: "1.21.11", FabricLoader: "0.18.4", Mods: []string{"AbC123", "dEf456"}}
	bare := pack.Running{Minecraft: "1.21.11"}
	const second = "mcs1:0.18.4:AbC123.dEf456"
	quoted := func(s string) string {
		b, err := json.Marshal(s)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	for _, c := range []struct {
		name, description string // the description is JSON, or "" for none
		want              pack.Running
	}{
		{"plain text", quoted("Ours\n" + second), given},
		{"a text object", `{"text":` + quoted("Ours\n"+second) + `}`, given},
		{"the second line in extra", `{"text":"Ours","extra":["\n",{"text":"mcs1:0.18.4:","extra":["AbC123."]},"dEf456"]}`, given},
		{"a list", `[{"text":"Ours\n"},` + quoted(second) + `]`, given},
		{"no description", "", bare},
		{"a number", "7", bare},
	} {
		answer := `{"version":{"name":"1.21.11"}}`
		if c.description != "" {
			answer = `{"version":{"name":"1.21.11"},"description":` + c.description + `}`
		}
		got, err := ask(t, answer)
		if err != nil || !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: got %+v and %v, want %+v", c.name, got, err, c.want)
		}
	}
}

func TestAServerThatGivesNoAnswer(t *testing.T) {
	refused := errors.New("connection refused")
	for _, c := range []struct {
		name string
		dial func(context.Context, string, string) (net.Conn, error)
		is   error
		says string
	}{
		{
			name: "nothing is reached",
			dial: func(context.Context, string, string) (net.Conn, error) { return nil, refused },
			is:   refused, says: "nothing can be reached at the game address",
		},
		{
			name: "closed with no data",
			dial: plays(t, answers(t, nil)),
			is:   io.EOF, says: "the connection ended before an answer came",
		},
		{
			name: "not a game",
			dial: plays(t, answers(t, []byte{1, 9})),
			is:   listping.ErrNotAGame,
		},
		{
			name: "a version that is no object",
			dial: plays(t, answers(t, listpingtest.Answer(`{"version":"secret"}`))),
			is:   listping.ErrNotAGame,
		},
		{
			name: "no Minecraft version",
			dial: plays(t, answers(t, listpingtest.Answer(`{"description":"secret"}`))),
			says: "Minecraft version that can't be read",
		},
	} {
		_, err := Asker{Dial: c.dial, LookupSRV: noRecords}.Ask(t.Context(), "play.example.com")
		switch {
		case err == nil:
			t.Errorf("%s: got no error", c.name)
		case c.is != nil && !errors.Is(err, c.is), !strings.Contains(err.Error(), c.says):
			t.Errorf("%s: got %v", c.name, err)
		case strings.Contains(err.Error(), "secret"):
			t.Errorf("%s: %v quotes what the server sent", c.name, err)
		}
	}
}

func TestAFrozenGameIsWaitedForUpToTheLimit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ours, frozen := net.Pipe() // nothing reads or writes the game's end
		defer frozen.Close()
		asker := Asker{
			Dial: func(context.Context, string, string) (net.Conn, error) { return ours, nil },
			// A network that drops the lookup.
			LookupSRV: func(ctx context.Context, _, _, _ string) (string, []*net.SRV, error) {
				<-ctx.Done()
				return "", nil, ctx.Err()
			},
		}
		start := time.Now()
		_, err := asker.Ask(context.Background(), "play.example.com")
		if waited := time.Since(start); !errors.Is(err, context.DeadlineExceeded) || waited != 4*time.Second {
			t.Errorf("got %v after %s, want that the time ran out after 4s", err, waited)
		}
	})
}

func TestADroppedLookupLeavesTimeToAskTheGame(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		asker := Asker{
			Dial: plays(t, answers(t, listpingtest.Answer(`{"version":{"name":"1.21.11"}}`))),
			LookupSRV: func(ctx context.Context, _, _, _ string) (string, []*net.SRV, error) {
				<-ctx.Done()
				return "", nil, ctx.Err()
			},
		}
		start := time.Now()
		_, err := asker.Ask(context.Background(), "play.example.com")
		if waited := time.Since(start); err != nil || waited != time.Second {
			t.Errorf("got %v after %s, want an answer after 1s", err, waited)
		}
	})
}
