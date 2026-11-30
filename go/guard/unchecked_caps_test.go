package guard

import (
	"slices"
	"strings"
	"testing"

	"github.com/action-state-group/capsule-engine/go/pack"
)

func everyday(t *testing.T) *Engine {
	t.Helper()
	p, err := pack.LoadEveryday037()
	if err != nil {
		t.Fatal(err)
	}
	e, err := NewEngine(p)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

// capsule-engine#340: a period the host leaves unchecked is not compared,
// and the evidence says the host left it, never that a limit passed.
func TestUncheckedCapsEvidenceAndReport(t *testing.T) {
	for name, c := range map[string]struct {
		keys        []string
		wantSources string
		absent      []string
	}{
		"window": {[]string{CapsKeyWindow},
			`"limit_sources":{"per_action":{"limit_source":"definition_default"},"window":{"limit_source":"host_left_unchecked"}}`,
			[]string{`"cap_minor"`}},
		"per action": {[]string{CapsKeyPerAction},
			`"limit_sources":{"per_action":{"limit_source":"host_left_unchecked"},"window":{"limit_source":"definition_default"}}`,
			[]string{`"per_action_cap_minor"`, `"tripped"`}},
		"both": {[]string{CapsKeyWindow, CapsKeyPerAction},
			`"limit_sources":{"per_action":{"limit_source":"host_left_unchecked"},"window":{"limit_source":"host_left_unchecked"}}`,
			[]string{`"cap_minor"`, `"per_action_cap_minor"`}},
	} {
		t.Run(name, func(t *testing.T) {
			e, err := everyday(t).WithUncheckedCaps(c.keys...)
			if err != nil {
				t.Fatal(err)
			}
			// 600 against a per-action default well above it and a window
			// default well above it: nothing trips.
			a := sixDollarPurchase(t)
			d, cons, evidence := capsEvidence(t, e, a)
			if !strings.Contains(evidence, c.wantSources) {
				t.Errorf("evidence lacks %s: %s", c.wantSources, evidence)
			}
			for _, absent := range c.absent {
				if strings.Contains(evidence, absent) {
					t.Errorf("evidence still has %s: %s", absent, evidence)
				}
			}
			if cons.Result != Pass {
				t.Errorf("caps %s on an amount under every default", cons.Result)
			}
			rep := e.Report(a, d)
			for _, r := range rep.Rules {
				if r.Limit == nil {
					continue
				}
				if hasWindow := r.Limit.WindowMinor != nil; hasWindow == slices.Contains(c.keys, CapsKeyWindow) {
					t.Errorf("window_minor present=%v for keys %v", hasWindow, c.keys)
				}
				for _, p := range r.Parts {
					if (p.Limit == "window" && slices.Contains(c.keys, CapsKeyWindow)) || (p.Limit == "per_action" && slices.Contains(c.keys, CapsKeyPerAction)) {
						if p.Verdict != VerdictUnchecked || p.LimitSource != LimitSourceUnchecked {
							t.Errorf("part %+v", p)
						}
					} else if p.Verdict == VerdictUnchecked {
						t.Errorf("part %+v unchecked but not named", p)
					}
				}
			}
		})
	}
}

// A person's limit on the other period still decides, and a period not named
// keeps the default evidence exactly as without the call.
func TestUncheckedCapsKeepsTheOtherLimit(t *testing.T) {
	e, err := everyday(t).WithUncheckedCaps(CapsKeyWindow)
	if err != nil {
		t.Fatal(err)
	}
	e.WithOperatorLimits(fixedLimits{CapsKeyPerAction: {ValueMinor: 500, Source: LimitSource{Source: LimitSourceProfile, ProfileDigest: fiveDigest}}})
	d, c, evidence := capsEvidence(t, e, sixDollarPurchase(t))
	if d.Outcome != Escalate || c.Result != Fail || !strings.Contains(evidence, `"tripped":[{"limit":"per_action","observed_minor":600,"threshold_minor":500}]`) {
		t.Fatalf("outcome %s, caps %s: %s", d.Outcome, c.Result, evidence)
	}
	plain := everyday(t)
	_, _, before := capsEvidence(t, plain, sixDollarPurchase(t))
	same, err := everyday(t).WithUncheckedCaps()
	if err != nil {
		t.Fatal(err)
	}
	_, _, after := capsEvidence(t, same, sixDollarPurchase(t))
	if before != after {
		t.Fatalf("naming no period changed the evidence:\n%s\n%s", before, after)
	}
}

func TestUncheckedCapsRefusals(t *testing.T) {
	e := everyday(t)
	if _, err := e.WithUncheckedCaps("per_action"); err == nil {
		t.Fatal("a period name instead of a caps key was accepted")
	}
	if len(e.uncheckedCaps) != 0 {
		t.Fatal("a refusal changed the engine")
	}
	prof, err := DecodeProfile([]byte(`{"format":"policy-profile/v0","packs":[{"pack":"asg/everyday","parameters":{"caps":{"per_action_minor":{"money.purchase":1500}}}}]}`))
	if err != nil {
		t.Fatal(err)
	}
	// Either order refuses the host contradicting itself.
	profiled, err := everyday(t).WithPersonProfile(prof)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := profiled.WithUncheckedCaps(CapsKeyPerAction); err == nil {
		t.Fatal("unchecked after a profile that sets it was accepted")
	}
	first, err := everyday(t).WithUncheckedCaps(CapsKeyPerAction)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := first.WithPersonProfile(prof); err == nil {
		t.Fatal("a profile that sets a period the host left unchecked was accepted")
	}
	// A profile still cannot add a limit the pack declares no default for,
	// and the flag does not change that.
	bad, err := DecodeProfile([]byte(`{"format":"policy-profile/v0","packs":[{"pack":"asg/everyday","parameters":{"caps":{"per_action_minor":{"made.up.class":1}}}}]}`))
	if err != nil {
		t.Fatal(err)
	}
	other, err := everyday(t).WithUncheckedCaps(CapsKeyWindow)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := other.WithPersonProfile(bad); err == nil {
		t.Fatal("a class the pack declares no default for was accepted")
	}
}

// An amount over both of the pack's defaults: leaving a period unchecked
// removes that period's trip and only that one's, and the decision follows.
func TestUncheckedCapsSuppressesADefaultTrip(t *testing.T) {
	a := sixDollarPurchase(t)
	over := int64(1000000)
	a.AmountMinor = &over
	for name, c := range map[string]struct {
		keys    []string
		tripped []string
		fails   bool
	}{
		"nothing named": {nil, []string{"per_action", "window"}, true},
		"window":        {[]string{CapsKeyWindow}, []string{"per_action"}, true},
		"per action":    {[]string{CapsKeyPerAction}, []string{"window"}, true},
		"both":          {[]string{CapsKeyPerAction, CapsKeyWindow}, nil, false},
	} {
		t.Run(name, func(t *testing.T) {
			e, err := everyday(t).WithUncheckedCaps(c.keys...)
			if err != nil {
				t.Fatal(err)
			}
			_, cons, _ := capsEvidence(t, e, a)
			facts, ok := cons.Caps()
			if !ok || !slices.Equal(facts.Tripped, c.tripped) {
				t.Fatalf("tripped %v, want %v", facts.Tripped, c.tripped)
			}
			if (cons.Result == Fail) != c.fails {
				t.Fatalf("caps %s, want fail=%v", cons.Result, c.fails)
			}
		})
	}
}
