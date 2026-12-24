// Package modrinth gets the files of a pack from Modrinth, and asks it which
// mod a version is of.
package modrinth

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"time"

	"github.com/andycondon/mc-managed/internal/pack"
	"github.com/andycondon/mc-managed/internal/site"
)

// Site is a pack.Modrinth that asks the real site.
type Site struct {
	Client *http.Client
}

const api = "https://api.modrinth.com"

// agent is what Modrinth is told is asking.
const agent = "mcplay"

// web is how Modrinth is asked for JSON.
func (s Site) web() site.Client { return site.Client{HTTP: s.Client, Agent: agent} }

const (
	fileLimit = 5 * time.Minute // to download one file
	fileMost  = 512 << 20       // bytes in one file
)

// Files is pack.Modrinth's. The main file is the first that Modrinth calls
// primary.
func (s Site) Files(ctx context.Context, version string) ([]pack.File, error) {
	var answer struct {
		Files []struct {
			Name    string `json:"filename"`
			Address string `json:"url"`
			Primary bool   `json:"primary"`
			Hashes  struct {
				SHA512 string `json:"sha512"`
			} `json:"hashes"`
		} `json:"files"`
	}
	if err := s.web().JSON(ctx, "version "+version+" on Modrinth", api+"/v2/version/"+url.PathEscape(version), &answer); err != nil {
		return nil, err
	}
	var files []pack.File
	main := -1
	for i, f := range answer.Files {
		files = append(files, pack.File{Name: f.Name, Address: f.Address, SHA512: f.Hashes.SHA512})
		if f.Primary && main < 0 {
			main = i
		}
	}
	if main > 0 {
		first := files[main]
		files = slices.Insert(slices.Delete(files, main, main+1), 0, first)
	}
	return files, nil
}

// Mods is pack.Modrinth's. It asks twice however many versions there are: for the
// versions, then for their projects.
func (s Site) Mods(ctx context.Context, versions []string) ([]pack.ModVersion, error) {
	if len(versions) == 0 {
		return nil, nil
	}
	var found []struct {
		ID      string `json:"id"`
		Project string `json:"project_id"`
	}
	if err := s.getEach(ctx, "the server's mod versions on Modrinth", "versions", versions, &found); err != nil {
		return nil, err
	}
	if len(found) == 0 {
		return nil, nil
	}
	var projects []string
	for _, v := range found {
		projects = append(projects, v.Project)
	}
	slices.Sort(projects)
	var about []struct {
		ID   string `json:"id"`
		Slug string `json:"slug"`
	}
	if err := s.getEach(ctx, "the server's mods on Modrinth", "projects", slices.Compact(projects), &about); err != nil {
		return nil, err
	}
	names := map[string]string{}
	for _, project := range about {
		names[project.ID] = project.Slug
	}
	var mods []pack.ModVersion
	for _, v := range found {
		mods = append(mods, pack.ModVersion{Version: v.ID, ID: v.Project, Name: names[v.Project]})
	}
	return mods, nil
}

// getEach asks for the list of those of a kind, such as versions, that have the
// IDs.
func (s Site) getEach(ctx context.Context, what, kind string, ids []string, reply any) error {
	list, err := json.Marshal(ids)
	if err != nil {
		return err
	}
	return s.web().JSON(ctx, what, api+"/v2/"+kind+"?"+url.Values{"ids": {string(list)}}.Encode(), reply)
}

// Download is pack.Modrinth's. It follows no redirect, so a file never comes from
// another site than the one asked.
func (s Site) Download(ctx context.Context, file pack.File, w io.Writer) error {
	ctx, cancel := context.WithTimeout(ctx, fileLimit)
	defer cancel()
	ask, err := http.NewRequestWithContext(ctx, http.MethodGet, file.Address, nil)
	if err != nil {
		return err
	}
	ask.Header.Set("User-Agent", agent)
	client := *s.Client
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	answer, err := client.Do(ask)
	if err != nil {
		return err
	}
	defer answer.Body.Close()
	if answer.StatusCode != http.StatusOK {
		return site.StatusError{Host: ask.URL.Host, Code: answer.StatusCode, Status: answer.Status}
	}
	n, err := io.Copy(w, io.LimitReader(answer.Body, fileMost+1))
	if err == nil && n > fileMost {
		err = fmt.Errorf("%s answered with too much", ask.URL.Host)
	}
	return err
}
