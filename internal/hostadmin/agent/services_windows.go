package agent

import (
	"context"
	"errors"
	"net/http"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"

	"owohost/internal/hostadmin"
	"owohost/internal/services"
)

func windowsServices() serviceManager { return scm{} }

// scm is the Windows service control manager.
type scm struct{}

func failed(code string, err error) error {
	return &hostadmin.Error{Status: http.StatusBadGateway, Code: code, Detail: err.Error()}
}

func (scm) list(context.Context, *Agent) ([]services.Service, error) {
	m, err := mgr.Connect()
	if err != nil {
		return nil, failed("servicesFailed", err)
	}
	defer m.Disconnect()
	names, err := m.ListServices()
	if err != nil {
		return nil, failed("servicesFailed", err)
	}
	var out []services.Service
	for _, name := range names {
		s, err := m.OpenService(name)
		if err != nil {
			continue // a few protected services may not be opened even by SYSTEM
		}
		one := services.Service{Name: name, State: "stopped"}
		if c, err := s.Config(); err == nil {
			one.Description = c.DisplayName
			one.Start = map[uint32]string{mgr.StartAutomatic: "auto", mgr.StartManual: "manual", mgr.StartDisabled: "disabled"}[c.StartType]
		}
		if st, err := s.Query(); err == nil {
			switch st.State {
			case svc.Running:
				one.State = "running"
			case svc.StartPending, svc.StopPending, svc.ContinuePending, svc.PausePending:
				one.State = "changing"
			case svc.Stopped:
				if st.Win32ExitCode != 0 && st.Win32ExitCode != uint32(windows.ERROR_SERVICE_NEVER_STARTED) {
					one.State = "failed"
				}
			}
		}
		s.Close()
		out = append(out, one)
	}
	return out, nil
}

func (scm) act(ctx context.Context, _ *Agent, name, action string) error {
	m, err := mgr.Connect()
	if err != nil {
		return failed("actionFailed", err)
	}
	defer m.Disconnect()
	s, err := m.OpenService(name)
	if err != nil {
		return failed("actionFailed", err)
	}
	defer s.Close()
	if action != "start" {
		if _, err := s.Control(svc.Stop); err != nil && !errors.Is(err, windows.ERROR_SERVICE_NOT_ACTIVE) {
			return failed("actionFailed", err)
		}
		if err := reach(ctx, s, svc.Stopped); err != nil {
			return failed("actionFailed", err)
		}
	}
	if action != "stop" {
		if err := s.Start(); err != nil && !errors.Is(err, windows.ERROR_SERVICE_ALREADY_RUNNING) {
			return failed("actionFailed", err)
		}
		if err := reach(ctx, s, svc.Running); err != nil {
			return failed("actionFailed", err)
		}
	}
	return nil
}

// reach waits up to 60 seconds for a state.
func reach(ctx context.Context, s *mgr.Service, want svc.State) error {
	deadline := time.Now().Add(time.Minute)
	for {
		st, err := s.Query()
		if err != nil {
			return err
		}
		if st.State == want {
			return nil
		}
		if want == svc.Running && st.State == svc.Stopped {
			return errors.New("the service stopped again")
		}
		if time.Now().After(deadline) {
			return errors.New("the service did not answer in time")
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(300 * time.Millisecond):
		}
	}
}

func (scm) logs(context.Context, *Agent, string) (string, error) {
	return "", hostadmin.Fail(http.StatusNotFound, "unsupported")
}
