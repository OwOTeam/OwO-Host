package agent

import (
	"context"
	"net"
	"net/http"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// slowApt stands in for a host whose apt takes until release is closed.
type slowApt struct {
	mu      sync.Mutex
	calls   []string
	started chan struct{}
	release chan struct{}
	ended   chan struct{} // closed when the job's context ended before release
	units   string        // what systemctl lists as running
	direct  bool          // no systemd-run
}

func newSlowApt() *slowApt {
	return &slowApt{started: make(chan struct{}, 9), release: make(chan struct{}), ended: make(chan struct{})}
}

func (s *slowApt) Run(ctx context.Context, _, name string, args ...string) (string, error) {
	line := name + " " + strings.Join(args, " ")
	s.mu.Lock()
	s.calls = append(s.calls, line)
	s.mu.Unlock()
	switch {
	case name == "systemctl" && args[0] == "list-units":
		return s.units, nil
	case strings.Contains(line, "apt-get"):
		s.started <- struct{}{}
		select {
		case <-s.release:
		case <-ctx.Done():
			close(s.ended)
			return "", ctx.Err()
		}
	}
	return "", nil
}

func (s *slowApt) Has(name string) bool {
	return name == "apt-get" || name == "systemd-run" && !s.direct
}

func (s *slowApt) seen() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.calls)
}

const install = "/v1/components/dnsmasq/install"

func TestPackageJobsRunApartFromOtherChanges(t *testing.T) {
	a, _, _ := newAgent(t)
	s := newSlowApt()
	a.Run = s
	first := make(chan int, 1)
	go func() { code, _ := call(t, a, "POST", install, ""); first <- code }()
	<-s.started
	// Another change is not held up; a second package job is refused.
	other := make(chan int, 1)
	go func() { code, _ := call(t, a, "POST", "/v1/accounts/groups", `{"name":"ops"}`); other <- code }()
	select {
	case code := <-other:
		if code != 200 {
			t.Fatal(code)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("a package job holds up every other change")
	}
	for _, path := range []string{install, "/v1/cleanup/aptCache", "/v1/cleanup/autoremove", "/v1/cockpit/install"} {
		if code, answer := call(t, a, "POST", path, ""); code != 409 || answer["error"] != "packagesBusy" {
			t.Fatalf("%s: %d %v", path, code, answer)
		}
	}
	close(s.release)
	if code := <-first; code != 200 {
		t.Fatal(code)
	}
	unit := "--quiet --wait --collect --unit=owohost-apt-"
	property := " --setenv=LC_ALL=C --setenv=DEBIAN_FRONTEND=noninteractive --property=StandardOutput=file:" + filepath.Join(a.Paths.State, "apt.log") + " --property=KillMode=process --property=TimeoutStopSec=900 apt-get "
	for _, want := range []string{"systemd-run " + unit + "update" + property + "update", "systemd-run " + unit + "install" + property + "install -y --no-install-recommends dnsmasq-base"} {
		if !slices.Contains(s.seen(), want) {
			t.Fatalf("want %s\nran %v", want, s.seen())
		}
	}
	if code, answer := call(t, a, "POST", "/v1/cleanup/aptCache", ""); code != 200 {
		t.Fatalf("free again: %d %v", code, answer)
	}
	// One that outlived a restart of the helper counts too.
	s.units = "owohost-apt-install.service loaded active running\n"
	if code, answer := call(t, a, "POST", install, ""); code != 409 || answer["error"] != "packagesBusy" {
		t.Fatalf("%d %v", code, answer)
	}
}

func TestAPackageJobOutlastsTheWait(t *testing.T) {
	for _, direct := range []bool{false, true} {
		a, _, _ := newAgent(t)
		s := newSlowApt()
		a.Run, s.direct, a.packageWait = s, direct, 50*time.Millisecond
		if code, answer := call(t, a, "POST", install, ""); code != 409 || answer["error"] != "packagesBusy" {
			t.Fatalf("%d %v", code, answer)
		}
		select {
		case <-s.ended:
			t.Fatal("apt was ended halfway")
		case <-time.After(100 * time.Millisecond):
		}
		close(s.release)
		for i := 0; !slices.ContainsFunc(s.seen(), func(c string) bool { return strings.Contains(c, "install -y") }); i++ {
			if i > 100 {
				t.Fatalf("the rest did not run: %v", s.seen())
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
}

// Stopping the helper waits for a running change, but not for a package job in its own unit.
func TestServeWaitsForRunningChanges(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("listens on a Unix socket")
	}
	a, _, _ := newAgent(t)
	s := newSlowApt()
	a.Run = s
	defer close(s.release)
	ln, err := net.Listen("unix", filepath.Join(t.TempDir(), "s"))
	if err != nil {
		t.Fatal(err)
	}
	client := http.Client{Transport: &http.Transport{DialContext: func(context.Context, string, string) (net.Conn, error) {
		return net.Dial("unix", ln.Addr().String())
	}}}
	post := func(path, body string) <-chan int {
		code := make(chan int, 1)
		go func() {
			res, err := client.Post("http://helper"+path, "application/json", strings.NewReader(body))
			if err != nil {
				code <- 0
				return
			}
			res.Body.Close()
			code <- res.StatusCode
		}()
		return code
	}
	ctx, stop := context.WithCancel(t.Context())
	served := make(chan error, 1)
	go func() { served <- a.Serve(ctx, ln) }()
	job := post(install, "")
	<-s.started
	a.mu.Lock() // a change that takes its time
	change := post("/v1/accounts/groups", `{"name":"ops"}`)
	time.Sleep(100 * time.Millisecond)
	stop()
	if code := <-job; code != 409 {
		t.Fatalf("the package job goes on by itself: %d", code)
	}
	select {
	case <-served:
		t.Fatal("stopped with a change still running")
	case <-time.After(200 * time.Millisecond):
	}
	a.mu.Unlock()
	if code := <-change; code != 200 {
		t.Fatalf("the change was cut off: %d", code)
	}
	if err := <-served; err != nil {
		t.Fatal(err)
	}
}
