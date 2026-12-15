package update

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"
)

// DefaultResultFile is where the privileged helper reports. It lives under /run, which only root
// can write, so what the panel shows from it was written by the helper and nobody else.
const DefaultResultFile = "/run/owohost-update/result.json"

// ApplyResult is how the last unattended installation ended.
type ApplyResult struct {
	Tag   string    `json:"tag"`
	OK    bool      `json:"ok"`
	Error string    `json:"error,omitempty"`
	At    time.Time `json:"at"`
}

// ReadResult returns nil when there is no result, or the file is not readable.
func ReadResult(path string) *ApplyResult {
	raw, err := os.ReadFile(path)
	if err != nil || len(raw) > 4<<10 {
		return nil
	}
	var r ApplyResult
	if json.Unmarshal(raw, &r) != nil || r.Tag == "" {
		return nil
	}
	return &r
}

// WriteResult is used by the helper.
func WriteResult(path string, r ApplyResult) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	raw, err := json.Marshal(r)
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// autoApplyInstalled tells whether the systemd path unit that installs staged updates is enabled.
func autoApplyInstalled() bool {
	_, err := os.Stat("/etc/systemd/system/multi-user.target.wants/owohost-update.path")
	return err == nil
}
