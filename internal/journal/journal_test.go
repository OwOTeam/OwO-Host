package journal

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestRecentIsNewestFirstAndFiltersByVM(t *testing.T) {
	j := Open("")
	j.Add(Entry{Kind: "power", VMID: "a", Action: "shutdown", Result: "ok"})
	j.Add(Entry{Kind: "login", Result: "wrongPassword"})
	j.Add(Entry{Kind: "power", VMID: "b", Action: "off", Result: "confirmRequired"})
	all := j.Recent("", 10)
	if len(all) != 3 || all[0].VMID != "b" || all[2].VMID != "a" {
		t.Fatalf("%+v", all)
	}
	if only := j.Recent("a", 10); len(only) != 1 || only[0].Action != "shutdown" {
		t.Fatalf("%+v", only)
	}
	if limited := j.Recent("", 2); len(limited) != 2 {
		t.Fatalf("%+v", limited)
	}
}

func TestEntriesSurviveARestart(t *testing.T) {
	dir := t.TempDir()
	first := Open(dir)
	first.Add(Entry{Kind: "power", VM: "prod", VMID: "1", Action: "off", Result: "confirmRequired", Client: "192.0.2.7"})
	second := Open(dir)
	got := second.Recent("", 5)
	if len(got) != 1 || got[0].VM != "prod" || got[0].Result != "confirmRequired" || got[0].Client != "192.0.2.7" {
		t.Fatalf("%+v", got)
	}
	info, err := os.Stat(filepath.Join(dir, "operations.jsonl"))
	if err != nil || info.Mode().Perm()&0o077 != 0 && os.PathSeparator == '/' {
		t.Fatalf("file %v %v", info, err)
	}
}

func TestOnlyTheLatestEntriesAreKept(t *testing.T) {
	j := Open(t.TempDir())
	for i := 0; i < keep+20; i++ {
		j.Add(Entry{Kind: "power", VMID: "x", Action: strconv.Itoa(i), Result: "ok", At: time.Unix(int64(i), 0)})
	}
	got := j.Recent("", 1000)
	if len(got) != keep || got[0].Action != strconv.Itoa(keep+19) {
		t.Fatalf("kept %d, newest %s", len(got), got[0].Action)
	}
}

func TestLargeFileRotatesOnce(t *testing.T) {
	dir := t.TempDir()
	j := Open(dir)
	j.Add(Entry{Kind: "login", Result: "wrongPassword"})
	j.size = maxFile
	j.Add(Entry{Kind: "login", Result: "ok"})
	if _, err := os.Stat(filepath.Join(dir, "operations.1.jsonl")); err != nil {
		t.Fatalf("no rotated file: %v", err)
	}
	if live, _ := os.ReadFile(j.path); strings.Count(string(live), "\n") != 1 {
		t.Fatalf("the live file must start over with the new entry: %s", live)
	}
	// A restart right after a rotation still shows what came before it.
	again := Open(dir)
	if got := again.Recent("", 5); len(got) != 2 || got[0].Result != "ok" || got[1].Result != "wrongPassword" || again.size >= maxFile {
		t.Fatalf("%+v", got)
	}
}

// Names come from requests: a huge one must neither fill the page nor hide what follows it after a restart.
func TestLongFieldsAreCutAndLongLinesRead(t *testing.T) {
	dir := t.TempDir()
	j := Open(dir)
	j.Add(Entry{Kind: "vm", VM: strings.Repeat("<", 200_000), Action: "clone", Result: "invalid"})
	j.Add(Entry{Kind: "vm", VM: "prod", Action: "clone", Result: "ok"})
	if info, _ := os.Stat(j.path); info.Size() > 64<<10 {
		t.Fatalf("the file holds %d bytes", info.Size())
	}
	// A line from before fields were cut.
	line, _ := json.Marshal(Entry{Kind: "vm", VM: strings.Repeat("<", 200_000), Action: "older", Result: "invalid"})
	file, _ := os.OpenFile(j.path, os.O_APPEND|os.O_WRONLY, 0o600)
	file.Write(append(line, '\n'))
	file.Close()
	Open(dir).Add(Entry{Kind: "vm", VM: "prod", Action: "newest", Result: "ok"})
	if got := Open(dir).Recent("", 10); len(got) != 4 || got[0].Action != "newest" {
		t.Fatalf("%d entries after a restart", len(got))
	}
}

func TestNilJournalIsHarmless(t *testing.T) {
	var j *Journal
	j.Add(Entry{Kind: "login"})
	if len(j.Recent("", 5)) != 0 {
		t.Fatal("nil journal must be empty")
	}
}

func TestFirstRunCreatesTheDataDirectory(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "not", "yet")
	j := Open(dir)
	j.Add(Entry{Kind: "login", Result: "ok"})
	if got := Open(dir).Recent("", 5); len(got) != 1 {
		t.Fatalf("the entry must be saved even though the directory did not exist: %+v", got)
	}
}
