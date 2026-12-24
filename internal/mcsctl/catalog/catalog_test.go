package catalog_test

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/andycondon/mc-managed/internal/mcsctl/catalog"
	"github.com/andycondon/mc-managed/internal/mcsctl/release"
	"github.com/andycondon/mc-managed/internal/mcsctl/release/releasetest"
)

// web stands in for every site. It answers an address, without its query, with
// what is there, and keeps how much it sent of each.
type web struct {
	pages map[string]string
	whole bool     // whether it sends a whole page when asked for a part
	asked []string // each address in full
	sent  map[string]int
}

func (w *web) RoundTrip(r *http.Request) (*http.Response, error) {
	if _, ok := r.Context().Deadline(); !ok {
		return nil, errors.New("asked without a time limit")
	}
	address := r.URL.Scheme + "://" + r.URL.Host + r.URL.Path
	w.asked = append(w.asked, r.URL.String())
	answer := &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Request: r}
	page, ok := w.pages[address]
	switch {
	case !ok && strings.HasPrefix(address, loaders):
		answer.StatusCode = http.StatusBadRequest // as Fabric does, for a version it has no loader for
	case !ok:
		answer.StatusCode = http.StatusNotFound
	case r.Header.Get("Range") != "" && !w.whole:
		var from, to int
		if _, err := fmt.Sscanf(r.Header.Get("Range"), "bytes=%d-%d", &from, &to); err != nil {
			return nil, err
		}
		page, answer.StatusCode = page[from:to+1], http.StatusPartialContent
	}
	answer.Status = fmt.Sprint(answer.StatusCode)
	answer.Body = io.NopCloser(strings.NewReader(page))
	w.sent[address] += len(page)
	return answer, nil
}

func text(t *testing.T, value any) string {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

type object = map[string]any

const (
	serverFile = "https://piston-data.mojang.com/v1/objects/abc/server.jar"
	loaders    = "https://meta.fabricmc.net/v2/versions/loader/"
)

// jar is a server file with that version record, and a large part besides.
func jar(t *testing.T, record string) string {
	t.Helper()
	var file bytes.Buffer
	z := zip.NewWriter(&file)
	for name, data := range map[string]string{"version.json": record, "META-INF/versions/big.jar": strings.Repeat("x", 4<<20)} {
		part, err := z.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Store})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(part, data); err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return file.String()
}

// known is a web whose sites know what releasetest.Known does, each in the shape
// it really answers in, with older and unstable versions besides.
func known(t *testing.T) *web {
	t.Helper()
	is := releasetest.Known()
	server := jar(t, text(t, object{"id": is.Minecraft.Name, "world_version": is.Minecraft.DataVersion, "stable": true}))
	day := func(n int) string {
		return time.Date(2026, 12, n, 2, 20, 5, 739739000, time.UTC).Format(time.RFC3339Nano)
	}
	_, tag, _ := strings.Cut(is.Newest.Tag, ":")
	other := "sha256:" + strings.Repeat("9", 64)
	w := &web{sent: map[string]int{}, pages: map[string]string{
		"https://launchermeta.mojang.com/mc/game/version_manifest_v2.json": text(t, object{"versions": []object{
			{"id": "26.5-snapshot-1", "type": "snapshot", "url": "https://piston-meta.mojang.com/s.json"},
			{"id": is.Minecraft.Name, "type": "release", "url": "https://piston-meta.mojang.com/v.json"},
		}}),
		"https://piston-meta.mojang.com/v.json": text(t, object{
			"javaVersion": object{"majorVersion": is.Java},
			"downloads":   object{"server": object{"url": serverFile, "size": len(server), "sha1": "abc"}},
		}),
		serverFile: server,
		"https://hub.docker.com/v2/repositories/itzg/minecraft-server/tags": text(t, object{"results": []object{
			{"name": "stable-java25", "digest": other},
			{"name": "2026.12.1-java25-alpine", "digest": other},
			{"name": "2026.9.10-java25", "digest": other}, // rebuilt since
			{"name": tag, "digest": is.Newest.Digest},
			{"name": "2026.12.0-java25", "digest": other},
			{"name": "2027.1.0-java251", "digest": other},
		}}),
		loaders + is.Minecraft.Name: text(t, []object{
			{"loader": object{"version": "0.21.0", "stable": false}},
			{"loader": object{"version": is.Loader, "stable": true}},
			{"loader": object{"version": "0.20.0", "stable": true}},
		}),
		"https://meta.fabricmc.net/v2/versions/installer": text(t, []object{
			{"version": "2.1.0", "stable": false}, {"version": is.Launcher, "stable": true}, {"version": "1.1.0", "stable": true},
		}),
		"https://api.modrinth.com/v2/version/apiAny01": text(t, object{"project_id": "P7dR8mSH"}),
	}}
	for _, mod := range is.Mods {
		about := text(t, object{"id": mod.ID, "slug": mod.Project, "license": object{"id": mod.Licence}})
		w.pages["https://api.modrinth.com/v2/project/"+mod.ID] = about
		w.pages["https://api.modrinth.com/v2/project/"+mod.Project] = about
		// The newest isn't first.
		versions := []object{{"id": "beta0001", "version_number": "9.9-beta", "version_type": "beta", "date_published": day(20), "dependencies": []object{}}}
		if mod.Version != "" {
			needs := []object{{"project_id": "optional1", "dependency_type": "optional"}}
			for range mod.Needs { // by one version of it, as Modrinth allows
				needs = append(needs, object{"project_id": nil, "version_id": "apiAny01", "dependency_type": "required"})
			}
			versions = append(versions,
				object{"id": "older001", "version_number": "0.1", "version_type": "release", "date_published": day(1), "dependencies": []object{}},
				object{"id": mod.Version, "version_number": mod.Number, "version_type": "release", "date_published": day(9), "dependencies": needs})
		}
		w.pages["https://api.modrinth.com/v2/project/"+mod.ID+"/version"] = text(t, versions)
	}
	return w
}

