package httpapi

import (
	"context"
	"net/http"
	"owohost/internal/devices"
	"time"
)

// RegisterDevices serves the bus lists and the hardware summary. helper reads the firmware table
// when the panel may not (Linux without root); it may be nil.
func RegisterDevices(mux *http.ServeMux, m *devices.Monitor, helper devices.FirmwareReader) {
	registerSnapshot(mux, "/api/v1/devices", m.View)
	mux.HandleFunc("GET /api/v1/hardware", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 4*time.Second)
		defer cancel()
		reply(w, http.StatusOK, devices.ReadHardware(ctx, helper))
	})
}
