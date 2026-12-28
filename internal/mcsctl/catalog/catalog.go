// Package catalog asks the sites that publish Minecraft, the itzg image, Fabric
// and the mods what their newest versions are.
package catalog

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"time"

	"github.com/andycondon/mc-managed/internal/mcsctl/release"
	"github.com/andycondon/mc-managed/internal/site"
)

// Sites is a release.Catalog that asks the real sites.
type Sites struct {
	Client *http.Client
}

const (
	mojang    = "https://launchermeta.mojang.com"
	dockerHub = "https://hub.docker.com"
	fabric    = "https://meta.fabricmc.net"
	modrinth  = "https://api.modrinth.com"
)

// agent is what the sites are told is asking.
const agent = "mcsctl"

// web is how the sites are asked.
func (s Sites) web() site.Client { return site.Client{HTTP: s.Client, Agent: agent} }

// imageName is the itzg image, as Docker names it.
const imageName = "itzg/minecraft-server"

// imageTag is the tag of a dated build, such as 2026.12.1-java25. The other tags
// are builds on another base, or move from build to build.
var imageTag = regexp.MustCompile(`^(\d+)\.(\d+)\.(\d+)-java\d+$`)

// Image is release.Catalog's. Docker Hub lists the tags pushed last first, so the
// newest build is among the first hundred.
func (s Sites) Image(ctx context.Context, java int) (release.Image, error) {
	what := fmt.Sprintf("the newest itzg image for Java %d", java)
	suffix := fmt.Sprintf("-java%d", java)
	var list struct {
		Results []struct {
			Name   string `json:"name"`
			Digest string `json:"digest"`
		} `json:"results"`
	}
	err := s.web().JSON(ctx, what, dockerHub+"/v2/repositories/"+imageName+"/tags?page_size=100&ordering=last_updated&name="+url.QueryEscape(suffix), &list)
	if err != nil {
		return release.Image{}, err
	}
	var newest release.Image
	var newestBuild []int
	for _, tag := range list.Results {
		parts := imageTag.FindStringSubmatch(tag.Name)
		if parts == nil || tag.Name != parts[1]+"."+parts[2]+"."+parts[3]+suffix || tag.Digest == "" {
			continue // the site matches a part of the name, so -java2 finds -java21 too
		}
		var build []int
		for _, part := range parts[1:] {
			n, _ := strconv.Atoi(part) // the shape has only digits
			build = append(build, n)
		}
		if slices.Compare(build, newestBuild) > 0 {
			newest, newestBuild = release.Image{Tag: imageName + ":" + tag.Name, Digest: tag.Digest}, build
		}
	}
	if newestBuild == nil {
		return release.Image{}, fmt.Errorf("%s: Docker Hub has none, so try again later or release another version", what)
	}
	return newest, nil
}

// Fabric is release.Catalog's. Fabric lists the newest first, and calls its
// launcher the installer.
func (s Sites) Fabric(ctx context.Context, minecraft string) (loader, launcher string, err error) {
	type build struct {
		Version string `json:"version"`
		Stable  bool   `json:"stable"`
	}
	stable := func(b build) bool { return b.Stable }
	what := "the Fabric loader for Minecraft " + minecraft
	var pairs []struct {
		Loader build `json:"loader"`
	}
	if err := s.web().JSON(ctx, what, fabric+"/v2/versions/loader/"+url.PathEscape(minecraft), &pairs); err != nil {
		if bad := (site.StatusError{}); errors.As(err, &bad) && bad.Code == http.StatusBadRequest { // for a version it doesn't know
			return "", "", fmt.Errorf("%s: Fabric has none, so try again later or release another version", what)
		}
		return "", "", err
	}
	var loaders []build
	for _, pair := range pairs {
		loaders = append(loaders, pair.Loader)
	}
	i := slices.IndexFunc(loaders, stable)
	if i < 0 {
		return "", "", fmt.Errorf("%s: there is no stable one, so try again later or release another version", what)
	}
	var launchers []build
	if err := s.web().JSON(ctx, "the Fabric launcher", fabric+"/v2/versions/installer", &launchers); err != nil {
		return "", "", err
	}
	j := slices.IndexFunc(launchers, stable)
	if j < 0 {
		return "", "", errors.New("the Fabric launcher: there is no stable one, so try again later")
	}
	return loaders[i].Version, launchers[j].Version, nil
}

// Mod is release.Catalog's.
func (s Sites) Mod(ctx context.Context, project, minecraft string) (release.Mod, error) {
	what := "the mod " + project
	var about struct {
		ID      string `json:"id"`
		Slug    string `json:"slug"`
		License struct {
			ID string `json:"id"`
		} `json:"license"`
	}
	if err := s.web().JSON(ctx, what, modrinth+"/v2/project/"+url.PathEscape(project), &about); err != nil {
		return release.Mod{}, err
	}
	mod := release.Mod{ModPin: release.ModPin{Project: about.Slug, Licence: about.License.ID}, ID: about.ID}

	var versions []struct {
		ID           string    `json:"id"`
		Number       string    `json:"version_number"`
		Type         string    `json:"version_type"` // release, beta or alpha
		Published    time.Time `json:"date_published"`
		Dependencies []struct {
			Project string `json:"project_id"` // may be empty when Version isn't
			Version string `json:"version_id"`
			Type    string `json:"dependency_type"`
		} `json:"dependencies"`
	}
	query := url.Values{"loaders": {`["fabric"]`}, "game_versions": {`["` + minecraft + `"]`}}
	if err := s.web().JSON(ctx, what, modrinth+"/v2/project/"+url.PathEscape(about.ID)+"/version?"+query.Encode(), &versions); err != nil {
		return release.Mod{}, err
	}
	newest := -1
	for i, v := range versions {
		if v.Type == "release" && (newest < 0 || v.Published.After(versions[newest].Published)) {
			newest = i
		}
	}
	if newest < 0 {
		return mod, fmt.Errorf("%s: %w", what, release.ErrNoVersion)
	}
	mod.Version, mod.Number = versions[newest].ID, versions[newest].Number
	for _, needed := range versions[newest].Dependencies {
		if needed.Type != "required" {
			continue
		}
		if needed.Project == "" {
			var version struct {
				Project string `json:"project_id"`
			}
			if err := s.web().JSON(ctx, "a mod that "+about.Slug+" needs", modrinth+"/v2/version/"+url.PathEscape(needed.Version), &version); err != nil {
				return release.Mod{}, err
			}
			needed.Project = version.Project
		}
		mod.Needs = append(mod.Needs, needed.Project)
	}
	return mod, nil
}
