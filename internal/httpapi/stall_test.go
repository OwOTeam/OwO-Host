package httpapi

import (
	"bufio"
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"owohost/internal/connlimit"
	"owohost/internal/entry"
	"owohost/internal/images"
	"owohost/internal/inventory"
	"owohost/internal/journal"
	"owohost/internal/manage"
	"owohost/internal/power"
	"owohost/internal/terminal"

	"github.com/coder/websocket"
)

// echoShell sends back what is typed.
type echoShell struct {
	io.Reader
	io.WriteCloser
}

func (echoShell) Resize(int, int) error { return nil }

func newEchoShell() terminal.Session {
	r, w := io.Pipe()
	return echoShell{r, w}
}

// limited is a panel behind the limits it runs with, only shorter, and a signed-in client.
type limited struct {
	*httptest.Server
	client *http.Client
	token  string
	table  *terminal.Table
	images *images.Store
	change func() // makes the event stream send
}

const testStall = 300 * time.Millisecond

func newLimited(t *testing.T, http2 bool) *limited {
	t.Helper()
	gate, record, mux := testGate(), journal.Open(""), http.NewServeMux()
	l := &limited{table: terminal.NewTable(TerminalOwner(gate), ClosedFunc(record))}

	changed := make(chan struct{})
	l.change = func() { changed <- struct{}{} }
	registerSnapshot(mux, "/api/v1/host", func() (string, <-chan struct{}) { return "state", changed })

	machines := inventory.New("mock", consoleMachines{})
	machines.Refresh(context.Background())
	RegisterConsole(mux, &Console{Machines: machines, Consoles: fakeConsoles{"on": {vncServer(t, "Pa55word"), "Pa55word", ""}}, Record: record})
	RegisterTerminal(mux, &Terminal{Gate: gate, Table: l.table, Record: record})

	store, err := images.Open(filepath.Join(t.TempDir(), "images"))
	if err != nil {
		t.Fatal(err)
	}
	l.images = store
	driver := &fakeVMware{}
	RegisterManage(mux, machines, manage.New(driver, power.New(driver, nil), machines, store, ""), store, record)
	mux.Handle("GET /", http.FileServerFS(fstest.MapFS{"large.bin": {Data: make([]byte, 24<<20)}}))

	secured := Secure(mux, gate, noGroups(), entry.Off(), []string{"127.0.0.1"}, record)
	l.Server = httptest.NewUnstartedServer(connlimit.Stalls{Write: testStall, Read: testStall}.Handler(secured))
	l.Listener = connlimit.NewCounter(testStall).Listen(l.Listener)
	l.EnableHTTP2 = http2
	l.StartTLS()
	t.Cleanup(l.Close)

	l.client = l.Client()
	l.client.Jar, _ = cookiejar.New(nil)
	res, err := l.client.Post(l.URL+"/api/v1/login", "", strings.NewReader(signIn))
	if err != nil || res.StatusCode != 200 {
		t.Fatal("login", err)
	}
	if (res.ProtoMajor == 2) != http2 {
		t.Fatal("spoke", res.Proto)
	}
	res.Body.Close()
	l.token = res.Cookies()[0].Value
	return l
}

func (l *limited) socket(t *testing.T, path string) *websocket.Conn {
	t.Helper()
	// WebSockets are HTTP/1.1, also in a browser that speaks HTTP/2 otherwise.
	transport := l.client.Transport.(*http.Transport).Clone()
	transport.ForceAttemptHTTP2, transport.Protocols = false, new(http.Protocols)
	transport.Protocols.SetHTTP1(true)
	transport.TLSClientConfig.NextProtos = nil
	conn, _, err := websocket.Dial(t.Context(), "wss"+strings.TrimPrefix(l.URL, "https")+path,
		&websocket.DialOptions{HTTPClient: &http.Client{Transport: transport, Jar: l.client.Jar}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.CloseNow() })
	return conn
}

