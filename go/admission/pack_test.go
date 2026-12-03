package admission

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/action-state-group/capsule-engine/go/internal/refusalvec"
)

func ladderSource(t *testing.T) []byte {
	t.Helper()
	src, err := os.ReadFile(filepath.Join(vectorDir, "packs", "ladder.json"))
	if err != nil {
		t.Fatal(err)
	}
	return src
}

func TestLoadPinned(t *testing.T) {
	src := ladderSource(t)
	p, err := Load(src)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := LoadPinned(src, p.ID, p.Digest); err != nil {
		t.Errorf("the pinned bytes: %v", err)
	}
	other := []byte(strings.Replace(string(src), `"deadline_s":86400`, `"deadline_s":86401`, 1))
	if _, err := LoadPinned(other, p.ID, p.Digest); err == nil {
		t.Error("changed bytes under the same pin load")
	}
	if _, err := LoadPinned(src, "asg/other/0.1.0", p.Digest); err == nil {
		t.Error("another pack id loads under this pin")
	}
}

// TestRefusalVectors decides conformance-vectors/admission/v0/refusals.json:
// the admission design rules (capsule-engine#265) as the loader holds them,
// and the exact-JCS rule. The Rust loader decides the same file, and the
// command's `admission validate` runs it too (internal/refusalvec builds the
// cases for both).
func TestRefusalVectors(t *testing.T) {
	vectors, err := refusalvec.Load(vectorDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range vectors {
		if _, err := Load(v.Src); err == nil || !strings.Contains(err.Error(), v.Want) {
			t.Errorf("%s: got %v; want an error containing %q", v.Case, err, v.Want)
		}
	}
}
