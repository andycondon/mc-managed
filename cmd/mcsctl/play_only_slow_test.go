//go:build slow

package main

import (
	"context"
	"io/fs"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/andycondon/mc-managed/internal/listping/listpingtest"
	"github.com/andycondon/mc-managed/internal/mcsctl/pack"
	"github.com/andycondon/mc-managed/internal/mcsctl/prism"
	"github.com/andycondon/mc-managed/internal/slowtest"
)

// The built program runs with a PATH that holds only stand-ins for launchctl, ps
// and open, so it can find no git, and can't reach the real launchctl.
func TestAMacWithNoGitIsSetUpAndPlays(t *testing.T) {
	// The program is built before HOME changes, which go goes by.
	program := filepath.Join(t.TempDir(), "mcsctl")
	if out, err := slowtest.Run(t, ".", "go", "build", "-o", program, "."); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}
	home, bin, state := t.TempDir(), t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", "")
	settings, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	prismFolder := filepath.Join(settings, "PrismLauncher")
	if err := os.MkdirAll(prismFolder, 0o700); err != nil {
		t.Fatal(err)
	}

	// The stand-ins use only what the shell has built in. playing names the instance
	// whose game is running, and is there only while one is.
	opened, playing := filepath.Join(state, "opened"), filepath.Join(state, "playing")
	for name, script := range map[string]string{
		"launchctl": "exit 0\n",
		"open": "printf '%s\\n' \"$*\" >> '" + opened + "'\n" +
			"while [ $# -gt 0 ] && [ \"$1\" != --launch ]; do shift; done\n" +
			"printf '%s\\n' \"$2\" > '" + playing + "'\n",
		"ps": "if [ -f '" + playing + "' ]; then\n" +
			"read -r instance < '" + playing + "'\n" +
			"printf '%s\\n' \"/usr/bin/java -Djava.library.path=" + filepath.Join(prismFolder, "instances") + "/$instance/natives \"\n" +
			"fi\n",
	} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\n"+script), 0o700); err != nil {
			t.Fatal(err)
		}
	}

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { listener.Close() })
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return // the test is over
			}
			go func() {
				defer conn.Close()
				if _, _, err := listpingtest.Read(conn); err != nil {
					return
				}
				conn.Write(listpingtest.Answer(`{"version":{"name":"1.21.11"},"description":"Block\nmcs1:0.18.4:"}`))
			}()
		}
	}()
	address := listener.Addr().String()

	// setFile picks against a Fabric version that isn't the server's.
	file := filepath.Join(t.TempDir(), "1.21.11.json")
	write(t, file, setFile(t, pack.Set{Minecraft: "1.21.11"}))

	mcsctl := func(args ...string) string {
		t.Helper()
		ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
		defer cancel()
		cmd := exec.CommandContext(ctx, program, args...)
		cmd.Env = []string{"HOME=" + home, "PATH=" + bin}
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("mcsctl %s: %v\n%s", strings.Join(args, " "), err, out)
		}
		return string(out)
	}

	mcsctl("install", "--play-only", "--pack", "light", "--game-address", address)
	shown := mcsctl("config")
	for _, line := range []string{"\ninfra-clone        (not set)\n", "\ncompose-file       (not set)\n", "\nplay-only          true\n"} {
		if !strings.Contains(shown, line) {
			t.Errorf("config:\n%s\nwant the line %q", shown, line)
		}
	}
	mcsctl("add-set", "light", file)

	mcsctl("launch")
	// The player quits.
	if err := os.Remove(playing); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	mcsctl("launch", "light", "--try", file)

	calls, err := fs.ReadFile(os.DirFS(state), "opened")
	if err != nil {
		t.Fatal(err)
	}
	start := "-n -b org.prismlauncher.PrismLauncher --args --launch "
	want := start + "mcsctl-light --server " + address + "\n" + start + "try-mcsctl-light --server " + address + "\n"
	if string(calls) != want {
		t.Errorf("opened:\n%s\nwant:\n%s", calls, want)
	}
	launcher := prism.Launcher{Folder: prismFolder}
	for name, instance := range map[string]func(string) (prism.Instance, error){
		"mcsctl-light": launcher.Instance, "try-mcsctl-light": launcher.TryInstance,
	} {
		i, err := instance("light")
		if err != nil {
			t.Fatal(err)
		}
		game, err := i.Game()
		if err != nil || game.Minecraft != "1.21.11" || game.FabricLoader != "0.18.4" {
			t.Errorf("%s plays %+v, %v, want Minecraft 1.21.11 and Fabric 0.18.4", name, game, err)
		}
	}
}
