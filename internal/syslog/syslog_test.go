package syslog

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"
	"time"
)

func line(us int64, ident, msg string) string {
	return `{"__REALTIME_TIMESTAMP":"` + itoa(us) + `","PRIORITY":"6","SYSLOG_IDENTIFIER":"` + ident + `","MESSAGE":"` + msg + `"}`
}
func itoa(n int64) string { return strconv.FormatInt(n, 10) }

func TestJournalAndSSH(t *testing.T) {
	out := strings.Join([]string{
		line(1, "sshd-session", "Accepted publickey for hanskijay from 192.168.0.10 port 56296 ssh2: ED25519 SHA256:abc"),
		line(2, "sshd-session", "Invalid user admin from 203.0.113.9 port 40000"),
		line(3, "sshd-session", "Failed password for invalid user admin from 203.0.113.9 port 40000 ssh2"),
		line(4, "sshd-session", "Failed password for root from 203.0.113.9 port 40002 ssh2"),
		line(5, "sshd-session", "Connection closed by authenticating user root 198.51.100.4 port 5000 [preauth]"),
		line(6, "sshd-session", "Disconnected from user hanskijay 192.168.0.10 port 56296"),
		line(7, "sshd-session", "Server listening on 0.0.0.0 port 2045."),
		`not json`,
		`{"__REALTIME_TIMESTAMP":"8","PRIORITY":"3","_SYSTEMD_UNIT":"x.service","MESSAGE":[104,105,255]}`,
	}, "\n")
	entries := ParseJournal(out)
	if len(entries) != 8 || entries[7].Message != "hi?" || entries[7].Source != "x.service" || entries[7].Priority != 3 {
		t.Fatalf("%+v", entries[7])
	}
	r := SSH(entries)
	// Accepted+disconnected (one connection), invalid user+failed password (one attempt), failed
	// root; "closed [preauth]" never reached a password and is not listed.
	if len(r.Connections) != 3 || r.Accepted != 1 || r.Failed != 2 {
		t.Fatalf("%+v", r)
	}
	c := r.Connections[2]
	if c.User != "hanskijay" || c.IP != "192.168.0.10" || c.Method != "publickey" || c.Start == nil || c.End == nil || c.End.Sub(*c.Start) != 5*time.Microsecond || c.Failed {
		t.Fatalf("the connection: %+v", c)
	}
	if f := r.Connections[1]; !f.Failed || f.User != "admin" || f.Method != "password" {
		t.Fatalf("invalid user and its failed password are one attempt: %+v", f)
	}
	if f := r.Connections[0]; !f.Failed || f.User != "root" {
		t.Fatalf("failed root: %+v", f)
	}
	if len(r.TopIPs) != 1 || r.TopIPs[0].IP != "203.0.113.9" || r.TopIPs[0].Failed != 2 {
		t.Fatalf("top: %+v", r.TopIPs)
	}
}

// A disconnect without its login began before the period; a login without one is still open;
// two logins from one address are told apart by their port.
func TestSSHConnectionsAcrossThePeriod(t *testing.T) {
	r := SSH(ParseJournal(strings.Join([]string{
		line(1, "sshd-session", "Disconnected from user alice 10.0.0.2 port 4000"),
		line(2, "sshd-session", "Accepted password for bob from 10.0.0.3 port 5000 ssh2"),
		line(3, "sshd-session", "Accepted publickey for bob from 10.0.0.3 port 5001 ssh2"),
		line(4, "sshd-session", "Disconnected from user bob 10.0.0.3 port 5000"),
	}, "\n")))
	if len(r.Connections) != 3 {
		t.Fatalf("%+v", r.Connections)
	}
	if c := r.Connections[0]; c.Method != "publickey" || c.End != nil {
		t.Fatalf("open: %+v", c)
	}
	if c := r.Connections[1]; c.Method != "password" || c.End == nil {
		t.Fatalf("closed by its port: %+v", c)
	}
	if c := r.Connections[2]; c.User != "alice" || c.Start != nil || c.End == nil {
		t.Fatalf("began before: %+v", c)
	}
}

func TestSudoAndSessions(t *testing.T) {
	entries := ParseJournal(strings.Join([]string{
		line(1, "sudo", "hanskijay : TTY=pts/0 ; PWD=/home/hanskijay ; USER=root ; COMMAND=/usr/bin/apt-get clean"),
		line(2, "sudo", "pam_unix(sudo:auth): authentication failure; logname=hanskijay uid=1000 euid=0 tty=/dev/pts/0 ruser=hanskijay rhost=  user=hanskijay"),
		line(3, "sudo", "    alice : user NOT in sudoers ; TTY=pts/1 ; PWD=/home/alice ; USER=root ; COMMAND=/bin/bash"),
		line(4, "sudo", "pam_unix(sudo:session): session opened for user root(uid=0) by hanskijay(uid=1000)"),
		line(5, "systemd-logind", "New session 12 of user hanskijay."),
		line(6, "systemd-logind", "Removed session 12."),
	}, "\n"))
	s := Sudo(entries)
	if len(s) != 3 || s[2].Command != "/usr/bin/apt-get clean" || s[2].As != "root" || s[2].Denied {
		t.Fatalf("%+v", s)
	}
	if !s[0].Denied || s[0].User != "alice" || s[0].Reason != "user NOT in sudoers" || !s[1].Denied {
		t.Fatalf("%+v", s[:2])
	}
	sessions := Sessions(entries)
	if len(sessions) != 1 || sessions[0].ID != "12" || sessions[0].User != "hanskijay" || sessions[0].Start == nil || sessions[0].End == nil {
		t.Fatalf("%+v", sessions)
	}
}

