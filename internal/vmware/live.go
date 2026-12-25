package vmware

import (
	"bufio"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"owohost/internal/inventory"
	"owohost/internal/vmx"
)

// The list does not ask vmrest about a running machine. Each such question connects vmrest to the
// machine, and Workstation 26.0.0's vmrest segfaults now and then as it drops that connection again,
// within seconds. Keeping the connection with --cnx-ttl is no way out: asked every few seconds,
// vmrest then never notices changes made elsewhere, and a question a machine asks while it powers off
// stays open.

// fromFiles fills in a running machine from what lies next to it, as vmrest would report it.
// false means something cannot be read here, so vmrest has to be asked.
func (c *Client) fromFiles(m *inventory.Machine, settings *vmx.File) bool {
	if settings == nil {
		return false
	}
	size, _ := settings.Get("memsize")
	memory, err := strconv.Atoi(size)
	if err != nil {
		return false
	}
	processors := 1
	if count, ok := settings.Get("numvcpus"); ok {
		if processors, err = strconv.Atoi(count); err != nil {
			return false
		}
	}
	paused, ok := c.pauses.read(filepath.Join(filepath.Dir(m.Path), "vmware.log"))
	if !ok {
		return false
	}
	m.CPU, m.Memory, m.Power = &processors, &memory, "poweredOn"
	if paused {
		m.Power = "paused"
	}
	return true
}

// vmrun logs "VMAutomation_Pause: pause = TRUE", vmrest "VigorVMAutomationPause: pause = TRUE".
const pauseMark = "Pause: pause = "

// pauseLogs remembers how far each vmware.log has been read, so that every look reads only what is new.
type pauseLogs struct {
	sync.Mutex
	seen map[string]pauseLog
}

type pauseLog struct {
	file   os.FileInfo
	offset int64
	paused bool
}

func (p *pauseLogs) read(name string) (paused, ok bool) {
	file, err := os.Open(name)
	if err != nil {
		return false, false
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return false, false
	}
	p.Lock()
	defer p.Unlock()
	state := p.seen[name]
	// Every power-on starts a new log.
	if state.file == nil || !os.SameFile(state.file, info) || info.Size() < state.offset {
		state = pauseLog{}
	}
	state.file = info
	if _, err := file.Seek(state.offset, io.SeekStart); err != nil {
		return false, false
	}
	for lines := bufio.NewReader(file); ; {
		line, err := lines.ReadString('\n')
		if err == io.EOF {
			break // an unfinished line is read again next time
		}
		if err != nil {
			return false, false
		}
		state.offset += int64(len(line))
		if _, value, found := strings.Cut(line, pauseMark); found {
			state.paused = strings.HasPrefix(value, "TRUE")
		}
	}
	if p.seen == nil {
		p.seen = map[string]pauseLog{}
	}
	p.seen[name] = state
	return state.paused, true
}