func sites(w *web) catalog.Sites { return catalog.Sites{Client: &http.Client{Transport: w}} }

func TestTheSitesKeepTheContract(t *testing.T) {
	releasetest.TestCatalog(t, sites(known(t)))
}

func TestTheServerFileIsNotDownloaded(t *testing.T) {
	w := known(t)
	if _, _, err := sites(w).Game(t.Context(), "26.4.1"); err != nil {
		t.Fatal(err)
	}
	if sent, whole := w.sent[serverFile], len(w.pages[serverFile]); sent == 0 || sent > whole/20 {
		t.Errorf("read %d bytes of the server file's %d, want only its version record", sent, whole)
	}
}

func TestTheImageIsAskedForByJavaAndTheNewestFirst(t *testing.T) {
	w := known(t)
	if _, err := sites(w).Image(t.Context(), 25); err != nil {
		t.Fatal(err)
	}
	want := "https://hub.docker.com/v2/repositories/itzg/minecraft-server/tags?page_size=100&ordering=last_updated&name=-java25"
	if w.asked[0] != want {
		t.Errorf("asked for %s, want %s", w.asked[0], want)
	}
}

func TestAModIsAskedForByMinecraftVersionAndFabric(t *testing.T) {
	w := known(t)
	if _, err := sites(w).Mod(t.Context(), "stairs", "26.4.1"); err != nil {
		t.Fatal(err)
	}
	want := "https://api.modrinth.com/v2/project/StAiRs01/version?game_versions=%5B%2226.4.1%22%5D&loaders=%5B%22fabric%22%5D"
	if w.asked[1] != want {
		t.Errorf("asked for %s, want %s", w.asked[1], want)
	}
}

func TestWhatASiteCannotAnswerIsAnError(t *testing.T) {
	const list = "https://launchermeta.mojang.com/mc/game/version_manifest_v2.json"
	game := func(s catalog.Sites) error { _, _, err := s.Game(t.Context(), "26.4.1"); return err }
	for name, tt := range map[string]struct {
		change func(*web)
		ask    func(catalog.Sites) error
		want   string
	}{
		"a snapshot": {
			func(*web) {},
			func(s catalog.Sites) error { _, _, err := s.Game(t.Context(), "26.5-snapshot-1"); return err },
			"Minecraft 26.5-snapshot-1: Mojang lists no such release",
		},
		"not JSON":           {func(w *web) { w.pages[list] = "<html>" }, game, "Mojang's list of versions: the answer can't be read"},
		"too much":           {func(w *web) { w.pages[list] = strings.Repeat(" ", 17<<20) }, game, "Mojang's list of versions: launchermeta.mojang.com answered with too much"},
		"another version":    {func(w *web) { swap(w, jar(t, `{"id":"1.21.11","world_version":4671}`)) }, game, "the version record in the server file of Minecraft 26.4.1: it is for 1.21.11"},
		"no data version":    {func(w *web) { swap(w, jar(t, `{"id":"26.4.1"}`)) }, game, "it has no data version"},
		"not a zip file":     {func(w *web) { swap(w, strings.Repeat("x", 9000)) }, game, "the version record in the server file of Minecraft 26.4.1: zip: not a valid zip file"},
		"the whole file":     {func(w *web) { w.whole = true }, game, "the version record in the server file of Minecraft 26.4.1: piston-data.mojang.com answered 200"},
		"no loader":          {func(w *web) { delete(w.pages, loaders+"26.4.1") }, fabricOf(t), "the Fabric loader for Minecraft 26.4.1: Fabric has none"},
		"no stable loader":   {func(w *web) { w.pages[loaders+"26.4.1"] = `[{"loader":{"version":"0.21.0","stable":false}}]` }, fabricOf(t), "the Fabric loader for Minecraft 26.4.1: there is no stable one"},
		"no stable launcher": {func(w *web) { w.pages["https://meta.fabricmc.net/v2/versions/installer"] = "[]" }, fabricOf(t), "the Fabric launcher: there is no stable one"},
		"nothing there":      {func(w *web) { delete(w.pages, "https://meta.fabricmc.net/v2/versions/installer") }, fabricOf(t), "the Fabric launcher: there is no such thing"},
	} {
		w := known(t)
		tt.change(w)
		if err := tt.ask(sites(w)); err == nil || errors.Is(err, release.ErrNoVersion) || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("%s: got %v, want %q", name, err, tt.want)
		}
	}
}

func fabricOf(t *testing.T) func(catalog.Sites) error {
	return func(s catalog.Sites) error { _, _, err := s.Fabric(t.Context(), "26.4.1"); return err }
}

// swap puts another server file in the web, with its size.
func swap(w *web, file string) {
	const about = "https://piston-meta.mojang.com/v.json"
	w.pages[about] = strings.Replace(w.pages[about], fmt.Sprintf(`"size":%d`, len(w.pages[serverFile])), fmt.Sprintf(`"size":%d`, len(file)), 1)
	w.pages[serverFile] = file
}
