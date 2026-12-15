package vmstats

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
)

// procfs reads VM processes from a Linux-style /proc tree.
type procfs struct {
	root string
	tick float64 // clock ticks per second; 100 on every mainstream Linux build

	mu   sync.Mutex
	pids map[string]string // configuration path -> pid directory name
}

func newProcfs(root string) *procfs {
	return &procfs{root: root, tick: 100, pids: map[string]string{}}
}

func (p *procfs) Read(path string) (Reading, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if pid, ok := p.pids[path]; ok {
		if r, err := p.read(pid); err == nil {
			return r, nil
		}
		delete(p.pids, path)
	}
	pid, ok := p.find(path)
	if !ok {
		return Reading{}, ErrNotRunning
	}
	r, err := p.read(pid)
	if err != nil {
		return Reading{}, ErrNotRunning
	}
	p.pids[path] = pid
	return r, nil
}

// find looks for a vmware-vmx process whose arguments include the configuration file.
func (p *procfs) find(path string) (string, bool) {
	entries, err := os.ReadDir(p.root)
	if err != nil {
		return "", false
	}
	want := filepath.Clean(path)
	for _, e := range entries {
		if _, err := strconv.Atoi(e.Name()); err != nil {
			continue
		}
		comm, err := os.ReadFile(filepath.Join(p.root, e.Name(), "comm"))
		if err != nil || strings.TrimSpace(string(comm)) != "vmware-vmx" {
			continue
		}
		cmdline, err := os.ReadFile(filepath.Join(p.root, e.Name(), "cmdline"))
		if err != nil {
			continue
		}
		for _, arg := range strings.Split(string(cmdline), "\x00") {
			if arg != "" && filepath.Clean(arg) == want {
				return e.Name(), true
			}
		}
	}
	return "", false
}

// read parses utime, stime and starttime from /proc/<pid>/stat and the memory in use from statm. The
// process is set-user-ID, so its disk counters (io) are closed to everyone but root.
func (p *procfs) read(pid string) (Reading, error) {
	raw, err := os.ReadFile(filepath.Join(p.root, pid, "stat"))
	if err != nil {
		return Reading{}, err
	}
	// The command name sits in parentheses and may contain spaces, so count fields after the last ")".
	text := string(raw)
	fields := strings.Fields(text[strings.LastIndex(text, ")")+1:])
	if len(fields) < 20 {
		return Reading{}, ErrUnavailable
	}
	user, e1 := strconv.ParseUint(fields[11], 10, 64)
	system, e2 := strconv.ParseUint(fields[12], 10, 64)
	if e1 != nil || e2 != nil {
		return Reading{}, ErrUnavailable
	}
	r := Reading{Seconds: float64(user+system) / p.tick, Instance: pid + ":" + fields[19]}
	r.PID, _ = strconv.Atoi(pid)
	if raw, err := os.ReadFile(filepath.Join(p.root, pid, "statm")); err == nil {
		if f := strings.Fields(string(raw)); len(f) > 1 {
			pages, _ := strconv.ParseUint(f[1], 10, 64)
			r.Memory = pages * uint64(os.Getpagesize())
		}
	}
	return r, nil
}

// packets reads the virtual switch's ports, one file per connected adapter:
// "connected hub8.2 mac 00:0c:29:… ladrf … flags … read 12 written 34 queued 12 dropped.down 0 …".
// The VM reads what it receives and writes what it sends. The switch counts packets, not bytes.
func (p *procfs) packets() map[string]Packets {
	out := map[string]Packets{}
	files, _ := filepath.Glob(filepath.Join(p.root, "vmnet", "userif*"))
	for _, name := range files {
		raw, err := os.ReadFile(name)
		if err != nil {
			continue
		}
		fields := strings.Fields(string(raw))
		value := func(key string) string {
			if i := slices.Index(fields, key); i >= 0 && i+1 < len(fields) {
				return fields[i+1]
			}
			return ""
		}
		received, e1 := strconv.ParseUint(value("read"), 10, 64)
		sent, e2 := strconv.ParseUint(value("written"), 10, 64)
		if mac := strings.ToLower(value("mac")); mac != "" && e1 == nil && e2 == nil {
			sum := out[mac]
			out[mac] = Packets{sum.Received + received, sum.Sent + sent}
		}
	}
	return out
}
