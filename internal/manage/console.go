package manage

import (
	"crypto/rand"
	"log/slog"
	"net"
	"strconv"

	"owohost/internal/vmx"
)

// Console ports: 5900 is left to a VNC server of the host itself.
const firstConsolePort, lastConsolePort = 5901, 5999

// Console is where the panel reaches a machine's console. Codes: notFound, consoleOff, unavailable.
func (s *Service) Console(id string) (port int, password, code string) {
	m, ok := s.find(id)
	if !ok {
		return 0, "", "notFound"
	}
	f, err := readVMX(m.Path)
	if err != nil {
		slog.Warn("read vmx", "vm", m.Name, "error", err)
		return 0, "", "unavailable"
	}
	on, port, password := f.Console()
	if !on || port == 0 {
		return 0, "", "consoleOff"
	}
	return port, password, ""
}

// ConsolePointer reports whether the machine has the mouse its console needs.
func (s *Service) ConsolePointer(id string) bool {
	m, ok := s.find(id)
	if !ok {
		return false
	}
	f, err := readVMX(m.Path)
	return err == nil && f.ConsolePointer()
}

// consoleAddress gives a machine whose console is on a port that no other machine uses, and a
// password; self is its id, "" for a new one. A port and password it already has stay as they are.
// A console that had no password is being set up now, and gets its mouse as well.
func (s *Service) consoleAddress(f *vmx.File, self string) string {
	on, port, password := f.Console()
	if !on {
		return ""
	}
	used := s.consolePorts(self)
	if port < firstConsolePort || port > lastConsolePort || used[port] {
		port = 0
		for p := firstConsolePort; p <= lastConsolePort && port == 0; p++ {
			if !used[p] && listenable(p) {
				port = p
			}
		}
		if port == 0 {
			return "noConsolePort"
		}
	}
	fresh := password == ""
	if fresh {
		// VNC authentication uses 8 characters at most; rand.Text is base32, 5 bits each.
		password = rand.Text()[:8]
	}
	err := f.SetConsole(port, password)
	if err == nil && fresh {
		err = f.SetConsolePointer()
	}
	return writeCode(err)
}

// consolePorts are the console ports of every machine but one. A .vmx that cannot be read uses none.
func (s *Service) consolePorts(except string) map[int]bool {
	used := map[int]bool{}
	for _, m := range s.machines.Snapshot().Machines {
		if m.ID == except {
			continue
		}
		if f, err := readVMX(m.Path); err == nil {
			if on, port, _ := f.Console(); on {
				used[port] = true
			}
		}
	}
	return used
}

// listenable reports whether nothing else on the host listens on the loopback port.
func listenable(port int) bool {
	l, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(port))
	if err != nil {
		return false
	}
	l.Close()
	return true
}