// Ends without a start began before the period; starts without an end are still open.
func TestSessionSpans(t *testing.T) {
	spans := Sessions(ParseJournal(strings.Join([]string{
		line(1, "systemd-logind", "Removed session 3."),
		line(2, "systemd-logind", "New session 4 of user alice."),
		line(3, "systemd-logind", "New session 5 of user bob."),
		line(4, "systemd-logind", "Removed session 4."),
	}, "\n")))
	if len(spans) != 3 {
		t.Fatalf("%+v", spans)
	}
	if s := spans[0]; s.ID != "5" || s.End != nil || s.Start == nil {
		t.Fatalf("open: %+v", s)
	}
	if s := spans[1]; s.ID != "4" || s.User != "alice" || s.End == nil {
		t.Fatalf("closed: %+v", s)
	}
	if s := spans[2]; s.ID != "3" || s.Start != nil || s.End == nil {
		t.Fatalf("began before: %+v", s)
	}
}

func TestPackagesAndBoots(t *testing.T) {
	history := `
Start-Date: 2026-12-17  02:53:10
Commandline: apt-get install -y libegl1 libglx0
Requested-By: hanskijay (1000)
Install: libegl1:amd64 (1.7.0-1+b2), libglvnd0:amd64 (1.7.0-1+b2, automatic)
Upgrade: libc6:amd64 (2.41-12+deb13u5, 2.41-12+deb13u6)
End-Date: 2026-12-17  02:53:20

Start-Date: 2026-12-18  00:40:00
Commandline: apt-get --yes --purge autoremove
Purge: linux-image-6.12.100-amd64:amd64 (6.12.100-1)
End-Date: 2026-12-18  00:40:30
`
	zone := time.FixedZone("CET", 3600)
	list := Packages(history, zone)
	if len(list) != 2 || list[0].Remove[0] != "linux-image-6.12.100-amd64 6.12.100-1" || list[1].RequestedBy != "hanskijay (1000)" {
		t.Fatalf("%+v", list)
	}
	if strings.Join(list[1].Install, ",") != "libegl1 1.7.0-1+b2,libglvnd0 1.7.0-1+b2" || list[1].Upgrade[0] != "libc6 2.41-12+deb13u6" {
		t.Fatalf("%+v", list[1])
	}
	if !list[1].At.Equal(time.Date(2026, 12, 17, 1, 53, 10, 0, time.UTC)) {
		t.Fatalf("time %v", list[1].At)
	}
	boots := Boots(`[{"index":-1,"boot_id":"a","first_entry":1000000,"last_entry":2000000},{"index":0,"boot_id":"b","first_entry":3000000,"last_entry":4000000}]`)
	if len(boots) != 2 || boots[0].Index != 0 || boots[1].Last.Unix() != 2 {
		t.Fatalf("%+v", boots)
	}
}

// A wrong password takes the command of sudo's next line for that user, whether the retry worked
// or sudo gave up; sudo's own "incorrect password attempts" line is then not listed twice.
func TestSudoFailureNamesTheCommand(t *testing.T) {
	fail := "pam_unix(sudo:auth): authentication failure; logname=hanskijay uid=1000 euid=0 tty=/dev/pts/0 ruser=hanskijay rhost=  user=hanskijay"
	s := Sudo(ParseJournal(strings.Join([]string{
		line(1_000_000, "sudo", fail),
		line(5_000_000, "sudo", "hanskijay : TTY=pts/0 ; PWD=/home/hanskijay ; USER=root ; COMMAND=/usr/bin/bash switch.sh"),
		line(10_000_000, "sudo", fail),
		line(12_000_000, "sudo", fail),
		line(14_000_000, "sudo", "hanskijay : 2 incorrect password attempts ; TTY=pts/0 ; PWD=/home/hanskijay ; USER=root ; COMMAND=/usr/bin/apt-get upgrade"),
		line(900_000_000, "sudo", fail),
	}, "\n")))
	if len(s) != 5 {
		t.Fatalf("%+v", s)
	}
	// Newest first: the last failure has nothing after it.
	if s[0].Command != "" || !s[0].Denied {
		t.Fatalf("alone: %+v", s[0])
	}
	if s[1].Command != "/usr/bin/apt-get upgrade" || s[1].RetryOK || s[2].Command != "/usr/bin/apt-get upgrade" {
		t.Fatalf("gave up: %+v %+v", s[1], s[2])
	}
	if s[3].Command != "/usr/bin/bash switch.sh" || s[3].Denied {
		t.Fatalf("the run: %+v", s[3])
	}
	if s[4].Command != "/usr/bin/bash switch.sh" || !s[4].RetryOK || s[4].As != "root" {
		t.Fatalf("typo then success: %+v", s[4])
	}
}

