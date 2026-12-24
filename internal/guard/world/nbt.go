package world

import (
	"bufio"
	"compress/gzip"
	"encoding/binary"
	"errors"
	"fmt"
	"io"

	"github.com/andycondon/mc-managed/internal/wire"
)

// readVersion reads the Minecraft version from a level.dat, which is NBT,
// Minecraft's own format, compressed with gzip.
func readVersion(r io.Reader) (wire.GameVersion, error) {
	unzipped, err := gzip.NewReader(r)
	if err != nil {
		return wire.GameVersion{}, err
	}
	defer unzipped.Close()
	in := nbt{bufio.NewReader(io.LimitReader(unzipped, maxLevel))}
	tag, err := in.ReadByte()
	if err != nil {
		return wire.GameVersion{}, err
	}
	if tag != tagCompound {
		return wire.GameVersion{}, errors.New("it doesn't start as a level.dat does")
	}
	if _, err := in.text(); err != nil { // the root's name
		return wire.GameVersion{}, err
	}
	root, err := in.value(tagCompound, 0)
	if err != nil {
		return wire.GameVersion{}, err
	}
	version := inside(inside(root, "Data"), "Version")
	name, _ := inside(version, "Name").(string)
	number, _ := inside(version, "Id").(int32)
	if name == "" || number < 1 {
		return wire.GameVersion{}, errors.New("it doesn't say which version saved it")
	}
	return wire.GameVersion{Name: name, DataVersion: int(number)}, nil
}

// inside returns what a compound holds under name, or nil.
func inside(compound any, name string) any {
	fields, _ := compound.(map[string]any)
	return fields[name]
}

// The kinds of value in NBT, each by its number there.
const (
	tagEnd = iota
	tagByte
	tagShort
	tagInt
	tagLong
	tagFloat
	tagDouble
	tagByteArray
	tagString
	tagList
	tagCompound
	tagIntArray
	tagLongArray
)

// What a damaged file can't make the reader go past.
const (
	maxLevel = 64 << 20 // bytes in a level.dat, once unzipped
	maxDepth = 64       // compounds and lists inside each other
)

// nbt reads NBT. It keeps only what a version is made of: compounds, ints and
// strings. Any other value is read past, and is nil.
type nbt struct{ *bufio.Reader }

func (in nbt) value(tag byte, depth int) (any, error) {
	if depth > maxDepth {
		return nil, errors.New("it is nested too deep")
	}
	switch tag {
	case tagByte:
		return nil, in.skip(1)
	case tagShort:
		return nil, in.skip(2)
	case tagInt:
		return in.int()
	case tagLong, tagDouble:
		return nil, in.skip(8)
	case tagFloat:
		return nil, in.skip(4)
	case tagByteArray:
		return nil, in.array(1)
	case tagIntArray:
		return nil, in.array(4)
	case tagLongArray:
		return nil, in.array(8)
	case tagString:
		return in.text()
	case tagList:
		return nil, in.list(depth)
	case tagCompound:
		return in.compound(depth)
	}
	return nil, fmt.Errorf("it has a value of the unknown kind %d", tag)
}

func (in nbt) compound(depth int) (map[string]any, error) {
	fields := map[string]any{}
	for {
		tag, err := in.ReadByte()
		if err != nil || tag == tagEnd {
			return fields, err
		}
		name, err := in.text()
		if err != nil {
			return nil, err
		}
		if fields[name], err = in.value(tag, depth+1); err != nil {
			return nil, err
		}
	}
}

func (in nbt) list(depth int) error {
	tag, err := in.ReadByte()
	if err != nil {
		return err
	}
	n, err := in.int()
	if err != nil || n <= 0 { // an empty list may be of any kind
		return err
	}
	if tag == tagEnd {
		return errors.New("it has a list of nothing")
	}
	for range n {
		if _, err := in.value(tag, depth+1); err != nil {
			return err
		}
	}
	return nil
}

func (in nbt) array(size int64) error {
	n, err := in.int()
	if err != nil {
		return err
	}
	if n < 0 {
		return errors.New("it has an array of less than nothing")
	}
	return in.skip(int64(n) * size)
}

func (in nbt) skip(n int64) error {
	_, err := io.CopyN(io.Discard, in, n)
	return err
}

func (in nbt) int() (int32, error) {
	var n int32
	err := binary.Read(in, binary.BigEndian, &n)
	return n, err
}

func (in nbt) text() (string, error) {
	var n uint16
	if err := binary.Read(in, binary.BigEndian, &n); err != nil {
		return "", err
	}
	text := make([]byte, n)
	_, err := io.ReadFull(in, text)
	return string(text), err
}
