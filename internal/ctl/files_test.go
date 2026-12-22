package ctl

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEnvFileValuesSurviveEveryCharacterAPasswordMayHold(t *testing.T) {
	const specials = "!#$%&'()*+,-./:;<=>?@[]^_`{|}~\\\" \t"
	values := []string{"", "plain", `-protect "Production VM"`, `"-x"`, "'Abcdef12", `Abcdef1\`, `\$x`, `a\\"b`, " lead", "trail ", `"half`, `C:\vm`}
	for _, c := range specials {
		values = append(values, string(c)+"Abc123", "Abc"+string(c)+"123", "Abc123"+string(c), string(c)+string(c))
	}
	for _, want := range values {
		e := ParseEnv("A=1\nKEY=old\nB=2\n")
		e.Set("KEY", want)
		again := ParseEnv(e.String())
		if got := again.Get("KEY"); got != want || again.Get("A") != "1" || again.Get("B") != "2" {
			t.Errorf("%q came back as %q from\n%s", want, got, e.String())
		}
		_, raw, _ := strings.Cut(strings.Split(e.String(), "\n")[1], "=")
		if _, ok := parseEnvValue(raw); !ok {
			t.Errorf("%q leaves a quote open or a line to continue: %s", want, raw)
		}
	}
	for raw, want := range map[string]string{ // as systemd reads what someone wrote by hand
		`"a b"`: "a b", `'a"b\'`: `a"b\`, `a\"b`: `a"b`, `"a\"b"`: `a"b`, `"a\nb"`: `a\nb`, `a"b"`: `a"b"`, `"a"'b'`: "ab",
	} {
		if got := ParseEnv("KEY=" + raw).Get("KEY"); got != want {
			t.Errorf("%s: %q, want %q", raw, got, want)
		}
	}
	// Older versions wrote these without quotes. The text is still known here, and saving repairs it.
	e := ParseEnv("KEY='Abcdef12\nB=2\n")
	e.Set("KEY", e.Get("KEY"))
	if got := e.String(); got != "KEY=\"'Abcdef12\"\nB=2\n" {
		t.Errorf("%s", got)
	}
}

func TestEnvFileUsesTheLastOfTwoEqualKeys(t *testing.T) {
	e := ParseEnv("LISTEN=127.0.0.1\nOTHER=1\nLISTEN=192.168.1.10\n")
	if got := e.Get("LISTEN"); got != "192.168.1.10" {
		t.Fatalf("systemd uses the last one: %s", got)
	}
	e.Set("LISTEN", "auto")
	if got := e.String(); got != "LISTEN=127.0.0.1\nOTHER=1\nLISTEN=auto\n" {
		t.Fatalf("%s", got)
	}
}

func TestRotatingWriterKeepsWritingWhenTheFileCannotBeRenamed(t *testing.T) {
	w := &RotatingWriter{Path: filepath.Join(t.TempDir(), "owohost.log"), Max: 20}
	defer w.Close()
	// A folder in the way stands for a reader that keeps the file open on Windows.
	os.MkdirAll(filepath.Join(w.Path+".1", "busy"), 0o755)
	line := "0123456789ABCDEF\n"
	for range 5 {
		if _, err := w.Write([]byte(line)); err != nil {
			t.Fatal(err)
		}
	}
	if raw, _ := os.ReadFile(w.Path); string(raw) != strings.Repeat(line, 5) {
		t.Fatalf("lines were lost: %q", raw)
	}
	os.RemoveAll(w.Path + ".1")
	for range 3 {
		w.Write([]byte(line))
	}
	if !fileExists(w.Path + ".1") {
		t.Fatal("it rotates again once it can")
	}
}

func TestOutputInTheConsoleCodePageIsReadable(t *testing.T) {
	decode := func(raw []byte) string { return "decoded" }
	if got := systemText([]byte("错误"), decode); got != "错误" {
		t.Errorf("UTF-8 stays: %q", got)
	}
	if got := systemText([]byte{0xb4, 0xed, 0xce, 0xf3}, decode); got != "decoded" { // 错误 in code page 936
		t.Errorf("%q", got)
	}
}
