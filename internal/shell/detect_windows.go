package shell

import (
	"os"
	"os/exec"
	"owohost/internal/i18n"
	"path/filepath"
)

// Detect lists PowerShell 7, Windows PowerShell, Command Prompt and WSL where they exist.
func Detect() []Program {
	system := filepath.Join(os.Getenv("SystemRoot"), "System32")
	candidates := []Program{
		{ID: "local:pwsh", Name: "PowerShell 7", Path: "pwsh.exe", Args: []string{"-NoLogo"}},
		{ID: "local:powershell", Name: "Windows PowerShell", Path: filepath.Join(system, `WindowsPowerShell\v1.0\powershell.exe`), Args: []string{"-NoLogo"}},
		{ID: "local:cmd", Name: i18n.T("Command Prompt"), Path: filepath.Join(system, "cmd.exe")},
		{ID: "local:wsl", Name: "WSL", Path: filepath.Join(system, "wsl.exe")},
	}
	var found []Program
	for _, p := range candidates {
		if !filepath.IsAbs(p.Path) {
			path, err := exec.LookPath(p.Path)
			if err != nil {
				continue
			}
			p.Path = path
		}
		if executable(p.Path) {
			found = append(found, p)
		}
	}
	return found
}
