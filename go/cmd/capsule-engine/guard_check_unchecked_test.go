package main

import (
	"encoding/json"
	"github.com/action-state-group/capsule-engine/go/guard/external"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The host's word for one limit the person set, so the other period is the
// one a flag leaves unchecked (capsule-engine#340).
const (
	perActionOnly = `{"format":"policy-profile/v0","packs":[{"pack":"asg/everyday","parameters":{"caps":{"per_action_minor":{"money.purchase":1500}}}}]}`
	windowOnly    = `{"format":"policy-profile/v0","packs":[{"pack":"asg/everyday","parameters":{"caps":{"caps_minor":{"money.purchase":3000}}}}]}`
)

func findingsOf(t *testing.T, out string) (external.Result, map[string]external.Finding) {
	t.Helper()
	var r external.Result
	if err := json.Unmarshal([]byte(out), &r); err != nil {
		t.Fatal(err)
	}
	byID := map[string]external.Finding{}
	for _, f := range r.Findings {
		byID[f.ID] = f
	}
	return r, byID
}

// TestGuardCheckUncheckedCaps: a period the host leaves unchecked gets no
// finding at all (not a pass), the period it keeps decides as before, and a
// host that says nothing gets the pack default for both, as before.
func TestGuardCheckUncheckedCaps(t *testing.T) {
	in, err := os.ReadFile(filepath.Join(emitDir, "pay-second-in-week.json"))
	if err != nil {
		t.Fatal(err)
	}
	const per, win = "r05-spending-limits#per_purchase", "r05-spending-limits#7d"
	// The purchase is 2000 and the week's total with it 4000; the pack's
	// defaults are 2500 and 10000, so only a limit the person set fails.
	cases := map[string]struct {
		args    []string
		wantPer string // verdict, "" when no finding
		wantWin string
		perLim  int64 // 0 when no finding
		winLim  int64
	}{
		// The person set the per-order limit only: no 7-day limit applies.
		"window unchecked": {[]string{"--limits", writeLimits(t, perActionOnly), "--unchecked-caps", "window"}, "fail", "", 1500, 0},
		// The person set the weekly limit only: no per-order limit applies.
		"per_action unchecked": {[]string{"--limits", writeLimits(t, windowOnly), "--unchecked-caps", "per_action"}, "", "fail", 0, 3000},
		// Today's behavior when the host says nothing: the other period
		// falls to the pack default and is compared.
		"neither named":      {[]string{"--limits", writeLimits(t, perActionOnly)}, "fail", "pass", 1500, 10000},
		"nothing at all":     {nil, "pass", "pass", 2500, 10000},
		"names listed twice": {[]string{"--limits", writeLimits(t, perActionOnly), "--unchecked-caps", "window,window"}, "fail", "", 1500, 0},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			code, out, stderr := runGuardCheck(t, in, c.args...)
			if code != 0 || stderr != "" {
				t.Fatalf("exit %d, stderr %q", code, stderr)
			}
			_, by := findingsOf(t, out)
			for id, want := range map[string]string{per: c.wantPer, win: c.wantWin} {
				f, ok := by[id]
				if want == "" {
					if ok {
						t.Fatalf("%s: finding for an unchecked period: %+v", id, f)
					}
					continue
				}
				if !ok || f.Verdict != want {
					t.Fatalf("%s: %+v, want %s", id, f, want)
				}
			}
			if c.perLim != 0 && *by[per].Limit != c.perLim || c.winLim != 0 && *by[win].Limit != c.winLim {
				t.Fatalf("limits changed: %s", out)
			}
		})
	}
}

// Both periods unchecked: no caps finding and no caps failure; nothing is
// printed that reads as a limit passed.
func TestGuardCheckUncheckedBothCaps(t *testing.T) {
	in, err := os.ReadFile(filepath.Join(emitDir, "pay-second-in-week.json"))
	if err != nil {
		t.Fatal(err)
	}
	code, out, stderr := runGuardCheck(t, in, "--unchecked-caps", "per_action,window")
	if code != 0 || stderr != "" {
		t.Fatalf("exit %d, stderr %q", code, stderr)
	}
	r, _ := findingsOf(t, out)
	for _, f := range r.Findings {
		if strings.HasPrefix(f.ID, "r05-spending-limits") || f.Verdict == "unchecked" {
			t.Fatalf("a finding for an unchecked period: %+v", f)
		}
	}
	if strings.Contains(out, "host_left_unchecked") || strings.Contains(out, "per-purchase") || strings.Contains(out, "7-day") {
		t.Fatalf("result names a limit: %s", out)
	}
}

