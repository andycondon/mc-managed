//go:build slow

package main

import (
	"net"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/andycondon/mc-managed/internal/listping/listpingtest"
	"github.com/andycondon/mc-managed/internal/run"
)

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

// The game here is a listener that answers as a Minecraft server does, so that
// launch asks it as it asks the real one. Prism Launcher and Modrinth are the
// stand-ins of the other launch tests. launching sets the environment and the
// working folder, for an owner of its own, so this test isn't parallel.
func TestLaunchAsksTheGameOverTheNetwork(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { listener.Close() })
	go func() {
		conn, err := listener.Accept()
		if err != nil {
			return // the test is over
		}
		defer conn.Close()
		if _, _, err := listpingtest.Read(conn); err != nil {
			return
		}
		conn.Write(listpingtest.Answer(`{"version":{"name":"1.21.11"},"description":"Block\nmcs1:0.18.4:dhOld001"}`))
	}()

	o := launching(t)
	address := listener.Addr().String()
	o.edit(`"game-address": "play.example.com"`, `"game-address": "`+address+`"`)
	o.server.realAsk = realOutside(run.Exec{}).ask
	code, stdout, stderr := o.run("launch", "shaders")
	if code != 0 || !strings.HasSuffix(stderr, starting) || !strings.HasSuffix(stdout, started("shaders")) {
		t.Errorf("exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	want := joining("shaders")
	want.Args[len(want.Args)-1] = address
	if got := o.opened(); !reflect.DeepEqual(got, []run.Command{want}) {
		t.Errorf("opened %v, want %v", got, want)
	}
}
