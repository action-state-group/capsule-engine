package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/action-state-group/capsule-engine/go/canon"
	"github.com/action-state-group/capsule-engine/go/internal/refusalvec"
)

func runValidate(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	var out, errb bytes.Buffer
	code := run(append([]string{"admission", "validate"}, args...), strings.NewReader(""), &out, &errb)
	return code, out.String(), errb.String()
}

// requireRefused: exit 2, nothing on stdout, and exactly one line on
// stderr containing want.
func requireRefused(t *testing.T, name string, code int, out, stderr, want string) {
	t.Helper()
	if code != exitUnusable || out != "" {
		t.Errorf("%s: exit %d, stdout %q; want exit 2 and nothing", name, code, out)
	}
	if strings.Count(stderr, "\n") != 1 || !strings.HasSuffix(stderr, "\n") {
		t.Errorf("%s: stderr is not one line: %q", name, stderr)
	}
	if !strings.Contains(stderr, want) {
		t.Errorf("%s: stderr %q does not contain %q", name, stderr, want)
	}
}

// Every pack the shared admission vectors evaluate validates, printing its
// pack_id and the SHA-256 of its bytes.
func TestValidateAcceptsEveryVectorPack(t *testing.T) {
	packs, err := filepath.Glob(filepath.Join(vectorDir, "admission-*", "pack-definition.json"))
	if err != nil {
		t.Fatal(err)
	}
	more, err := filepath.Glob(filepath.Join(vectorDir, "packs", "*.json"))
	if err != nil {
		t.Fatal(err)
	}
	packs = append(packs, more...)
	if len(packs) < 10 {
		t.Fatalf("only %d packs", len(packs))
	}
	for _, path := range packs {
		src, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		code, out, stderr := runValidate(t, "--pack", path)
		if code != 0 || stderr != "" {
			t.Errorf("%s: exit %d: %s", path, code, stderr)
			continue
		}
		var got struct {
			Kind             string `json:"kind"`
			PackID           string `json:"pack_id"`
			DefinitionDigest string `json:"definition_digest"`
		}
		if strings.Count(out, "\n") != 1 {
			t.Errorf("%s: stdout is not one line: %q", path, out)
		}
		if err := json.Unmarshal([]byte(out), &got); err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		var doc struct {
			PackID string `json:"pack_id"`
		}
		if err := json.Unmarshal(src, &doc); err != nil {
			t.Fatal(err)
		}
		sum := sha256.Sum256(src)
		if got.Kind != "admission" || got.PackID != doc.PackID || got.DefinitionDigest != hex.EncodeToString(sum[:]) {
			t.Errorf("%s: printed %+v", path, got)
		}
	}
}

// The loader's whole refusal corpus (conformance-vectors/admission/v0/
// refusals.json) is refused through the command, each with its own reason on
// one stderr line.
func TestValidateRefusesTheRefusalVectors(t *testing.T) {
	vectors, err := refusalvec.Load(vectorDir)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	for _, v := range vectors {
		path := filepath.Join(dir, "pack.json")
		if err := os.WriteFile(path, v.Src, 0o600); err != nil {
			t.Fatal(err)
		}
		code, out, stderr := runValidate(t, "--pack", path)
		requireRefused(t, v.Case, code, out, stderr, v.Want)
	}
}

// A pack refused for several reasons, and one whose refusal repeats a control
// character from the file, still refuses on one line.
func TestValidateRefusalIsOneLine(t *testing.T) {
	dir := t.TempDir()
	empty := filepath.Join(dir, "empty.json")
	if err := os.WriteFile(empty, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	code, out, stderr := runValidate(t, "--pack", empty)
	requireRefused(t, "{}", code, out, stderr, "; ")

	src, err := os.ReadFile(filepath.Join(vectorDir, "packs", "ladder.json"))
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal(src, &doc); err != nil {
		t.Fatal(err)
	}
	doc["pack_id"] = "asg/bad\u2028name\u0007/1.0.0"
	js, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	cv, err := canon.FromJSON(js)
	if err != nil {
		t.Fatal(err)
	}
	bad, err := canon.JCS(cv)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "bad.json")
	if err := os.WriteFile(path, []byte(bad), 0o600); err != nil {
		t.Fatal(err)
	}
	code, out, stderr = runValidate(t, "--pack", path)
	requireRefused(t, "control characters", code, out, stderr, `bad\u2028name\u0007`)
	if strings.ContainsAny(strings.TrimSuffix(stderr, "\n"), "\u2028\u0007\n\r") {
		t.Errorf("stderr keeps a control character: %q", stderr)
	}
}

// --pack-id and --digest pin the pack, as for admission evaluate.
func TestValidatePinned(t *testing.T) {
	path := filepath.Join(vectorDir, "packs", "ladder.json")
	src, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		PackID string `json:"pack_id"`
	}
	if err := json.Unmarshal(src, &doc); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(src)
	digest := hex.EncodeToString(sum[:])
	if code, out, stderr := runValidate(t, "--pack", path, "--pack-id", doc.PackID, "--digest", digest); code != 0 || !strings.Contains(out, digest) {
		t.Errorf("matching pin: exit %d, %q %q", code, out, stderr)
	}
	other := strings.Repeat("0", 64)
	for name, args := range map[string][]string{
		"another pack id":  {"--pack-id", "asg/other/0.1.0", "--digest", digest},
		"another digest":   {"--pack-id", doc.PackID, "--digest", other},
		"pack id alone":    {"--pack-id", doc.PackID},
		"digest alone":     {"--digest", digest},
		"no pack":          {"--pack-id", doc.PackID, "--digest", digest, "--pack", ""},
		"an input flag":    {"--input", "x.json"},
		"an extra operand": {"extra"},
		"both pins empty":  {"--pack-id=", "--digest="},
		"an empty digest":  {"--pack-id", doc.PackID, "--digest", ""},
	} {
		code, out, stderr := runValidate(t, append([]string{"--pack", path}, args...)...)
		requireRefused(t, name, code, out, stderr, "capsule-engine:")
	}
	code, out, stderr := runValidate(t, "--pack", filepath.Join(t.TempDir(), "missing.json"))
	requireRefused(t, "missing file", code, out, stderr, "missing.json")
}
