package winsetup

import (
	"bytes"
	"compress/gzip"
	"encoding/xml"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// installer unpacks testdata/win11.iso.gz: a UDF image written by Windows itself (IMAPI), whose
// install.wim holds only the header and the description of Windows 11 Home and Pro.
func installer(t *testing.T) []byte {
	t.Helper()
	f, err := os.Open("testdata/win11.iso.gz")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	r, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func write(t *testing.T, raw []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "image.iso")
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestReadMedia(t *testing.T) {
	m, err := ReadMedia(write(t, installer(t)))
	if err != nil {
		t.Fatal(err)
	}
	if m.Language != "zh-CN" || m.Build != 26100 || len(m.Editions) != 2 || m.Editions[1] != (Edition{6, "Windows 11 Pro", "Professional"}) {
		t.Fatalf("%+v", m)
	}
}

func TestReadMediaRefusesOtherImages(t *testing.T) {
	raw := installer(t)
	for name, broken := range map[string][]byte{
		"empty": nil, "zeros": make([]byte, 1<<20), "cut": raw[:len(raw)/2], "plain ISO 9660": Disc([]byte("x")),
	} {
		if _, err := ReadMedia(write(t, broken)); !errors.Is(err, ErrNotWindows11) {
			t.Errorf("%s: %v", name, err)
		}
	}
	image := `<WIM><IMAGE INDEX="1"><NAME>x</NAME><WINDOWS><ARCH>%A</ARCH><INSTALLATIONTYPE>%K</INSTALLATIONTYPE><LANGUAGES><DEFAULT>en-US</DEFAULT></LANGUAGES><VERSION><BUILD>%B</BUILD></VERSION></WINDOWS></IMAGE></WIM>`
	for name, r := range map[string]*strings.Replacer{
		"Windows 10": strings.NewReplacer("%A", "9", "%K", "Client", "%B", "19045"),
		"Server":     strings.NewReplacer("%A", "9", "%K", "Server", "%B", "26100"),
		"Arm":        strings.NewReplacer("%A", "12", "%K", "Client", "%B", "26100"),
	} {
		if _, err := parseMedia(r.Replace(image)); !errors.Is(err, ErrNotWindows11) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// Images are uploaded files: damaged ones must give an error, never a crash.
func FuzzReadUDF(f *testing.F) {
	file, _ := os.Open("testdata/win11.iso.gz")
	r, _ := gzip.NewReader(file)
	raw, _ := io.ReadAll(r)
	f.Add(uint32(256*sector+16), []byte{0xff, 0xff, 0xff, 0xff})
	f.Fuzz(func(t *testing.T, at uint32, change []byte) {
		image := bytes.Clone(raw)
		copy(image[int(at)%len(image):], change)
		if u, err := openUDF(bytes.NewReader(image)); err == nil {
			if wim, err := u.open("sources", "install.wim"); err == nil {
				if text, err := wimXML(wim); err == nil {
					parseMedia(text)
				}
			}
		}
	})
}

func TestAnswer(t *testing.T) {
	m := Media{Language: "zh-CN"}
	raw, err := Answer(m, Edition{6, "Windows 11 Pro", "Professional"}, "Tom & Li")
	if err != nil {
		t.Fatal(err)
	}
	if err := xml.Unmarshal(raw, new(struct{})); err != nil {
		t.Fatal("the answer file is not valid XML:", err)
	}
	text := string(raw)
	for _, want := range []string{"BypassTPMCheck", "<Value>6</Value>", "<Key></Key>", "<Name>Tom &amp; Li</Name>", "<UILanguage>zh-CN</UILanguage>"} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q", want)
		}
	}
	if strings.Contains(text, "BypassSecureBootCheck") {
		t.Error("only the TPM check may be skipped")
	}
	// The disk guard must run before anything else, and Windows caps the length of a command.
	if guard := strings.Index(text, "wpeutil shutdown"); guard < 0 || guard > strings.Index(text, "BypassTPMCheck") {
		t.Error("the check for an installed Windows must come first")
	}
	if !strings.Contains(text, "ping -t ") {
		t.Error("Setup must not go on when the shutdown fails")
	}
	for _, part := range strings.Split(text, "<Path>")[1:] {
		if path, _, _ := strings.Cut(part, "</Path>"); len(path) > 259 {
			t.Error("command too long:", path)
		}
	}
}

func TestValidUser(t *testing.T) {
	for _, good := range []string{"tom", "Tom Li", "小明"} {
		if !ValidUser(good) {
			t.Error("refused", good)
		}
	}
	for _, bad := range []string{"", " tom", "tom.", "Administrator", "a/b", "a%b", "a\nb", strings.Repeat("a", 21)} {
		if ValidUser(bad) {
			t.Error("accepted", bad)
		}
	}
}

func TestDiscHoldsTheAnswerFile(t *testing.T) {
	image := Disc([]byte("<unattend/>"))
	if len(image)%sector != 0 || string(image[16*sector+1:16*sector+6]) != "CD001" {
		t.Fatal("no ISO 9660 volume")
	}
	if !bytes.Contains(image[20*sector:21*sector], []byte("AUTOUNATTEND.XML;1")) || !bytes.HasPrefix(image[21*sector:], []byte("<unattend/>")) {
		t.Fatal("the answer file is missing")
	}
}
