package ctl

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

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
		return errors.New("需要管理员权限：请在“以管理员身份运行”的终端里执行")
	}
	if !on {
		w.run.Output("sc.exe", "stop", AdminServiceName)
		if out, err := w.run.Output("sc.exe", "delete", AdminServiceName); err != nil && !strings.Contains(out, "1060") {
			return fmt.Errorf("删除服务失败：%s", out)
		}
		return nil
	}
	if w.programFiles == "" {
		return errors.New("找不到 Program Files 目录")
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
	if err := copyFile(w.Paths().Binary, program); err != nil {
		return fmt.Errorf("复制程序失败：%w", err)
	}
	binPath := fmt.Sprintf(`"%s" admin-agent -user "%s" -panel-port %d`, program, w.user, port)
	verb := "config"
	if _, err := w.run.Output("sc.exe", "query", AdminServiceName); err != nil {
		verb = "create"
	}
	if out, err := w.run.Output("sc.exe", verb, AdminServiceName, "binPath=", binPath, "start=", "auto", "DisplayName=", "OwO! Host 防火墙管理"); err != nil {
		return fmt.Errorf("sc %s 失败：%s", verb, out)
	}
	if out, err := w.run.Output("sc.exe", "start", AdminServiceName); err != nil && !strings.Contains(out, "1056") {
		return fmt.Errorf("启动服务失败：%s", out)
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
		return errors.New("需要管理员权限：请在“以管理员身份运行”的终端里执行")
	}
	return services.SetAllowed(w.adminState(), names)
}

func (w *winTask) adminState() string { return filepath.Join(w.programData, "OwOHost", "admin-state") }
