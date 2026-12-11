package vmstats

import (
	"os"
	"path/filepath"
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

func (p *procfs) CPUTime(path string) (Reading, error) {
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

// read parses utime, stime and starttime from /proc/<pid>/stat.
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
	return Reading{float64(user+system) / p.tick, pid + ":" + fields[19]}, nil
}
