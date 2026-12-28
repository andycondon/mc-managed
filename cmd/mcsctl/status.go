package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"slices"
	"text/tabwriter"
	"time"

	"github.com/andycondon/mc-managed/internal/cli"
	"github.com/andycondon/mc-managed/internal/mcsctl/config"
	"github.com/andycondon/mc-managed/internal/mcsctl/files"
	"github.com/andycondon/mc-managed/internal/mcsctl/report"
	"github.com/andycondon/mc-managed/internal/mcsctl/updatefirst"
	"github.com/andycondon/mc-managed/internal/wire"
)

// statusCommand tells of the update that brought the running version, when watch made
// it, and shows the report. It fails when anything needs attention, or
// when the host or the infra repo gave no answer, so a script can tell by the exit code.
func statusCommand(out outside) *cli.Command {
	return &cli.Command{
		Name: "status", Summary: "show how the server is, and what needs attention",
		Setup: needsOwner(out.places, func(*flag.FlagSet) configuredAction {
			return func(env *cli.Env, _ []string, c config.Config, places files.Places) error {
				printLastUpdate(env, out, places.LastUpdate)
				r, err := fetchReport(context.Background(), env, out, c, places)
				if err != nil {
					return err
				}
				if err := printReport(env.Stdout, c.DisplayName, r, out.zone); err != nil {
					return err
				}
				if r.Err != nil || r.HeldErr != nil || len(r.Warnings()) > 0 {
					return cli.ErrFailed
				}
				return nil
			}
		}),
	}
}

// printLastUpdate writes the update in the record at path, when it brought the version
// that is running. An older record says nothing, as after `mcsctl update`. It is no
// warning, and neither it nor a record that can't be read changes the exit code.
func printLastUpdate(env *cli.Env, out outside, path string) {
	update, err := readLastUpdate(path)
	if err != nil {
		env.Warnf("the last update, in %s, can't be read, and deleting that file stops this warning: %v", path, err)
		return
	}
	if update == nil {
		return
	}
	told := updatefirst.Update(*update)
	if running, err := out.self(); err == nil && told.Brought(running) {
		fmt.Fprintln(env.Stdout, told.Line(func(t time.Time) string { return when(t, out.zone) }))
	}
}

// printReport writes the report for a person. name is what to call the host, and
// times are shown in zone.
func printReport(w io.Writer, name string, r report.Report, zone *time.Location) error {
	fmt.Fprint(w, noNewReport(name, r))
	if r.HeldErr != nil {
		fmt.Fprintf(w, "mcsctl can't tell whether the game is held: %v\n", r.HeldErr)
	}
	switch {
	case r.Guard == nil:
		fmt.Fprintln(w, "There is no earlier report to show.")
	case r.New:
		fmt.Fprintf(w, "How %s is, at %s:\n", name, when(r.Guard.At, zone))
	default:
		fmt.Fprintf(w, "The last report is from %s:\n", when(r.Guard.At, zone))
	}
	if r.Guard != nil {
		if err := printStatus(w, *r.Guard, zone); err != nil {
			return err
		}
	}
	if warnings := r.Warnings(); len(warnings) > 0 {
		fmt.Fprintln(w)
		printWarnings(w, r, warnings)
	}
	return nil
}

// printAttention is what a command shows of the report before it acts: why there is
// no new one, and what needs attention. It writes nothing when all is well.
func printAttention(w io.Writer, name string, r report.Report, zone *time.Location) {
	fmt.Fprint(w, noNewReport(name, r))
	warnings := r.Warnings()
	if len(warnings) == 0 {
		return
	}
	// Whether the game is held comes from the infra repo, so that is never as old.
	fromGuard := func(w wire.Warning) bool { return w.ID != report.Held }
	if r.Guard != nil && !r.New && slices.ContainsFunc(warnings, fromGuard) {
		fmt.Fprintf(w, "The last report is from %s.\n", when(r.Guard.At, zone))
	}
	printWarnings(w, r, warnings)
	fmt.Fprintln(w)
}

func printWarnings(w io.Writer, r report.Report, warnings []wire.Warning) {
	fmt.Fprintln(w, "Needs attention:")
	for _, warning := range warnings {
		fmt.Fprintf(w, "  - %s\n", warning.Text)
		if advice := r.Advice(warning); advice != "" {
			fmt.Fprintf(w, "    %s.\n", advice)
		}
	}
}

// noNewReport is the line that says why there is no new report from the host called
// name, or "" when there is one.
func noNewReport(name string, r report.Report) string {
	switch {
	case r.Job != "":
		return fmt.Sprintf("The %s job is running on %s, so there is no new report until it ends.\n", r.Job, name)
	case errors.Is(r.Err, report.ErrUnreached):
		return fmt.Sprintf("mcsctl can't reach %s: %v\n", name, r.Err)
	case r.Err != nil:
		return fmt.Sprintf("There is no new report from %s: %v\n", name, r.Err)
	}
	return ""
}

func printStatus(w io.Writer, s wire.Status, zone *time.Location) error {
	version := "unknown"
	if s.World.Version != nil {
		version = "Minecraft " + s.World.Version.Name
	}
	backup := "none"
	if len(s.Snapshots) > 0 {
		var newest time.Time
		for _, snapshot := range s.Snapshots {
			if snapshot.Time.After(newest) {
				newest = snapshot.Time
			}
		}
		backup = when(newest, zone)
	}
	offsite := "none"
	if s.OffsiteCopy != nil {
		offsite = when(s.OffsiteCopy.At, zone)
	}
	tw := tabwriter.NewWriter(w, 0, 0, 3, ' ', 0)
	fmt.Fprintf(tw, "  game\t%s\n", gameWords(s.Game))
	fmt.Fprintf(tw, "  world\t%s\n", version)
	fmt.Fprintf(tw, "  last backup\t%s\n", backup)
	fmt.Fprintf(tw, "  last offsite copy\t%s\n", offsite)
	fmt.Fprintf(tw, "  free disk\t%.1f GB\n", float64(s.FreeDisk)/1e9)
	return tw.Flush()
}

func gameWords(g wire.GameState) string {
	if g == wire.GameSilent { //nolint:forbidigo // until the words for the game's state move to the domain
		return "not answering"
	}
	return string(g)
}

func when(t time.Time, zone *time.Location) string {
	return t.In(zone).Format("Jan 2, 2006 15:04")
}
