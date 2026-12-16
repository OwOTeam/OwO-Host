package httpapi

import (
	"context"
	"net/http"
	"owohost/internal/devices"
	"strconv"
	"time"
)

// RegisterDevices serves the bus lists and the hardware summary. helper reads the firmware table
// when the panel may not (Linux without root); it may be nil.
func RegisterDevices(mux *http.ServeMux, m *devices.Monitor, helper devices.FirmwareReader) {
	registerSnapshot(mux, "/api/v1/devices", m.View)
	// Pages poll this to pop up a message when a USB device comes or goes. after=0 asks only for
	// the newest number, so a page that just opened does not report old changes.
	mux.HandleFunc("GET /api/v1/devices/usb-changes", func(w http.ResponseWriter, r *http.Request) {
		after, err := strconv.ParseInt(r.URL.Query().Get("after"), 10, 64)
		if err != nil || after < 0 {
			reply(w, http.StatusBadRequest, map[string]string{"error": "invalid"})
			return
		}
		latest, changes := m.Changes(after)
		if after == 0 {
			changes = []devices.Change{}
		}
		reply(w, http.StatusOK, map[string]any{"schemaVersion": 1, "latest": latest, "changes": changes})
	})
	mux.HandleFunc("GET /api/v1/hardware", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 4*time.Second)
		defer cancel()
		reply(w, http.StatusOK, devices.ReadHardware(ctx, helper))
	})
}
