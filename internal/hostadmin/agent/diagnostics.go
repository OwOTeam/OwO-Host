package agent

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"owohost/internal/diskhealth"
	"owohost/internal/hostadmin"
	"owohost/internal/services"
	"owohost/internal/sysevents"
	"owohost/internal/vmstats"
)

// Reading about the host that needs root: drives, the system log, and VM processes. Nothing here
// takes a name or path from the request.

// disks asks every drive smartctl finds. One that does not answer is listed without values.
func (a *Agent) disks(r *http.Request) (any, error) {
	report := diskhealth.Report{Disks: []diskhealth.Disk{}}
	if !a.Run.Has(a.Paths.Smartctl) {
		return report, nil
	}
	report.Installed = true
	ctx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
	defer cancel()
	// smartctl's exit status also reports old troubles, so only the output counts.
	out, _ := a.Run.Run(ctx, "", a.Paths.Smartctl, diskhealth.ScanArgs...)
	for _, device := range diskhealth.ParseScan(out) {
		one, stop := context.WithTimeout(ctx, 15*time.Second)
		out, _ := a.Run.Run(one, "", a.Paths.Smartctl, diskhealth.Args(device)...)
		stop()
		disk, err := diskhealth.Parse(device.Name, out)
		if err != nil {
			disk = diskhealth.Disk{Device: device.Name, Level: diskhealth.Unknown, Problems: []string{}}
		}
		report.Disks = append(report.Disks, disk)
	}
	return report, nil
}

func (a *Agent) events(r *http.Request) (any, error) {
	ctx, cancel := context.WithTimeout(r.Context(), time.Minute)
	defer cancel()
	if a.windows {
		out, err := a.run(ctx, time.Minute, "", "eventsFailed", "powershell.exe", "-NoProfile", "-NonInteractive", "-Command", sysevents.WindowsScript)
		if err != nil {
			return nil, err
		}
		report, err := sysevents.FromWindows(out)
		if err != nil {
			return nil, &hostadmin.Error{Status: http.StatusBadGateway, Code: "eventsFailed", Detail: err.Error()}
		}
		return report, nil
	}
	if !a.Run.Has("journalctl") {
		return nil, hostadmin.Fail(http.StatusConflict, "noJournal")
	}
	var outputs []string
	for _, query := range sysevents.JournalQueries {
		out, err := a.run(ctx, time.Minute, "", "eventsFailed", "journalctl", query...)
		if err != nil {
			return nil, err
		}
		outputs = append(outputs, out)
	}
	// This one fails when nothing matches.
	unclean, _ := a.Run.Run(ctx, "", "journalctl", sysevents.UncleanQuery...)
	return sysevents.FromJournal(outputs, unclean), nil
}

// vmio returns the disk counters of the VM processes by process number. The processes are
// set-user-ID, so the panel itself may not read them.
func (a *Agent) vmio(*http.Request) (any, error) {
	out := map[string]vmstats.Bytes{}
	entries, err := os.ReadDir(a.Paths.Proc)
	if err != nil {
		return nil, err
	}
	for _, e := range entries {
		if _, err := strconv.Atoi(e.Name()); err != nil {
			continue
		}
		dir := filepath.Join(a.Paths.Proc, e.Name())
		if comm, err := os.ReadFile(filepath.Join(dir, "comm")); err != nil || strings.TrimSpace(string(comm)) != "vmware-vmx" {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(dir, "io"))
		if err != nil {
			continue // it ended
		}
		var b vmstats.Bytes
		for line := range strings.Lines(string(raw)) {
			key, value, _ := strings.Cut(strings.TrimSpace(line), ": ")
			n, _ := strconv.ParseUint(value, 10, 64)
			switch key {
			case "read_bytes":
				b.Read = n
			case "write_bytes":
				b.Write = n
			}
		}
		out[e.Name()] = b
	}
	return out, nil
}

// serviceManager lists and controls the system's services: systemd, or the Windows one.
type serviceManager interface {
	list(ctx context.Context, a *Agent) ([]services.Service, error)
	act(ctx context.Context, a *Agent, name, action string) error
	logs(ctx context.Context, a *Agent, name string) (string, error)
}

