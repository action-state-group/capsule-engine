package guard

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/action-state-group/capsule-engine/go/pack"
)

// The dispositions every report golden carries (capsule-engine#347) agree with
// its decision, the way external-check-result/v0 reads them: the verdict is
// the strictest of them. An escalation carries ask and no deny, and every
// failing row on it asks; a deny row means the decision is deny; an allow
// carries none; a pass or an unchecked limit never carries one, and a failing
// row always does.
func TestReportGoldenDispositionsAgreeWithTheDecision(t *testing.T) {
	goldens := reportGoldenFile(t)
	if len(goldens) == 0 {
		t.Fatal("no report goldens")
	}
	for name, g := range goldens {
		if g.Report == nil {
			continue
		}
		rep := g.Report
		var asks, denies int
		for _, r := range rep.Rules {
			rows := []struct{ verdict, disposition string }{{r.Verdict, r.Disposition}}
			for _, p := range r.Parts {
				rows = append(rows, struct{ verdict, disposition string }{p.Verdict, p.Disposition})
			}
			for _, row := range rows {
				switch {
				case row.verdict == VerdictFail && row.disposition == "":
					t.Errorf("%s %s: a failing row with no disposition", name, r.Rule)
				case (row.verdict == VerdictPass || row.verdict == VerdictUnchecked) && row.disposition != "":
					t.Errorf("%s %s: a %s row with disposition %s", name, r.Rule, row.verdict, row.disposition)
				case rep.Decision == Escalate && row.verdict == VerdictFail && row.disposition != DispositionAsk:
					t.Errorf("%s %s: a failing row on an escalation is %s", name, r.Rule, row.disposition)
				}
				switch row.disposition {
				case DispositionAsk:
					asks++
				case DispositionDeny:
					denies++
				case "":
				default:
					t.Errorf("%s %s: disposition %q", name, r.Rule, row.disposition)
				}
			}
		}
		switch rep.Decision {
		case Escalate:
			if denies > 0 {
				t.Errorf("%s: an escalation with a deny row", name)
			}
		case Allow:
			if asks+denies > 0 {
				t.Errorf("%s: an allow with %d ask and %d deny rows", name, asks, denies)
			}
		case Deny:
			if asks > 0 && denies == 0 {
				t.Errorf("%s: a deny whose rows only ask", name)
			}
		}
	}
}

// Named goldens pin where the engine's disposition differs from the pack's
// declared one, and the rows that decided without failing.
func TestReportGoldenDispositions(t *testing.T) {
	goldens := reportGoldenFile(t)
	for _, c := range []struct {
		golden, rule, part, want, why string
	}{
		{"emit.json:refund-repeat-same-act", "r27-no-commitment-beyond-task-bounds", "", DispositionDeny,
			"dedupe is an integrity check: a repeat in the same deal refuses though r27 declares ASK"},
		{"emit-everyday-0.3.4.json:pay-repeat-other-deal", "r27-no-commitment-beyond-task-bounds", "", DispositionAsk,
			"the same act in another deal asks an approver (asksApprover)"},
		{"emit-everyday-0.3.4.json:booking-55880", "r16-booking-with-a-commitment", "", DispositionAsk,
			"a matched gate selector every rule of which declares ASK"},
		{"x-deal-v1-vectors.json:inputs/v1-check-block-names-other.input", "r01-research-and-prepare", "", DispositionDeny,
			"a gate that failed closed matched no selector, so its rules refuse"},
		{"live-history-ledger-vectors.json:engine-0ab20965/check-inputs/a-commit-again-1900", "s11-one-commitment-per-sale", "", DispositionDeny,
			"single_commitment fails closed: its not_applicable row refused the action"},
		{"caps-held.json:incomplete-history-over-limit", "r05-spending-limits", "per_action", DispositionAsk,
			"the per-purchase limit failed and asks"},
		{"caps-held.json:incomplete-history-over-limit", "r05-spending-limits", "window", "",
			"the window was not evaluated but decided nothing: the per-purchase failure did"},
		{"emit.json:pay-history-empty-incomplete", "r02-ordinary-purchase", "", DispositionAsk,
			"counterparty_seen_before/5 on a history that may be short holds the purchase: r02 declares DO"},
	} {
		g, ok := goldens[c.golden]
		if !ok || g.Report == nil {
			t.Errorf("no report golden %s", c.golden)
			continue
		}
		got, found := "", false
		for _, r := range g.Report.Rules {
			if r.Rule != c.rule {
				continue
			}
			if c.part == "" {
				got, found = r.Disposition, true
			}
			for _, p := range r.Parts {
				if p.Limit == c.part {
					got, found = p.Disposition, true
				}
			}
		}
		if !found {
			t.Errorf("%s: no row %s %s", c.golden, c.rule, c.part)
		} else if got != c.want {
			t.Errorf("%s %s %s: disposition %q, want %q (%s)", c.golden, c.rule, c.part, got, c.want, c.why)
		}
	}
}

