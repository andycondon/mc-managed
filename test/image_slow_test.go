//go:build slow

package test

import (
	"archive/tar"
	"context"
	"errors"
	"io"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"
)

// buildImage builds the mcs-guard image under a name of the test's own, and
// removes it when the test ends.
func buildImage(t *testing.T) string {
	t.Helper()
	image := "mcs-guard-test:" + time.Now().UTC().Format("20060102-150405.000000000")
	output(t, "make", "image", "IMAGE="+image, "VERSION=1.2.3")
	t.Cleanup(func() { remove(t, "image", "rm", image) })
	return image
}

// remove runs a docker command that tidies up. The test's own context has
// ended by then, so it has its own limit.
func remove(t *testing.T, args ...string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if out, err := exec.CommandContext(ctx, "docker", args...).CombinedOutput(); err != nil {
		t.Errorf("docker %s: %v\n%s", strings.Join(args, " "), err, out)
	}
}

// files lists the files in an image, leaving out the folders and what Docker
// itself puts in every container.
func files(t *testing.T, image string) []string {
	t.Helper()
	container := strings.TrimSpace(output(t, "docker", "create", "--platform", "linux/amd64", image))
	t.Cleanup(func() { remove(t, "rm", container) })
	archive := tar.NewReader(strings.NewReader(output(t, "docker", "export", container)))
	docker := []string{".dockerenv", "dev/console", "etc/hostname", "etc/hosts", "etc/mtab", "etc/resolv.conf"}
	var names []string
	for {
		header, err := archive.Next()
		if errors.Is(err, io.EOF) {
			slices.Sort(names)
			return names
		}
		if err != nil {
			t.Fatal(err)
		}
		if header.Typeflag != tar.TypeDir && !slices.Contains(docker, header.Name) {
			names = append(names, header.Name)
		}
	}
}

func TestTheImageHoldsOnlyMcsGuardAndResticWithItsLicence(t *testing.T) {
	t.Parallel()
	image := buildImage(t)
	if got, want := output(t, "docker", "image", "inspect", "--format", "{{.Os}}/{{.Architecture}}", image), "linux/amd64\n"; got != want {
		t.Errorf("the image is for %q, want %q", got, want)
	}
	if got, want := files(t, image), []string{"licenses/restic", "usr/local/bin/mcs-guard", "usr/local/bin/restic"}; !slices.Equal(got, want) {
		t.Errorf("the image holds %v, want only %v", got, want)
	}
	run := []string{"run", "--rm", "--platform", "linux/amd64"}
	if got, want := output(t, "docker", append(run, image, "--version")...), "mcs-guard 1.2.3\n"; got != want {
		t.Errorf("the image runs %q, want %q", got, want)
	}
	if got, want := output(t, "docker", append(run, "--entrypoint", "restic", image, "version")...), "restic "+pinnedRestic(t)+" "; !strings.HasPrefix(got, want) {
		t.Errorf("the image's restic says %q, want %q", got, want)
	}
}