// What stays open for long outlives every stall as long as it has nothing to send, and a transfer
// as long as it moves.
func TestLongConnectionsOutliveTheStalls(t *testing.T) {
	for name, http2 := range map[string]bool{"http1": false, "http2": true} {
		t.Run(name, func(t *testing.T) {
			l := newLimited(t, http2)
			const quiet = 4 * testStall
			t.Run("group", func(t *testing.T) {
				t.Run("events", func(t *testing.T) {
					t.Parallel()
					res, err := l.client.Get(l.URL + "/api/v1/host/events")
					if err != nil {
						t.Fatal(err)
					}
					defer res.Body.Close()
					lines := bufio.NewReader(res.Body)
					for i := range 3 {
						if i > 0 {
							time.Sleep(quiet)
							l.change()
						}
						line, err := lines.ReadString('\n')
						if err != nil || line != "data: \"state\"\n" {
							t.Fatalf("event %d: %q %v", i, line, err)
						}
						lines.ReadString('\n')
					}
				})
				t.Run("console", func(t *testing.T) {
					t.Parallel()
					conn := websocket.NetConn(t.Context(), l.socket(t, "/api/v1/vms/on/console/ws"), websocket.MessageBinary)
					read := func(n int) string {
						buf := make([]byte, n)
						if _, err := io.ReadFull(conn, buf); err != nil {
							t.Fatal(err)
						}
						return string(buf)
					}
					version := read(12)
					io.WriteString(conn, version)
					read(2) // one security type: none
					conn.Write([]byte{1})
					read(4)
					conn.Write([]byte{1})
					if read(4) != "INIT" {
						t.Fatal("no console")
					}
					for range 2 {
						time.Sleep(quiet)
						io.WriteString(conn, "key")
						if read(3) != "key" {
							t.Fatal("the console does not answer")
						}
					}
				})
				t.Run("terminal", func(t *testing.T) {
					t.Parallel()
					id, err := l.table.Add(l.token, "127.0.0.1", "echo", newEchoShell())
					if err != nil {
						t.Fatal(err)
					}
					conn := l.socket(t, "/api/v1/terminal/sessions/"+id+"/io")
					for range 2 {
						time.Sleep(quiet)
						conn.Write(t.Context(), websocket.MessageBinary, []byte("key"))
						if _, data, err := conn.Read(t.Context()); err != nil || string(data) != "key" {
							t.Fatalf("%q %v", data, err)
						}
					}
				})
				t.Run("download", func(t *testing.T) {
					t.Parallel()
					res, err := l.client.Get(l.URL + "/large.bin")
					if err != nil {
						t.Fatal(err)
					}
					defer res.Body.Close()
					part := make([]byte, 1<<20)
					for i := range 24 {
						time.Sleep(testStall / 3)
						if _, err := io.ReadFull(res.Body, part); err != nil {
							t.Fatalf("cut in part %d: %v", i, err)
						}
					}
				})
				t.Run("upload", func(t *testing.T) {
					t.Parallel()
					r, w := io.Pipe()
					go func() {
						for range 24 {
							time.Sleep(testStall / 3)
							w.Write(bytes.Repeat([]byte("x"), 100<<10))
						}
						w.Close()
					}()
					req, _ := http.NewRequest("PUT", l.URL+"/api/v1/images/slow.iso", r)
					req.ContentLength = 24 * 100 << 10
					res, err := l.client.Do(req)
					if err != nil || res.StatusCode != 200 {
						t.Fatal(res, err)
					}
					res.Body.Close()
					if list, _ := l.images.List(); len(list) != 1 || list[0].Size != req.ContentLength {
						t.Fatal(list)
					}
				})
			})
		})
	}
}

// An upload that stops coming ends with a reason and leaves no file.
func TestAStalledUploadIsRemoved(t *testing.T) {
	for name, http2 := range map[string]bool{"http1": false, "http2": true} {
		t.Run(name, func(t *testing.T) {
			l := newLimited(t, http2)
			put := func(body io.Reader, size int64) string {
				t.Helper()
				ctx, cancel := context.WithTimeout(t.Context(), 20*testStall)
				defer cancel()
				req, _ := http.NewRequestWithContext(ctx, "PUT", l.URL+"/api/v1/images/a.iso", body)
				req.ContentLength = size
				res, err := l.client.Do(req)
				if err != nil {
					t.Fatal(err)
				}
				defer res.Body.Close()
				answer, _ := io.ReadAll(res.Body)
				return res.Status[:3] + " " + strings.TrimSpace(string(answer))
			}
			r, w := io.Pipe()
			defer w.Close()
			go w.Write(make([]byte, 1<<20))
			if got := put(r, 10<<20); got != `400 {"error":"stalled"}` {
				t.Fatal(got)
			}
			if files, err := os.ReadDir(l.images.Dir()); err != nil || len(files) != 0 {
				t.Fatal("the unfinished file is still there:", files, err)
			}
			usual := freeSpace
			freeSpace = func(context.Context, string) (uint64, bool) { return 3, true }
			got := put(strings.NewReader("data"), 4)
			freeSpace = usual
			if got != `507 {"error":"noSpace"}` {
				t.Fatal(got)
			}
			for range 3 {
				r, w := io.Pipe()
				defer w.Close()
				go l.images.Upload("other.iso", r, 1, 1, func() (uint64, bool) { return 1000, true })
				w.Write([]byte("x")) // returns once the upload runs
			}
			if got := put(strings.NewReader("data"), 4); got != `429 {"error":"tooManyUploads"}` {
				t.Fatal(got)
			}
		})
	}
}
