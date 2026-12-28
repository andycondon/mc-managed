package packfiles_test

import (
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/andycondon/mc-managed/internal/packfiles"
)

// setFor is the file of a set with no items for that Minecraft version.
func setFor(minecraft string) string {
	return `{"format":1,"body":{"minecraft":"` + minecraft + `","pickedAgainst":{"fabricLoader":"0.17.2"}}}`
}

func write(t *testing.T, path, data string) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// sent is a file as it arrives, outside the folder of packs.
func sent(t *testing.T, name, data string) string {
	t.Helper()
	return write(t, filepath.Join(t.TempDir(), name), data)
}

// tree is every file under a folder with its bytes.
func tree(t *testing.T, folder string) map[string]string {
	t.Helper()
	found := map[string]string{}
	err := filepath.WalkDir(folder, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		data, err := os.ReadFile(path)
		found[strings.TrimPrefix(path, folder+"/")] = string(data)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return found
}

func TestAnAddedSetStaysWhenTheSentFileIsGone(t *testing.T) {
	folder := packfiles.Folder(filepath.Join(t.TempDir(), "packs"))
	file := sent(t, "set.json", setFor("1.21.11"))
	if _, _, err := folder.Add("light", file); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	if set, err := folder.Set("light", "1.21.11"); err != nil || set.Minecraft != "1.21.11" {
		t.Errorf("got %+v, %v, want the set for 1.21.11", set, err)
	}
}

func TestAFileThatCannotBeUsedChangesNoSet(t *testing.T) {
	for name, test := range map[string]struct {
		file func(t *testing.T) string
		want string
	}{
		"a file that isn't there": {
			func(t *testing.T) string { return filepath.Join(t.TempDir(), "gone.json") },
			"no such file",
		},
		"a file that breaks a rule of the format": {
			func(t *testing.T) string {
				return sent(t, "set.json", strings.Replace(setFor("1.21.11"), "0.17.2", "", 1))
			},
			"which Fabric loader",
		},
		"a version that is a path": {
			func(t *testing.T) string { return sent(t, "set.json", setFor("../1.21.11")) },
			"which Minecraft version",
		},
	} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			folder := packfiles.Folder(filepath.Join(root, "packs"))
			if _, _, err := folder.Add("light", sent(t, "set.json", setFor("1.21.11"))); err != nil {
				t.Fatal(err)
			}
			before := tree(t, root)
			file := test.file(t)
			_, _, err := folder.Add("light", file)
			if err == nil || !strings.Contains(err.Error(), test.want) || !strings.Contains(err.Error(), file) {
				t.Errorf("got %v, want an error naming %s that says %q", err, file, test.want)
			}
			if after := tree(t, root); !maps.Equal(after, before) {
				t.Errorf("got the files %q, want them as they were: %q", after, before)
			}
		})
	}
}

func TestASentFileIsKeptAsSentUnderTheVersionInIt(t *testing.T) {
	root := t.TempDir()
	folder := packfiles.Folder(root)
	other := write(t, filepath.Join(root, "light", "1.21.10.json"), "another version's, even broken")
	data := setFor("1.21.11") + "\n\n"
	for _, want := range []bool{false, true} {
		set, replaced, err := folder.Add("light", sent(t, "1.21.11 (2).json", data))
		if err != nil || replaced != want || set.Minecraft != "1.21.11" {
			t.Fatalf("got %+v, %v, %v, want the set for 1.21.11 and replaced %v", set, replaced, err, want)
		}
	}
	want := map[string]string{"light/1.21.11.json": data, "light/1.21.10.json": "another version's, even broken"}
	if got := tree(t, root); !maps.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
	// A broken file is replaced too.
	if _, replaced, err := folder.Add("light", sent(t, "a.json", setFor("1.21.10"))); err != nil || !replaced {
		t.Errorf("got %v, %v, want %s replaced", replaced, err, other)
	}
}

func TestABadNameWritesNothing(t *testing.T) {
	root := t.TempDir()
	folder := packfiles.Folder(filepath.Join(root, "packs"))
	file := sent(t, "set.json", setFor("1.21.11"))
	for _, name := range []string{"", "..", ".", "a/b", "-light", ".light", " light", "light\n"} {
		if _, _, err := folder.Add(name, file); err == nil || !strings.Contains(err.Error(), "isn't a pack's name") {
			t.Errorf("%q: got %v, want it refused as a name", name, err)
		}
	}
	if entries, err := os.ReadDir(root); err != nil || len(entries) != 0 {
		t.Errorf("got %v, %v, want nothing written", entries, err)
	}
}

func TestANameThatDiffersOnlyInCapitalsIsRefused(t *testing.T) {
	root := t.TempDir()
	folder := packfiles.Folder(root)
	if _, _, err := folder.Add("Light", sent(t, "set.json", setFor("1.21.11"))); err != nil {
		t.Fatal(err)
	}
	before := tree(t, root)
	_, _, err := folder.Add("light", sent(t, "set.json", setFor("1.21.10")))
	if err == nil || !strings.Contains(err.Error(), `already a pack called "Light"`) {
		t.Errorf("got %v, want the pack Light named", err)
	}
	if after := tree(t, root); !maps.Equal(after, before) {
		t.Errorf("got %q, want %q", after, before)
	}
}

