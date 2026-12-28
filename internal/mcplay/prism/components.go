package prism

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

const (
	minecraftUID    = "net.minecraft"
	intermediaryUID = "net.fabricmc.intermediary"
	loaderUID       = "net.fabricmc.fabric-loader"
)

// component is one part of the game that an instance is made of. Its keys stay as
// they were read, those that mcplay doesn't know included.
type component = map[string]json.RawMessage

// components is an instance's mmc-pack.json: list is its "components", and file holds
// the whole of it.
type components struct {
	file map[string]json.RawMessage
	list []component
}

func parseComponents(data []byte) (components, error) {
	var c components
	if err := json.Unmarshal(data, &c.file); err != nil {
		return components{}, err
	}
	var format int
	if raw, ok := c.file["formatVersion"]; ok {
		if err := json.Unmarshal(raw, &format); err != nil {
			return components{}, err
		}
	}
	if format != 1 {
		return components{}, fmt.Errorf("it is in format %d, and mcplay knows only format 1, so run `mcplay update`", format)
	}
	if raw, ok := c.file["components"]; ok {
		if err := json.Unmarshal(raw, &c.list); err != nil {
			return components{}, err
		}
	}
	return c, nil
}

// text returns a key of a component that holds a string, or "".
func text(c component, key string) string {
	var s string
	if err := json.Unmarshal(c[key], &s); err != nil {
		return ""
	}
	return s
}

// raw is a string or a boolean as JSON, which can't fail to be written.
func raw(value any) json.RawMessage {
	data, err := json.Marshal(value)
	if err != nil {
		panic(err)
	}
	return data
}

func (c components) index(uid string) int {
	return slices.IndexFunc(c.list, func(p component) bool { return text(p, "uid") == uid })
}

// version returns the version of a component, or "" when there is none.
func (c components) version(uid string) string {
	i := c.index(uid)
	if i < 0 {
		return ""
	}
	return text(c.list[i], "version")
}

// set gives the instance a Minecraft version and a Fabric loader version, and says
// whether that changed anything.
func (c *components) set(minecraft, loader string) (changed bool) {
	if c.version(minecraftUID) != minecraft {
		// Prism keeps a dependency it already has, such as LWJGL, and puts in the
		// one that goes with this Minecraft only when there is none.
		c.list = slices.DeleteFunc(c.list, func(p component) bool {
			return string(p["dependencyOnly"]) == "true" && text(p, "uid") != intermediaryUID
		})
	}
	if c.index(minecraftUID) < 0 {
		c.list = slices.Insert(c.list, 0, component{"uid": raw(minecraftUID), "version": raw(minecraft), "important": raw(true)})
		changed = true
	}
	if c.index(intermediaryUID) < 0 {
		c.list = slices.Insert(c.list, c.index(minecraftUID)+1,
			component{"uid": raw(intermediaryUID), "version": raw(minecraft), "dependencyOnly": raw(true)})
		changed = true
	}
	if c.index(loaderUID) < 0 {
		c.list = append(c.list, component{"uid": raw(loaderUID), "version": raw(loader)})
		changed = true
	}
	for uid, version := range map[string]string{minecraftUID: minecraft, intermediaryUID: minecraft, loaderUID: loader} {
		if c.version(uid) == version {
			continue
		}
		p := c.list[c.index(uid)]
		p["version"] = raw(version)
		// What Prism cached is about the version it had.
		for key := range p {
			if strings.HasPrefix(key, "cached") {
				delete(p, key)
			}
		}
		changed = true
	}
	return changed
}

func (c components) encode() ([]byte, error) {
	list, err := json.Marshal(c.list)
	if err != nil {
		return nil, err
	}
	file := map[string]json.RawMessage{"formatVersion": json.RawMessage("1")}
	for key, value := range c.file {
		file[key] = value
	}
	file["components"] = list
	return json.MarshalIndent(file, "", "    ")
}
