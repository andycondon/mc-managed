package prism_test

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/andycondon/mc-managed/internal/mcsctl/prism"
	"github.com/andycondon/mc-managed/internal/run"
)

// fakeMac keeps the commands it is given. It answers open with openExit and
// openErr, and ps with each of looks in turn, the last one from then on.
type fakeMac struct {
	ran      []run.Command
	openExit int
	openErr  error
	looks    [][]string // the lines of each answer to ps
	psErr    error      // ps fails with it once looks has run out
	onPS     func()     // runs before each answer to ps
	asked    int        // how often ps has run
}

func (f *fakeMac) Run(_ context.Context, c run.Command) (run.Result, error) {
	f.ran = append(f.ran, c)
	if c.Name == "open" {
		return run.Result{ExitCode: f.openExit}, f.openErr
	}
	if f.onPS != nil {
		f.onPS()
	}
	f.asked++
	if f.asked > len(f.looks) && f.psErr != nil {
		return run.Result{}, f.psErr
	}
	var lines []string
	if len(f.looks) > 0 {
		lines = f.looks[min(f.asked, len(f.looks))-1]
	}
	return run.Result{Stdout: []byte(strings.Join(lines, "\n") + "\n")}, nil
}

const (
	address     = "play.example.com:25566"
	notStarted  = "the game didn't start: look at Prism Launcher's window for why"
	prismClosed = "the game didn't start, and Prism Launcher has closed: open it and look at its window for why"
)

var shaders = prism.Instance{Folder: instances + "/mcsctl-shaders"}

// start starts shaders on mac, with a limit that no passing test reaches.
func start(ctx context.Context, mac *fakeMac, limit time.Duration) error {
	l := prism.Launcher{Runner: mac, Pause: time.Millisecond, StartLimit: limit}
	return l.Start(ctx, shaders, address)
}

func TestStartOpensPrismWithTheInstanceAndServer(t *testing.T) {
	mac := &fakeMac{looks: [][]string{{gameOfPack}}}
	if err := start(t.Context(), mac, time.Hour); err != nil {
		t.Fatal(err)
	}
	want := run.Command{Name: "open", Args: []string{"-n", "-b", "org.prismlauncher.PrismLauncher", "--args", "--launch", "mcsctl-shaders", "--server", address}}
	if len(mac.ran) == 0 || !reflect.DeepEqual(mac.ran[0], want) {
		t.Errorf("ran %v, want first %v", mac.ran, want)
	}
}

func TestStartWithNoAddressJoinsNoServer(t *testing.T) {
	mac := &fakeMac{looks: [][]string{{gameOfPack}}}
	l := prism.Launcher{Runner: mac, Pause: time.Millisecond, StartLimit: time.Hour}
	if err := l.Start(t.Context(), shaders, ""); err != nil {
		t.Fatal(err)
	}
	want := run.Command{Name: "open", Args: []string{"-n", "-b", "org.prismlauncher.PrismLauncher", "--args", "--launch", "mcsctl-shaders"}}
	if len(mac.ran) == 0 || !reflect.DeepEqual(mac.ran[0], want) {
		t.Errorf("ran %v, want first %v", mac.ran, want)
	}
}

func TestStartWaitsForTheGame(t *testing.T) {
	for name, looks := range map[string][][]string{
		// Each look asks ps twice: for Prism, then for the game.
		"seen on a later look":          {{unrelated}, {unrelated}, {prismOpen}, {prismOpen}, {prismOpen}, {prismOpen, gameOfPack}},
		"running after Prism closed":    {{prismOpen}, {prismOpen}, {unrelated}, {gameOfPack}},
		"Prism not yet seen to be open": {{unrelated}, {unrelated}, {unrelated}, {unrelated}, {unrelated}, {gameOfPack}},
	} {
		t.Run(name, func(t *testing.T) {
			mac := &fakeMac{looks: looks}
			if err := start(t.Context(), mac, time.Hour); err != nil {
				t.Fatal(err)
			}
			if mac.asked != len(looks) {
				t.Errorf("ps ran %d times, want %d", mac.asked, len(looks))
			}
		})
	}
}

func TestStartSaysWhenNoGameStarts(t *testing.T) {
	other := "/usr/bin/java -Djava.library.path=" + instances + "/mcsctl-light/natives"
	for name, c := range map[string]struct {
		looks [][]string
		limit time.Duration
		says  string
	}{
		"the limit passes":        {[][]string{{prismOpen}}, 20 * time.Millisecond, notStarted},
		"another instance's game": {[][]string{{prismOpen, other}}, 20 * time.Millisecond, notStarted},
		"Prism closes":            {[][]string{{prismOpen}, {prismOpen}, {unrelated}}, time.Hour, prismClosed},
	} {
		t.Run(name, func(t *testing.T) {
			err := start(t.Context(), &fakeMac{looks: c.looks}, c.limit)
			if err == nil || err.Error() != c.says {
				t.Errorf("error is %v, want %q", err, c.says)
			}
		})
	}
}

func TestStartStopsAtTheCallersDeadline(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	err := start(ctx, &fakeMac{}, time.Hour)
	if err == nil || err.Error() != notStarted {
		t.Errorf("error is %v, want %q", err, notStarted)
	}
}

func TestStartStopsWhenCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	err := start(ctx, &fakeMac{onPS: cancel}, time.Hour)
	if !errors.Is(err, context.Canceled) {
		t.Errorf("error is %v, want context.Canceled", err)
	}
}

func TestStartSaysWhenPrismCantBeOpened(t *testing.T) {
	gone := errors.New("open can't be run: not found")
	for name, c := range map[string]struct {
		mac  *fakeMac
		says string
	}{
		"open can't be run": {&fakeMac{openErr: gone}, gone.Error()},
		"open fails":        {&fakeMac{openExit: 1}, "open failed with exit code 1"},
	} {
		t.Run(name, func(t *testing.T) {
			err := start(t.Context(), c.mac, time.Hour)
			want := "Prism Launcher can't be opened, so install it and launch again: " + c.says
			if err == nil || err.Error() != want {
				t.Errorf("error is %v, want %q", err, want)
			}
			if c.mac.asked != 0 {
				t.Errorf("ps ran %d times, want none", c.mac.asked)
			}
		})
	}
}

func TestStartSaysWhenPSFails(t *testing.T) {
	gone := errors.New("ps can't be run: not found")
	// It fails on the first look for Prism, and then on the first look for the game.
	for _, looks := range [][][]string{nil, {{prismOpen}}} {
		err := start(t.Context(), &fakeMac{looks: looks, psErr: gone}, time.Hour)
		if !errors.Is(err, gone) {
			t.Errorf("after %d answers, error is %v, want %v", len(looks), err, gone)
		}
	}
}
