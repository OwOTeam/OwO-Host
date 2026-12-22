package ctl

import (
	"fmt"
	"os"
	"owohost/internal/i18n"
	"path/filepath"
	"strings"

	"owohost/internal/adminfolder"
	"owohost/internal/services"
)

// AdminServiceName is the Windows service that changes Windows Firewall for the panel.
const AdminServiceName = "OwOHostAdmin"

// adminProgram is where the service's program goes: under Program Files, which an ordinary user
// cannot change, so the service cannot be used to run their code as SYSTEM.
func (w *winTask) adminProgram() string {
	return filepath.Join(w.programFiles, "OwOHost", "owohost-admin.exe")
}

// SetAdmin installs or removes the service. It needs an elevated owohostctl; the panel's user is the
// one running it, and only that user (with SYSTEM and Administrators) may reach the service.
func (w *winTask) SetAdmin(on bool) error {
	if w.elevated == nil || !w.elevated() {
		return i18n.Errorf("administrator rights are needed: run this in a terminal opened with \"Run as administrator\"")
	}
	if !on {
		w.run.Output("sc.exe", "stop", AdminServiceName)
		if out, err := w.run.Output("sc.exe", "delete", AdminServiceName); err != nil && !strings.Contains(out, "1060") {
			return i18n.Errorf("deleting the service failed: %s", out)
		}
		return nil
	}
	if w.programFiles == "" {
		return i18n.Errorf("cannot find the Program Files directory")
	}
	// The service checks its folder too, but nobody would see its message.
	if err := adminfolder.Protect(w.adminState(), ""); err != nil {
		return err
	}
	port := 8780
	if c, err := w.Load(); err == nil && c.ListenPort() > 0 {
		port = c.ListenPort()
	}
	// A running service holds its program open; stop it before replacing the file.
	w.run.Output("sc.exe", "stop", AdminServiceName)
	program := w.adminProgram()
	if err := os.MkdirAll(filepath.Dir(program), 0o755); err != nil {
		return err
	}
	if err := w.soon(func() error { return copyFile(w.Paths().Binary, program) }); err != nil {
		return i18n.Errorf("copying the program failed: %w", err)
	}
	binPath := fmt.Sprintf(`"%s" admin-agent -user "%s" -panel-port %d`, program, w.user, port)
	verb := "config"
	if _, err := w.run.Output("sc.exe", "query", AdminServiceName); err != nil {
		verb = "create"
	}
	if out, err := w.run.Output("sc.exe", verb, AdminServiceName, "binPath=", binPath, "start=", "auto", "DisplayName=", i18n.T("OwO! Host firewall management")); err != nil {
		return i18n.Errorf("sc %s failed: %s", verb, out)
	}
	if out, err := w.run.Output("sc.exe", "start", AdminServiceName); err != nil && !strings.Contains(out, "1056") {
		return i18n.Errorf("starting the service failed: %s", out)
	}
	return nil
}

// AdminEnabled reports whether the service is installed and set to start automatically.
func (w *winTask) AdminEnabled() bool {
	out, err := w.run.Output("sc.exe", "qc", AdminServiceName)
	return err == nil && strings.Contains(out, "AUTO_START")
}

// AllowedServices are the Windows services the panel may start and stop. The list lives in the
// helper's folder, which only administrators may open.
func (w *winTask) AllowedServices() ([]string, error) { return services.Allowed(w.adminState()) }

func (w *winTask) SetAllowedServices(names []string) error {
	if w.elevated == nil || !w.elevated() {
		return i18n.Errorf("administrator rights are needed: run this in a terminal opened with \"Run as administrator\"")
	}
	// This may run before the service ever did, so the folder is made and checked the same way.
	if err := adminfolder.Protect(w.adminState(), ""); err != nil {
		return err
	}
	return services.SetAllowed(w.adminState(), names)
}

func (w *winTask) adminState() string { return filepath.Join(w.programData, "OwOHost", "admin-state") }
