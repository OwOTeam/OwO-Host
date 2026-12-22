package winsetup

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"strings"
	"unicode/utf16"
)

const (
	sector = 2048
	maxDir = 1 << 20 // a directory of an installer is a few kilobytes
)

var errUDF = errors.New("not a readable UDF image")

// udf reads files from the UDF file system of a Windows installer image. It covers what those
// images use: one plain partition with 2048-byte blocks.
type udf struct {
	r         io.ReaderAt
	partition int64 // first sector of the partition
	root      uint32
}

// node is a file or directory; its content is the extents one after another, or inline bytes.
type node struct {
	dir     bool
	size    int64
	extents []extent
	inline  []byte
}

type extent struct{ start, length int64 }

func openUDF(r io.ReaderAt) (*udf, error) {
	u := &udf{r: r}
	anchor, err := u.descriptor(256, 2)
	if err != nil {
		return nil, err
	}
	first, count := int64(le32(anchor, 20)), int64(le32(anchor, 16))/sector
	files, havePartition := int64(-1), false
	for n := range min(count, 64) {
		d, err := u.sector(first + n)
		if err != nil {
			return nil, err
		}
		switch binary.LittleEndian.Uint16(d) {
		case 5:
			u.partition, havePartition = int64(le32(d, 188)), true
		case 6:
			if le32(d, 212) != sector || d[440] != 1 {
				return nil, errUDF
			}
			files = int64(le32(d, 252))
		}
	}
	if files < 0 || !havePartition {
		return nil, errUDF
	}
	set, err := u.descriptor(u.partition+files, 256)
	if err != nil {
		return nil, err
	}
	u.root = le32(set, 404)
	return u, nil
}

// open finds a file by path; names are compared without case, as Windows does.
func (u *udf) open(path ...string) (*io.SectionReader, error) {
	at, err := u.node(u.root)
	if err != nil {
		return nil, err
	}
	for _, name := range path {
		if at, err = u.child(at, name); err != nil {
			return nil, err
		}
	}
	if at.dir {
		return nil, errUDF
	}
	return io.NewSectionReader(content{u.r, at}, 0, at.size), nil
}

var errNoFile = errors.New("no such file in the image")

func (u *udf) child(dir *node, name string) (*node, error) {
	if !dir.dir || dir.size > maxDir {
		return nil, errUDF
	}
	list := make([]byte, dir.size)
	if _, err := (content{u.r, dir}).ReadAt(list, 0); err != nil {
		return nil, err
	}
	for len(list) >= 38 {
		if binary.LittleEndian.Uint16(list) != 257 {
			return nil, errUDF
		}
		start := 38 + int(binary.LittleEndian.Uint16(list[36:]))
		end := start + int(list[19])
		if end > len(list) {
			return nil, errUDF
		}
		const deletedOrParent = 0x04 | 0x08
		if list[18]&deletedOrParent == 0 && strings.EqualFold(fileName(list[start:end]), name) {
			return u.node(le32(list, 24))
		}
		list = list[min((end+3)&^3, len(list)):]
	}
	return nil, errNoFile
}

// fileName decodes a name: its first byte says whether characters take 8 or 16 bits.
func fileName(b []byte) string {
	if len(b) == 0 {
		return ""
	}
	wide := b[0] == 16
	b = b[1:]
	var units []uint16
	if wide {
		for ; len(b) >= 2; b = b[2:] {
			units = append(units, binary.BigEndian.Uint16(b))
		}
	} else {
		for _, c := range b {
			units = append(units, uint16(c))
		}
	}
	return string(utf16.Decode(units))
}

func (u *udf) node(block uint32) (*node, error) {
	d, err := u.sector(u.partition + int64(block))
	if err != nil {
		return nil, err
	}
	lengths := 168 // file entry
	switch binary.LittleEndian.Uint16(d) {
	case 261:
	case 266:
		lengths = 208 // extended file entry
	default:
		return nil, errUDF
	}
	n := &node{dir: d[27] == 4, size: int64(binary.LittleEndian.Uint64(d[56:]))}
	start := int64(lengths) + 8 + int64(le32(d, lengths))
	end := start + int64(le32(d, lengths+4))
	if n.size < 0 || end > sector {
		return nil, errUDF
	}
	list := d[start:end]
	width := 8
	switch d[34] & 7 {
	case 0:
	case 1:
		width = 16
	case 3:
		if n.size > int64(len(list)) {
			return nil, errUDF
		}
		n.inline = list[:n.size]
		return n, nil
	default:
		return nil, errUDF
	}
	total := int64(0)
	for ; len(list) >= width; list = list[width:] {
		length := le32(list, 0)
		if length == 0 {
			break
		}
		if length>>30 != 0 { // not recorded, or a continuation list
			return nil, errUDF
		}
		n.extents = append(n.extents, extent{(u.partition + int64(le32(list, 4))) * sector, int64(length)})
		total += int64(length)
	}
	if total < n.size {
		return nil, errUDF
	}
	return n, nil
}

func (u *udf) sector(n int64) ([]byte, error) {
	b := make([]byte, sector)
	if _, err := u.r.ReadAt(b, n*sector); err != nil {
		return nil, fmt.Errorf("%w: %v", errUDF, err)
	}
	return b, nil
}

func (u *udf) descriptor(at int64, tag uint16) ([]byte, error) {
	b, err := u.sector(at)
	if err == nil && binary.LittleEndian.Uint16(b) != tag {
		err = errUDF
	}
	return b, err
}

// content reads a node's bytes across its extents.
type content struct {
	r io.ReaderAt
	n *node
}

func (c content) ReadAt(p []byte, off int64) (int, error) {
	if c.n.inline != nil {
		if off >= int64(len(c.n.inline)) {
			return 0, io.EOF
		}
		n := copy(p, c.n.inline[off:])
		if n < len(p) {
			return n, io.EOF
		}
		return n, nil
	}
	done := 0
	for _, e := range c.n.extents {
		if done == len(p) {
			break
		}
		if off >= e.length {
			off -= e.length
			continue
		}
		part := p[done:min(len(p), done+int(min(e.length-off, int64(len(p)))))]
		n, err := c.r.ReadAt(part, e.start+off)
		done += n
		if n < len(part) {
			return done, err
		}
		off = 0
	}
	if done < len(p) {
		return done, io.EOF
	}
	return done, nil
}

func le32(b []byte, at int) uint32 { return binary.LittleEndian.Uint32(b[at:]) }
