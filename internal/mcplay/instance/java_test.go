package instance_test

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/andycondon/mc-managed/internal/mcplay/prism"
)

const (
	kept   = "OverrideJavaLocation=true\n"
	turned = "OverrideJavaLocation=false\n"
)

// prismsJava is what Prism writes in an instance.cfg once it has chosen a Java.
func (m *mac) prismsJava() string {
	return "AutomaticJava=true\nJavaPath=" + filepath.Join(m.launcher.Folder, "java", "java-runtime-delta", "bin", "java") + "\n" + kept
}

// javaSet writes those lines on Java in the instance's instance.cfg.
func javaSet(t *testing.T, inst prism.Instance, lines string) {
	t.Helper()
	setInCfg(t, inst, "[General]\n", "[General]\n"+lines)
}

// checkJava checks that the instance's instance.cfg has those lines on Java.
func checkJava(t *testing.T, inst prism.Instance, want string) {
	t.Helper()
	if cfg := files(t, inst.Folder)["instance.cfg"]; !strings.Contains(cfg, want) {
		t.Errorf("instance.cfg has no\n%s\nin\n%s", want, cfg)
	}
}

func TestPrismChoosesTheJavaAgainOnAnotherMinecraft(t *testing.T) {
	m, want, inst := launched(t)
	javaSet(t, inst, m.prismsJava())
	m.again(want)
	checkJava(t, inst, m.prismsJava())

	m.again(m.newer("26.5"))
	checkJava(t, inst, strings.Replace(m.prismsJava(), kept, turned, 1))

	// Prism has chosen again, and keeps that one from here on.
	setInCfg(t, inst, turned, kept)
	m.again(m.newer("26.5"))
	checkJava(t, inst, m.prismsJava())
}

func TestATryOnAnotherMinecraftHasPrismChooseTheJavaOfTheCopy(t *testing.T) {
	m, _, everyday := launched(t)
	javaSet(t, everyday, m.prismsJava())
	inst := m.tried(m.newer("26.5"))
	checkJava(t, inst, strings.Replace(m.prismsJava(), kept, turned, 1))
	checkJava(t, everyday, m.prismsJava())
}

func TestAJavaThatThePlayerSetStaysOnAnotherMinecraft(t *testing.T) {
	m, _, inst := launched(t)
	const own = "AutomaticJava=false\nJavaPath=/made up/bin/java\n" + kept
	javaSet(t, inst, own)
	m.again(m.newer("26.5"))
	checkJava(t, inst, own)
}

// An mcplay from before the record had the Minecraft version moved the instance, and
// left the Java that the older version needed.
func TestAnInstanceMovedByAnOlderMcplayHasItsJavaChosenAgainOnce(t *testing.T) {
	m, want, inst := launched(t)
	javaSet(t, inst, m.prismsJava())
	record := files(t, inst.Folder)["mcplay.json"]
	older := strings.Replace(record, ",\n    \"minecraft\": \""+want.Minecraft+"\"", "", 1)
	if older == record {
		t.Fatalf("the record has no Minecraft version:\n%s", record)
	}
	write(t, inst.Folder, "mcplay.json", older)

	m.again(want)
	checkJava(t, inst, strings.Replace(m.prismsJava(), kept, turned, 1))
	setInCfg(t, inst, turned, kept)
	m.again(want)
	checkJava(t, inst, m.prismsJava())
}

// Prism would write the older Java back as it closes.
func TestTheJavaIsChosenAgainOnlyOncePrismIsClosed(t *testing.T) {
	m, want, inst := launched(t)
	javaSet(t, inst, m.prismsJava())
	want.Minecraft = "26.5"
	m.ps = []string{prismOpen, prismOpen, prismOpen, ""}
	m.again(want)
	if !slices.Contains(m.said, quitPrism) {
		t.Errorf("said %q, want it to ask for Prism to be quit", m.said)
	}
	checkJava(t, inst, strings.Replace(m.prismsJava(), kept, turned, 1))
}