// A window left unchecked is not left not-evaluable by a history too short
// for it; the window the person set still is.
func TestGuardCheckUncheckedWindowIgnoresHistoryCoverage(t *testing.T) {
	in, err := os.ReadFile(filepath.Join(emitDir, "pay-history-incomplete.json"))
	if err != nil {
		t.Fatal(err)
	}
	_, out, _ := runGuardCheck(t, in, "--limits", writeLimits(t, perActionOnly))
	_, by := findingsOf(t, out)
	if by["r05-spending-limits#7d"].Verdict != "not_evaluable" {
		t.Fatalf("with the pack default window, an incomplete history should not evaluate: %s", out)
	}
	code, out, stderr := runGuardCheck(t, in, "--limits", writeLimits(t, perActionOnly), "--unchecked-caps", "window")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	_, by = findingsOf(t, out)
	if f, ok := by["r05-spending-limits#7d"]; ok {
		t.Fatalf("unchecked window has a finding: %+v", f)
	}
	if by["r05-spending-limits#per_purchase"].Verdict == "not_evaluable" {
		t.Fatalf("per-purchase became not evaluable: %s", out)
	}
	// The period the person set is still not evaluable when its history is
	// short: only the per-action period is unchecked here.
	_, out, _ = runGuardCheck(t, in, "--limits", writeLimits(t, windowOnly), "--unchecked-caps", "per_action")
	_, by = findingsOf(t, out)
	if by["r05-spending-limits#7d"].Verdict != "not_evaluable" {
		t.Fatalf("a window that is checked should stay not evaluable: %s", out)
	}
}

// What the flag and a limits file refuse; no refusal repeats a value.
func TestGuardCheckUncheckedCapsRefusals(t *testing.T) {
	in, err := os.ReadFile(filepath.Join(emitDir, "pay-no-history.json"))
	if err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		args   []string
		stderr string
	}{
		"unknown period":           {[]string{"--unchecked-caps", "weekly-7777"}, "names per_action, window"},
		"a caps key, not a period": {[]string{"--unchecked-caps", "caps_minor"}, "names per_action, window"},
		"empty member":             {[]string{"--unchecked-caps", "window,"}, "names per_action, window"},
		"period the file sets":     {[]string{"--limits", writeLimits(t, perActionOnly), "--unchecked-caps", "per_action"}, "also sets"},
		// A profile cannot carry the drop: null is no limit of any kind there.
		"null in the profile": {[]string{"--limits", writeLimits(t, `{"format":"policy-profile/v0","packs":[{"pack":"asg/everyday","parameters":{"caps":{"per_action_minor":{"money.purchase":null}}}}]}`)}, "not a valid policy-profile"},
	} {
		t.Run(name, func(t *testing.T) {
			code, out, stderr := runGuardCheck(t, in, c.args...)
			if code != 2 || out != "" || !strings.Contains(stderr, c.stderr) || strings.Contains(stderr, "7777") {
				t.Fatalf("exit %d, stdout %q, stderr %q", code, out, stderr)
			}
		})
	}
}

// An input the pack's own defaults fail: leaving a period unchecked removes
// that period's failure and only that one's.
func TestGuardCheckUncheckedCapsSuppressesADefaultFailure(t *testing.T) {
	const per, win = "r05-spending-limits#per_purchase", "r05-spending-limits#7d"
	for name, c := range map[string]struct {
		input, flag string
		wantPer     string
		wantWin     string
	}{
		"booking, nothing named":    {"booking-55880.json", "", "fail", "fail"},
		"booking, window unchecked": {"booking-55880.json", "window", "fail", ""},
		"booking, per_action":       {"booking-55880.json", "per_action", "", "fail"},
		"booking, both":             {"booking-55880.json", "per_action,window", "", ""},
		"over the week, nothing":    {"pay-history-over.json", "", "pass", "fail"},
		"over the week, window":     {"pay-history-over.json", "window", "pass", ""},
		"over the week, per_action": {"pay-history-over.json", "per_action", "", "fail"},
		"authorised 3000, per":      {"pay-authorised-3000.json", "per_action", "", "pass"},
	} {
		t.Run(name, func(t *testing.T) {
			in, err := os.ReadFile(filepath.Join(emitDir, c.input))
			if err != nil {
				t.Fatal(err)
			}
			var args []string
			if c.flag != "" {
				args = []string{"--unchecked-caps", c.flag}
			}
			code, out, stderr := runGuardCheck(t, in, args...)
			if code != 0 {
				t.Fatalf("exit %d: %s", code, stderr)
			}
			_, by := findingsOf(t, out)
			for id, want := range map[string]string{per: c.wantPer, win: c.wantWin} {
				if f, ok := by[id]; (want == "") == ok || ok && f.Verdict != want {
					t.Fatalf("%s: %+v (present %v), want %q", id, f, ok, want)
				}
			}
		})
	}
}

// With both periods unchecked no caps finding of any kind is printed, even
// where the rule did not reach its limits (no amount to compare, or a record
// that is not a purchase); the flag absent leaves those findings as they were.
func TestGuardCheckUncheckedBothDropsWholeRuleFindings(t *testing.T) {
	for _, input := range []string{"pay-taxonomy-2.json", "refund-of-another-act.json"} {
		in, err := os.ReadFile(filepath.Join(emitDir, input))
		if err != nil {
			t.Fatal(err)
		}
		_, plain, _ := runGuardCheck(t, in)
		if !strings.Contains(plain, `"r05-spending-limits"`) {
			t.Fatalf("%s: the whole-rule caps finding is gone without the flag: %s", input, plain)
		}
		_, both, _ := runGuardCheck(t, in, "--unchecked-caps", "per_action,window")
		if strings.Contains(both, "r05-spending-limits") {
			t.Fatalf("%s: a caps finding with both periods unchecked: %s", input, both)
		}
	}
}
