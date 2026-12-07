//go:build unix

package main

import (
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

// A refused input is refused without the limits path being opened: opening a
// pipe nothing writes to would block.
func TestGuardCheckRefusesBeforeOpeningLimits(t *testing.T) {
	pipe := filepath.Join(t.TempDir(), "limits")
	if err := syscall.Mkfifo(pipe, 0o600); err != nil {
		t.Skipf("no named pipes here: %v", err)
	}
	code, out, stderr := runGuardCheck(t, []byte(`{"x":1}`), "--limits", pipe)
	if code != 2 || out != "" || !strings.Contains(stderr, "does not validate") {
		t.Fatalf("exit %d, stdout %q, stderr %q", code, out, stderr)
	}
}