// No matching lines is an empty list, not JSON null, which the page cannot list.
func TestEmptyJournalIsAnEmptyList(t *testing.T) {
	data, _ := json.Marshal(ParseJournal(""))
	if string(data) != "[]" {
		t.Fatalf("%s", data)
	}
}

// A session or connection that began in an earlier boot and never ended was cut off by that
// boot's shutdown; one in the running boot is still open.
func TestShutdownEndsWhatARebootCutOff(t *testing.T) {
	at := func(h int) *time.Time { v := time.Date(2026, 12, 17, h, 0, 0, 0, time.UTC); return &v }
	later := at(23).Add(time.Minute)
	boots := []Boot{{Index: 0, First: *at(23), Last: at(23).Add(time.Hour)}, {Index: -1, First: *at(1), Last: *at(22)}}
	spans := []Span{{ID: "1", Start: at(5)}, {ID: "2", Start: &later}, {ID: "3", Start: at(4), End: at(6)}}
	EndSpansAtShutdown(spans, boots)
	if !spans[0].Shutdown || !spans[0].End.Equal(*at(22)) || spans[1].End != nil || spans[1].Shutdown || spans[2].Shutdown {
		t.Fatalf("%+v", spans)
	}
	r := SSHReport{Connections: []Connection{{Start: at(2)}, {Start: nil}}}
	EndConnectionsAtShutdown(&r, boots)
	if !r.Connections[0].Shutdown || r.Connections[1].End != nil {
		t.Fatalf("%+v", r.Connections)
	}
	EndSpansAtShutdown([]Span{{Start: at(5)}}, nil) // no boot list: nothing is closed
}

// Anyone can try any user name, without a login: it must neither put another address on the page
// nor hide the attempt.
func TestAUserNameCannotForgeTheAddress(t *testing.T) {
	names := []string{"x from 8.8.8.8 port 22", "x from 8.8.8.8 port 22 ssh2", "a b", ""}
	var lines []string
	for i, name := range names {
		port := strconv.Itoa(5000 + i)
		lines = append(lines,
			line(int64(10*i+1), "sshd", "Invalid user "+name+" from 6.6.6.6 port "+port),
			line(int64(10*i+2), "sshd", "Failed password for invalid user "+name+" from 6.6.6.6 port "+port+" ssh2"))
	}
	lines = append(lines, line(100, "sshd", "Failed publickey for root from 6.6.6.6 port 6000 ssh2: ED25519 SHA256:abc"))
	r := SSH(ParseJournal(strings.Join(lines, "\n")))
	if r.Failed != len(names)+1 || len(r.Connections) != r.Failed || len(r.TopIPs) != 1 || r.TopIPs[0].IP != "6.6.6.6" || r.TopIPs[0].Failed != r.Failed {
		t.Fatalf("%+v", r)
	}
	if c := r.Connections[2]; c.User != "a b" || c.IP != "6.6.6.6" || c.Method != "password" {
		t.Fatalf("%+v", c)
	}
}

// journalctl leaves out fields over 4096 bytes and lists a field an entry has twice; neither may
// hide the entry.
func TestLongAndRepeatedFields(t *testing.T) {
	got := ParseJournal(strings.Join([]string{
		`{"__REALTIME_TIMESTAMP":"1","PRIORITY":"3","SYSLOG_IDENTIFIER":"app","MESSAGE":null}`,
		`{"__REALTIME_TIMESTAMP":"2","PRIORITY":["2","7"],"SYSLOG_IDENTIFIER":["app","other"],"MESSAGE":["first","second"]}`,
		`{"__REALTIME_TIMESTAMP":"3","PRIORITY":"3","SYSLOG_IDENTIFIER":"app","MESSAGE":[[104,105],"second"]}`,
		`{"__REALTIME_TIMESTAMP":"4","PRIORITY":"3","SYSLOG_IDENTIFIER":"app"}`,
	}, "\n"))
	if len(got) != 4 || got[0].Message != TooLong || got[0].Priority != 3 {
		t.Fatalf("%+v", got)
	}
	if e := got[1]; e.Message != "first" || e.Priority != 2 || e.Source != "app" {
		t.Fatalf("%+v", e)
	}
	if got[2].Message != "hi" || got[3].Message != "" {
		t.Fatalf("%+v", got[2:])
	}
}