// An action class with no approver asks nothing: a caps failure and a held
// window both refuse. A held window on a record in no single deal carries no
// disposition, since its label is neither ask nor a refusal of its own.
func TestDispositionsFollowTheApproverAndTheLabel(t *testing.T) {
	e := engineFor(t, pack.LoadEveryday0310)
	window := func(t *testing.T, r CheckReport) (string, string) {
		t.Helper()
		for _, rule := range r.Rules {
			if rule.Rule != "r05-spending-limits" {
				continue
			}
			for _, p := range rule.Parts {
				if p.Limit == "window" {
					return p.Verdict, p.Disposition
				}
			}
		}
		t.Fatal("no r05 window part")
		return "", ""
	}
	noApprover := "external_commitment.other" // capped, with no approver_role

	a, h := checkInput(t, "pay-history-over", nil)
	d, err := e.CheckWithHistory(a, h)
	if err != nil {
		t.Fatal(err)
	}
	if v, disp := window(t, e.Report(a, d)); v != VerdictFail || disp != DispositionAsk {
		t.Errorf("over the window with an approver: %s %q, want fail ask", v, disp)
	}
	a.ActionClass = &noApprover
	if d, err = e.CheckWithHistory(a, h); err != nil {
		t.Fatal(err)
	}
	r := e.Report(a, d)
	if v, disp := window(t, r); v != VerdictFail || disp != DispositionDeny || r.Decision != Deny {
		t.Errorf("over the window with no approver: %s %q decision %s, want fail deny, deny", v, disp, r.Decision)
	}

	a, h = checkInput(t, "pay-history-incomplete", nil)
	if d, err = e.CheckWithHistory(a, h); err != nil {
		t.Fatal(err)
	}
	if v, disp := window(t, e.Report(a, d)); v != VerdictNotEvaluable || disp != DispositionAsk {
		t.Errorf("held window with an approver: %s %q, want not_evaluable ask", v, disp)
	}
	inNoDeal := a
	inNoDeal.dealIDConflict = true
	if r := e.Report(inNoDeal, d); r.Decision != VerdictNotEvaluable || r.Refused {
		t.Fatalf("held window in no deal: %s refused=%v", r.Decision, r.Refused)
	} else if v, disp := window(t, r); v != VerdictNotEvaluable || disp != "" {
		t.Errorf("held window in no deal: %s %q, want not_evaluable with none", v, disp)
	}
	a.ActionClass = &noApprover
	if d, err = e.CheckWithHistory(a, h); err != nil {
		t.Fatal(err)
	}
	r = e.Report(a, d)
	if !r.Refused {
		t.Fatalf("held window with no approver: not refused (%s)", r.Decision)
	}
	if v, disp := window(t, r); v != VerdictNotEvaluable || disp != DispositionDeny {
		t.Errorf("held window with no approver: %s %q, want not_evaluable deny", v, disp)
	}
}

// reportGoldenFile reads testdata/report-goldens.json by its keys.
func reportGoldenFile(t *testing.T) map[string]struct {
	Report *CheckReport `json:"report"`
} {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", "report-goldens.json"))
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]struct {
		Report *CheckReport `json:"report"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

// action_class_gate is one failure: when two of its selectors fail and only
// one is in the ASK gate set, the gate refuses, so a rule on the asking
// selector refuses too. A deny decision never reads as ask alone.
func TestAGateWithAnyRefusingSelectorRefusesEveryRule(t *testing.T) {
	e := engineFor(t, pack.LoadEveryday0310)
	gate := Constraint{ID: "action_class_gate", Result: Fail,
		gate: &gateMatch{matched: []string{"asks", "refuses"}, onMatch: map[string]string{"asks": "fail", "refuses": "fail"}}}
	d := Decision{approver: true}

	e.askGate = map[string]bool{"asks": true}
	if got := e.failDisposition(gate, d); got != DispositionDeny {
		t.Errorf("one failed selector outside the ASK set: %q, want deny", got)
	}
	if decide([]Constraint{gate}, true, e.gateFailuresAsk([]Constraint{gate}), nil) != Deny {
		t.Error("decide: want deny")
	}
	e.askGate = map[string]bool{"asks": true, "refuses": true}
	if got := e.failDisposition(gate, d); got != DispositionAsk {
		t.Errorf("every failed selector in the ASK set: %q, want ask", got)
	}
	if got := e.failDisposition(gate, Decision{}); got != DispositionDeny {
		t.Errorf("no approver: %q, want deny", got)
	}
}
