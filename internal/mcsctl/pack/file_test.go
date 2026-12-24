package pack_test

import (
	"strings"
	"testing"

	"github.com/andycondon/mc-managed/internal/mcsctl/pack"
)

func TestAnItemsFileIsPickedFromItsVersions(t *testing.T) {
	const address = "https://cdn.modrinth.com/x"
	other := strings.Repeat("1e", 64)
	main := pack.File{Name: "main.jar", Address: address, SHA512: other}
	second := pack.File{Name: "second.zip", Address: address, SHA512: hash}
	byHash := pack.Item{Project: "made-up", Version: "v1", SHA512: hash, FileName: "ours.zip"}
	unhashed := pack.Item{Project: "made-up", Version: "v1"}
	from := func(address string) []pack.File {
		return []pack.File{{Name: "main.jar", Address: address, SHA512: hash}}
	}
	const notModrinths = ", which isn't Modrinth's site for files"
	for name, c := range map[string]struct {
		item  pack.Item
		files []pack.File
		want  pack.File
		err   string
	}{
		"by hash, named as the set names it": {item: byHash, files: []pack.File{main, second},
			want: pack.File{Name: "ours.zip", Address: address, SHA512: hash}},
		"the first without a hash": {item: unhashed, files: []pack.File{main, second}, want: main},
		"no file with the hash": {item: byHash, files: []pack.File{main},
			err: "ours.zip: version v1 of made-up has no file on Modrinth with the set's sha512"},
		"no file at all": {item: unhashed, err: "version v1 of made-up has no file on Modrinth"},
		"not a plain name": {item: unhashed, files: []pack.File{{Name: "../main.jar", Address: address, SHA512: hash}},
			err: `made-up has the file "../main.jar" on Modrinth, which isn't a plain file name`},
		"no sha512": {item: unhashed, files: []pack.File{{Name: "main.jar", Address: address}},
			err: "main.jar has no sha512 on Modrinth"},
		"not https": {item: unhashed, files: from("http://cdn.modrinth.com/x"),
			err: "main.jar would come from cdn.modrinth.com" + notModrinths},
		"another host": {item: unhashed, files: from("https://example.com/x"),
			err: "main.jar would come from example.com" + notModrinths},
		"a host that starts alike": {item: unhashed, files: from("https://cdn.modrinth.com.example.com/x"),
			err: "main.jar would come from cdn.modrinth.com.example.com" + notModrinths},
		"no host": {item: unhashed, files: from("x"), err: "main.jar would come from another site" + notModrinths},
		"no address that parses": {item: unhashed, files: from(":"),
			err: "main.jar would come from another site" + notModrinths},
		"another host, by hash": {item: byHash, files: from("https://example.com/x"),
			err: "ours.zip would come from example.com" + notModrinths},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := c.item.Pick(c.files)
			switch {
			case c.err != "":
				if err == nil || err.Error() != c.err {
					t.Errorf("got %v, want %q", err, c.err)
				}
			case err != nil || got != c.want:
				t.Errorf("got %+v and %v, want %+v", got, err, c.want)
			}
		})
	}
}
