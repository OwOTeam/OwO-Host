package ctl

import (
	"context"
	"fmt"
	"io"
	"sync"
	"time"
)

// RestartCode is the exit status owohost uses to ask its supervisor for an immediate restart,
// for instance after it installed an update.
const RestartCode = 75

type ChildSpec struct {
	Name string
	Exe  string
	Args []string
	Env  []string // extra variables, NAME=value
	Dir  string
}

type Process interface {
	Wait() (exitCode int, err error)
	Kill() error
	PID() int
}

// Starter launches a child; both its output streams go to out.
type Starter func(spec ChildSpec, out io.Writer) (Process, error)

// Supervisor keeps its children running, restarting a child that stops, with a growing pause
// when it keeps failing. It exists for Windows, which has no systemd to do this.
type Supervisor struct {
	Specs   []ChildSpec
	Start   Starter
	Log     io.Writer
	Min     time.Duration
	Max     time.Duration
	Healthy time.Duration // a child that ran this long starts again with the short pause
	Sleep   func(ctx context.Context, d time.Duration)
	Now     func() time.Time
}

func (s *Supervisor) logf(format string, a ...any) {
	fmt.Fprintf(s.Log, "%s supervisor: %s\n", s.Now().Format("2006-01-02 15:04:05"), fmt.Sprintf(format, a...))
}

// Run blocks until ctx ends, then stops every child.
func (s *Supervisor) Run(ctx context.Context) {
	var wg sync.WaitGroup
	for _, spec := range s.Specs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			s.keep(ctx, spec)
		}()
	}
	wg.Wait()
}

func (s *Supervisor) keep(ctx context.Context, spec ChildSpec) {
	pause := s.Min
	for ctx.Err() == nil {
		began := s.Now()
		proc, err := s.Start(spec, s.Log)
		if err != nil {
			s.logf("%s did not start: %v", spec.Name, err)
		} else {
			s.logf("%s started (pid %d)", spec.Name, proc.PID())
			exited := make(chan int, 1)
			go func() {
				code, _ := proc.Wait()
				exited <- code
			}()
			select {
			case <-ctx.Done():
				proc.Kill()
				<-exited
				s.logf("%s stopped", spec.Name)
				return
			case code := <-exited:
				s.logf("%s exited with status %d", spec.Name, code)
				if code == RestartCode {
					pause = s.Min // the program may be new: earlier failures say nothing about it
					continue
				}
			}
		}
		if s.Now().Sub(began) >= s.Healthy {
			pause = s.Min
		}
		s.logf("restarting %s in %v", spec.Name, pause)
		s.Sleep(ctx, pause)
		pause = min(pause*2, s.Max)
	}
}