func TestAVersionThatDiffersOnlyInCapitalsIsRefused(t *testing.T) {
	root := t.TempDir()
	folder := packfiles.Folder(root)
	if _, _, err := folder.Add("light", sent(t, "set.json", setFor("1.21.11-RC1"))); err != nil {
		t.Fatal(err)
	}
	before := tree(t, root)
	_, _, err := folder.Add("light", sent(t, "set.json", setFor("1.21.11-rc1")))
	there := filepath.Join(root, "light", "1.21.11-RC1.json")
	if err == nil || !strings.Contains(err.Error(), there) || !strings.Contains(err.Error(), "1.21.11-rc1") {
		t.Errorf("got %v, want an error naming %s and 1.21.11-rc1", err, there)
	}
	if after := tree(t, root); !maps.Equal(after, before) {
		t.Errorf("got %q, want %q", after, before)
	}
}

func TestASetThatCannotBeUsedIsNamedAsOnThisMac(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, "light", "1.21.11.json"), setFor("1.21.10"))
	for _, minecraft := range []string{"1.21.11", "1.21.9"} {
		_, err := packfiles.Folder(root).Set("light", minecraft)
		if err == nil || !strings.Contains(err.Error(), "the set of light for Minecraft "+minecraft+" on this Mac") {
			t.Errorf("%s: got %v, want the pack, the version and this Mac named", minecraft, err)
		}
	}
}

func TestPacksCountsOnlyTheSetsThatShow(t *testing.T) {
	root := t.TempDir()
	for _, file := range []string{
		"light/1.21.10.json", "light/1.21.11.json", "light/.DS_Store", "light/._1.21.11.json", "light/notes.txt",
		"light/old.json/1.21.json", ".hidden/1.21.11.json", "empty/.DS_Store", "stray.json",
	} {
		write(t, filepath.Join(root, file), "")
	}
	elsewhere := t.TempDir()
	write(t, filepath.Join(elsewhere, "1.21.9.json"), "")
	for link, target := range map[string]string{
		"linked":             elsewhere,
		"light/1.21.8.json":  filepath.Join(elsewhere, "1.21.9.json"),
		"light/1.21.7.json":  filepath.Join(elsewhere, "gone.json"),
		"leads-to-no-folder": filepath.Join(elsewhere, "gone"),
	} {
		if err := os.Symlink(target, filepath.Join(root, link)); err != nil {
			t.Fatal(err)
		}
	}
	got, err := packfiles.Folder(root).Packs()
	if err != nil {
		t.Fatal(err)
	}
	for _, versions := range got {
		slices.Sort(versions)
	}
	if len(got) != 2 || !slices.Equal(got["light"], []string{"1.21.10", "1.21.11", "1.21.8"}) || !slices.Equal(got["linked"], []string{"1.21.9"}) {
		t.Errorf("got %v", got)
	}
}

func TestNoFolderIsNoPacksAndAFolderThatCannotBeReadIsAnError(t *testing.T) {
	root := t.TempDir()
	if got, err := packfiles.Folder(filepath.Join(root, "packs")).Packs(); err != nil || len(got) != 0 {
		t.Errorf("got %v, %v, want no packs", got, err)
	}
	// A file where the folder is can't be read as one, whoever runs the test.
	file := write(t, filepath.Join(root, "file"), "")
	if got, err := packfiles.Folder(file).Packs(); err == nil {
		t.Errorf("got %v, want an error", got)
	}
}

func TestAFileToTryIsReadWhateverItsNameAndAddsNothing(t *testing.T) {
	file := sent(t, "from the pull request", setFor("1.21.11"))
	set, err := packfiles.Read("light", file)
	if err != nil || set.Minecraft != "1.21.11" {
		t.Errorf("set %+v, error %v, want the set for 1.21.11", set, err)
	}
	if got := tree(t, filepath.Dir(file)); !maps.Equal(got, map[string]string{"from the pull request": setFor("1.21.11")}) {
		t.Errorf("the folder of the file now has %v", got)
	}
}

func TestAFileThatCannotBeTriedIsNamedWithWhy(t *testing.T) {
	bad := sent(t, "bad.json", `{"format":1,"body":{"minecraft":"1.21.11"}}`)
	gone := filepath.Join(t.TempDir(), "gone.json")
	for _, tc := range []struct{ name, pack, file, says string }{
		{"there is no such file", "light", gone, gone + " can't be tried, so nothing was changed: "},
		{"the file breaks a rule of the format", "light", bad, bad + " can't be tried, so nothing was changed: "},
		{"the name has a /", "a/b", bad, `"a/b" isn't a pack's name: use a name with no / in it`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := packfiles.Read(tc.pack, tc.file)
			if err == nil || !strings.HasPrefix(err.Error(), tc.says) || strings.HasSuffix(err.Error(), ": ") {
				t.Errorf("error %v, want one that starts %q and says why", err, tc.says)
			}
		})
	}
}
