// Package services is the list of system services and which of them the panel may control. Only root
// on the host decides that, with `owohostctl services`; the panel can read the choice but not change it.
package services

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// Service is one system service.
type Service struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	State       string `json:"state"`   // "running", "done" (ran and ended well), "failed", "changing" or "stopped"
	Start       string `json:"start"`   // "auto", "manual", "disabled" or ""
	Allowed     bool   `json:"allowed"` // the panel may start and stop it
}

// Actions the panel offers.
var Actions = []string{"start", "stop", "restart"}

const fileName = "services.json"

var ErrName = errors.New("service name is not valid")

var (
	linuxName   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9:_.@\\-]{0,200}$`)
	windowsName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9 _.$()+-]{0,200}$`)
)

// Name checks a service name and completes it: "nginx" is "nginx.service" on Linux. The panel's own
// services are refused; stopping owohost-guests, for one, shuts down every virtual machine.
func Name(name, system string) (string, error) {
	name = strings.TrimSpace(name)
	valid := windowsName
	if system != "windows" {
		valid = linuxName
		if !strings.HasSuffix(name, ".service") {
			name += ".service"
		}
	}
	if !valid.MatchString(name) || strings.HasPrefix(strings.ToLower(name), "owohost") {
		return "", ErrName
	}
	return name, nil
}

// Allowed reads the services the panel may control from the helper's state directory.
func Allowed(dir string) ([]string, error) {
	data, err := os.ReadFile(filepath.Join(dir, fileName))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var names []string
	return names, json.Unmarshal(data, &names)
}

// SetAllowed replaces the list.
func SetAllowed(dir string, names []string) error {
	slices.Sort(names)
	data, err := json.MarshalIndent(slices.Compact(names), "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	temp := filepath.Join(dir, fileName+".tmp")
	if err := os.WriteFile(temp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(temp, filepath.Join(dir, fileName))
}

// UnitArgs and FileArgs are the systemctl arguments whose outputs FromSystemd reads.
var (
	UnitArgs = []string{"list-units", "--type=service", "--all", "--output=json", "--no-pager"}
	FileArgs = []string{"list-unit-files", "--type=service", "--output=json", "--no-pager"}
)

// FromSystemd builds the list from systemctl's loaded units and installed unit files.
func FromSystemd(units, files string) ([]Service, error) {
	var loaded []struct{ Unit, Load, Active, Sub, Description string }
	if err := json.Unmarshal([]byte(units), &loaded); err != nil {
		return nil, err
	}
	var installed []struct {
		File  string `json:"unit_file"`
		State string `json:"state"`
	}
	if err := json.Unmarshal([]byte(files), &installed); err != nil {
		return nil, err
	}
	start := map[string]string{}
	for _, f := range installed {
		switch f.State {
		case "enabled", "enabled-runtime", "generated":
			start[f.File] = "auto"
		case "disabled", "indirect":
			start[f.File] = "manual"
		case "masked", "masked-runtime":
			start[f.File] = "disabled"
		}
	}
	var out []Service
	for _, u := range loaded {
		if u.Load == "not-found" { // only named by another unit
			continue
		}
		out = append(out, Service{Name: u.Unit, Description: u.Description, State: state(u.Active, u.Sub), Start: start[u.Unit]})
	}
	return out, nil
}

func state(active, sub string) string {
	switch {
	case active == "failed":
		return "failed"
	case active == "activating" || active == "deactivating" || active == "reloading":
		return "changing"
	case active == "active" && sub == "exited":
		return "done"
	case active == "active":
		return "running"
	}
	return "stopped"
}
