package httpapi

import "testing"

// "forbidden" tells the page that the account lacks a right; vmrest's refusal is something else.
func TestVMRestRefusingIsNotAMissingRight(t *testing.T) {
	for code, want := range map[string]string{"forbidden": "vmrestForbidden", "busy": "busy", "": ""} {
		if got := errorCode(code); got != want {
			t.Errorf("%q: %q, want %q", code, got, want)
		}
	}
}
