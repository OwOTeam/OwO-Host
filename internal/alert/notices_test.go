package alert

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAnnounceSendsANoticeAndKeepsItOutOfTheActiveList(t *testing.T) {
	r := newReceiver(200)
	defer r.srv.Close()
	m, _ := newManager(t, "", r.srv.URL)
	m.Announce(context.Background(), Event{Alert: Alert{Key: "usb:1-2", Severity: Info, Title: "USB 设备已接入", Detail: "SanDisk Ultra"}, At: t0})
	if r.count() != 1 || !strings.HasPrefix(r.bodies[0], "OwO! Host 通知 · debian\n[提示] USB 设备已接入") {
		t.Fatalf("%v", r.bodies)
	}
	v := m.View()
	if len(v.Active) != 0 || len(v.History) != 1 || v.History[0].Kind != Notice || v.History[0].Delivered != 1 {
		t.Fatalf("%+v", v)
	}
}

func TestNoticeOptionsSurviveARestart(t *testing.T) {
	dir := t.TempDir()
	s, err := OpenNotices(dir)
	if err != nil || s.Get().USB {
		t.Fatalf("a fresh store is off: %v %+v", err, s.Get())
	}
	if err := s.Save(NoticeOptions{USB: true}); err != nil {
		t.Fatal(err)
	}
	again, err := OpenNotices(dir)
	if err != nil || !again.Get().USB {
		t.Fatalf("%v %+v", err, again.Get())
	}
	os.WriteFile(filepath.Join(dir, "notices.json"), []byte("{"), 0o600)
	if _, err := OpenNotices(dir); err == nil {
		t.Fatal("a damaged file passed")
	}
}
