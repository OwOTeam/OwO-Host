package vmware

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestRegisterMakesAMissingInventoryOnce(t *testing.T) {
	file := filepath.Join(t.TempDir(), "inventory.vmls")
	broken := false // vmrest fails for a reason of its own
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, err := os.Stat(file); err != nil || broken {
			w.WriteHeader(http.StatusInternalServerError)
			w.Write([]byte(`{"Code":146,"Message":"Failed to load the VM inventory file"}`))
			return
		}
		w.WriteHeader(http.StatusCreated)
		w.Write([]byte(`{"id":"new"}`))
	}))
	defer server.Close()
	c, err := New(server.URL, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, code := c.Register(context.Background(), "Lab", "/x/Lab.vmx"); code != "upstreamError" {
		t.Fatal("without a known inventory nothing may be written:", code)
	}
	c.Inventory = file
	if id, code := c.Register(context.Background(), "Lab", "/x/Lab.vmx"); id != "new" || code != "" {
		t.Fatal(id, code)
	}
	os.WriteFile(file, []byte("mine"), 0o600)
	broken = true
	if _, code := c.Register(context.Background(), "Lab", "/x/Lab.vmx"); code != "upstreamError" {
		t.Fatal(code)
	}
	if left, _ := os.ReadFile(file); string(left) != "mine" {
		t.Fatal("an existing inventory was changed")
	}
}
