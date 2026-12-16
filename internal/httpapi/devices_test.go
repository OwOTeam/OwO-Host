package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"owohost/internal/alert"
	"owohost/internal/devices"
	"owohost/internal/journal"
	"strconv"
	"strings"
	"testing"
)

func TestUSBChangesStartFromNowAndThenList(t *testing.T) {
	m := devices.New()
	m.Publish("usb", []devices.Device{}, nil)
	m.Publish("usb", []devices.Device{{ID: "1-2", Name: "Ultra"}}, nil)
	mux := http.NewServeMux()
	RegisterDevices(mux, m, nil)
	read := func(query string) (int, map[string]any) {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("GET", "/api/v1/devices/usb-changes"+query, nil))
		var body map[string]any
		json.Unmarshal(w.Body.Bytes(), &body)
		return w.Code, body
	}
	code, first := read("?after=0")
	if code != 200 || len(first["changes"].([]any)) != 0 {
		t.Fatalf("a page that just opened sees old changes: %d %v", code, first)
	}
	latest := int64(first["latest"].(float64))
	_, all := read("?after=" + strconv.FormatInt(latest-1, 10))
	if got := all["changes"].([]any); len(got) != 1 || got[0].(map[string]any)["kind"] != "added" {
		t.Fatalf("%v", all)
	}
	if code, _ := read("?after=x"); code != 400 {
		t.Fatalf("bad number: %d", code)
	}
}

func TestNoticeOptionsAreSavedAndJournaled(t *testing.T) {
	store, _ := alert.OpenNotices(t.TempDir())
	record := journal.Open("")
	mux := http.NewServeMux()
	RegisterNotices(mux, store, record)
	put := func(body string) int {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("PUT", "/api/v1/alerts/notices", strings.NewReader(body)))
		return w.Code
	}
	if put(`{"usb":true}`) != 200 || !store.Get().USB {
		t.Fatal("not saved")
	}
	if put(`{"usb":true,"other":1}`) != 400 {
		t.Fatal("unknown fields pass")
	}
	if entries := record.Recent("", 10); len(entries) != 1 || entries[0].Action != "notices" {
		t.Fatalf("%+v", entries)
	}
}