func (a *Agent) system() string {
	if a.windows {
		return "windows"
	}
	return "linux"
}

// sameService compares service names; Windows ignores case in them.
func (a *Agent) sameService(x, y string) bool {
	return x == y || a.windows && strings.EqualFold(x, y)
}

func (a *Agent) serviceList(r *http.Request) (any, error) {
	allowed, err := services.Allowed(a.Paths.State)
	if err != nil {
		return nil, err
	}
	list, err := a.services.list(r.Context(), a)
	if err != nil {
		return nil, err
	}
	for i := range list {
		list[i].Allowed = slices.ContainsFunc(allowed, func(name string) bool { return a.sameService(name, list[i].Name) })
	}
	// Units that are not loaded do not show up, but the administrator named them, so they do here.
	for _, name := range allowed {
		if !slices.ContainsFunc(list, func(s services.Service) bool { return a.sameService(s.Name, name) }) {
			list = append(list, services.Service{Name: name, State: "stopped", Allowed: true})
		}
	}
	slices.SortFunc(list, func(x, y services.Service) int {
		return strings.Compare(strings.ToLower(x.Name), strings.ToLower(y.Name))
	})
	return map[string]any{"services": list, "logs": !a.windows}, nil
}

// allowedService returns the service of a request when root allowed the panel to control it.
func (a *Agent) allowedService(r *http.Request) (string, error) {
	name, err := services.Name(r.PathValue("name"), a.system())
	if err != nil {
		return "", hostadmin.Fail(http.StatusBadRequest, "name")
	}
	allowed, err := services.Allowed(a.Paths.State)
	if err != nil {
		return "", err
	}
	if !slices.ContainsFunc(allowed, func(one string) bool { return a.sameService(one, name) }) {
		return "", hostadmin.Fail(http.StatusForbidden, "notAllowed")
	}
	return name, nil
}

func (a *Agent) controlService(r *http.Request) (any, error) {
	var body struct{ Action string }
	if err := decode(r, &body); err != nil {
		return nil, err
	}
	name, err := a.allowedService(r)
	if err != nil {
		return nil, err
	}
	if !slices.Contains(services.Actions, body.Action) {
		return nil, hostadmin.Fail(http.StatusBadRequest, "invalid")
	}
	if err := a.services.act(r.Context(), a, name, body.Action); err != nil {
		return nil, err
	}
	return map[string]string{"name": name}, nil
}

func (a *Agent) serviceLogs(r *http.Request) (any, error) {
	name, err := a.allowedService(r)
	if err != nil {
		return nil, err
	}
	out, err := a.services.logs(r.Context(), a, name)
	if err != nil {
		return nil, err
	}
	return map[string]string{"logs": out}, nil
}

type systemd struct{}

func (systemd) list(ctx context.Context, a *Agent) ([]services.Service, error) {
	units, err := a.run(ctx, 20*time.Second, "", "servicesFailed", "systemctl", services.UnitArgs...)
	if err != nil {
		return nil, err
	}
	files, err := a.run(ctx, 20*time.Second, "", "servicesFailed", "systemctl", services.FileArgs...)
	if err != nil {
		return nil, err
	}
	list, err := services.FromSystemd(units, files)
	if err != nil {
		return nil, &hostadmin.Error{Status: http.StatusBadGateway, Code: "servicesFailed", Detail: err.Error()}
	}
	return list, nil
}

func (systemd) act(ctx context.Context, a *Agent, name, action string) error {
	_, err := a.run(ctx, 100*time.Second, "", "actionFailed", "systemctl", action, "--", name)
	return err
}

func (systemd) logs(ctx context.Context, a *Agent, name string) (string, error) {
	return a.run(ctx, 20*time.Second, "", "eventsFailed", "journalctl", "--no-pager", "-o", "short-iso", "-n", "100", "--unit="+name)
}

// defaultServices is the real service manager of this system.
func defaultServices() serviceManager {
	if runtime.GOOS == "windows" {
		return windowsServices()
	}
	return systemd{}
}
