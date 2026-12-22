// Package winsetup prepares an unattended Windows 11 installation: it reads which editions an
// installer image holds, writes the answer file for one of them, and puts that file on a small CD
// image that Windows Setup finds by itself.
package winsetup

import (
	"encoding/binary"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"unicode/utf16"
)

// Edition is one Windows edition in an installer; Index is its number there.
type Edition struct {
	Index int    `json:"index"`
	Name  string `json:"name"`
	ID    string `json:"id"` // Microsoft's EditionID, such as Professional
}

// Media is what an installer image can set up.
type Media struct {
	Editions []Edition `json:"editions"`
	Language string    `json:"language"` // such as zh-CN
	Build    int       `json:"build"`
}

// ErrNotWindows11 means the image was read, or could not be, and is no 64-bit Windows 11 installer.
var ErrNotWindows11 = errors.New("not a Windows 11 installer for x64")

const (
	firstBuild = 22000 // Windows 11 21H2
	amd64      = 9
	maxXML     = 4 << 20
)

// ReadMedia reads the editions of a Windows 11 installer.
func ReadMedia(path string) (Media, error) {
	f, err := os.Open(path)
	if err != nil {
		return Media{}, err
	}
	defer f.Close()
	image, err := openUDF(f)
	if err != nil {
		return Media{}, fmt.Errorf("%w: %v", ErrNotWindows11, err)
	}
	wim, err := image.open("sources", "install.wim")
	if errors.Is(err, errNoFile) {
		wim, err = image.open("sources", "install.esd")
	}
	if err != nil {
		return Media{}, fmt.Errorf("%w: %v", ErrNotWindows11, err)
	}
	text, err := wimXML(wim)
	if err != nil {
		return Media{}, fmt.Errorf("%w: %v", ErrNotWindows11, err)
	}
	return parseMedia(text)
}

// wimXML reads the description a .wim or .esd file carries; its position is in the file's header.
func wimXML(wim *io.SectionReader) (string, error) {
	header := make([]byte, 208)
	if _, err := wim.ReadAt(header, 0); err != nil {
		return "", err
	}
	if string(header[:8]) != "MSWIM\x00\x00\x00" {
		return "", errors.New("no WIM header")
	}
	size := binary.LittleEndian.Uint64(header[72:]) & (1<<56 - 1) // the top byte holds flags
	if size > maxXML {
		return "", errors.New("WIM description too large")
	}
	raw := make([]byte, size)
	if _, err := wim.ReadAt(raw, int64(binary.LittleEndian.Uint64(header[80:]))); err != nil {
		return "", err
	}
	units := make([]uint16, len(raw)/2)
	for i := range units {
		units[i] = binary.LittleEndian.Uint16(raw[2*i:])
	}
	return strings.TrimPrefix(string(utf16.Decode(units)), "\ufeff"), nil
}

func parseMedia(text string) (Media, error) {
	var doc struct {
		Images []struct {
			Index       int    `xml:"INDEX,attr"`
			Name        string `xml:"NAME"`
			DisplayName string `xml:"DISPLAYNAME"`
			Windows     struct {
				Arch     int    `xml:"ARCH"`
				Edition  string `xml:"EDITIONID"`
				Kind     string `xml:"INSTALLATIONTYPE"`
				Language string `xml:"LANGUAGES>DEFAULT"`
				Build    int    `xml:"VERSION>BUILD"`
			} `xml:"WINDOWS"`
		} `xml:"IMAGE"`
	}
	if err := xml.Unmarshal([]byte(text), &doc); err != nil {
		return Media{}, fmt.Errorf("%w: %v", ErrNotWindows11, err)
	}
	var m Media
	for _, image := range doc.Images {
		w := image.Windows
		if w.Arch != amd64 || w.Kind != "Client" || w.Build < firstBuild || w.Language == "" {
			continue
		}
		name := image.DisplayName
		if name == "" {
			name = image.Name
		}
		m.Editions = append(m.Editions, Edition{image.Index, name, w.Edition})
		m.Language, m.Build = w.Language, w.Build
	}
	if len(m.Editions) == 0 {
		return Media{}, ErrNotWindows11
	}
	return m, nil
}
