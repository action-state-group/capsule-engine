//go:build darwin || linux

package main

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// A refused input is refused without the limits path being opened: opening a
// pipe nothing writes to would block.
func TestGuardCheckRefusesBeforeOpeningLimits(t *testing.T) {
	pipe := filepath.Join(t.TempDir(), "limits")
	if err := syscall.Mkfifo(pipe, 0o600); err != nil {
		t.Skipf("no named pipes here: %v", err)
	}
	type ran struct {
		code        int
		out, stderr string
	}
	done := make(chan ran, 1)
	go func() {
		code, out, stderr := runGuardCheck(t, []byte(`{"x":1}`), "--limits", pipe)
		done <- ran{code, out, stderr}
	}()
	select {
	case r := <-done:
		if r.code != 2 || r.out != "" || !strings.Contains(r.stderr, "does not validate") {
			t.Fatalf("exit %d, stdout %q, stderr %q", r.code, r.out, r.stderr)
		}
	case <-time.After(30 * time.Second):
		// Opening the other end releases the blocked read, so the run ends.
		if w, err := os.OpenFile(pipe, os.O_WRONLY, 0); err == nil {
			_ = w.Close()
		}
		<-done
		t.Fatal("guard check opened the limits pipe before refusing the input")
	}
}
