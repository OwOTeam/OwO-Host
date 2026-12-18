package paneltitle

import (
	"os"
	"testing"

	"owohost/internal/i18n"
)

// The assertions here quote the Chinese wording, which also checks that it stays as it was.
func TestMain(m *testing.M) {
	i18n.SetDefault("zh-CN")
	os.Exit(m.Run())
}
