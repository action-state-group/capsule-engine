package external

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/action-state-group/capsule-engine/go/guard"
	"github.com/action-state-group/capsule-engine/go/pack"
)

const (
	capsRule = "r05-spending-limits"
	// profileHead and profileTail wrap the caps members of a
	// policy-profile/v0 for asg/everyday.
	profileHead = `{"format":"policy-profile/v0","packs":[{"pack":"asg/everyday","parameters":{"caps":{`
	profileTail = `}}}]}`
	perOrder500 = profileHead + `"per_action_minor":{"money.purchase":500}` + profileTail
	perOrder1m  = profileHead + `"per_action_minor":{"money.purchase":1000000}` + profileTail
)

var bothPeriods = []string{PeriodPerAction, PeriodWindow}

func checkRules(t *testing.T, input, limits []byte, unchecked []string) (Result, []guard.RuleResult) {
	t.Helper()
	res, rows, err := CheckRules(input, "", limits, unchecked)
	if err != nil {
		t.Fatal(err)
	}
	want, err := Check(input, "", limits, unchecked)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(res, want) {
		t.Fatalf("CheckRules' result differs from Check's:\n got  %+v\n want %+v", res, want)
	}
	return res, rows
}

func rowOf(t *testing.T, rows []guard.RuleResult, rule string) guard.RuleResult {
	t.Helper()
	i := slices.IndexFunc(rows, func(r guard.RuleResult) bool { return r.Rule == rule })
	if i < 0 {
		t.Fatalf("no row %s in %+v", rule, rows)
	}
	return rows[i]
}

func partsOf(row guard.RuleResult) map[string]string {
	out := map[string]string{}
	for _, p := range row.Parts {
		out[p.Limit] = p.Verdict
	}
	return out
}

func TestCheckRulesCaps(t *testing.T) {
	for name, c := range map[string]struct {
		input     string
		limits    string
		unchecked []string
		verdict   string
		parts     map[string]string
	}{
		"a failing limit stands over one not evaluable": {
			input: "pay-history-incomplete.json", limits: perOrder500, verdict: guard.VerdictFail,
			parts: map[string]string{"per_action": guard.VerdictFail, "window": guard.VerdictNotEvaluable}},
		"no failure and one limit not evaluable": {
			input: "pay-history-incomplete.json", limits: perOrder1m, verdict: guard.VerdictNotEvaluable,
			parts: map[string]string{"per_action": guard.VerdictPass, "window": guard.VerdictNotEvaluable}},
		"an unchecked limit plays no part": {
			input: "pay-history-incomplete.json", limits: perOrder1m, unchecked: []string{PeriodWindow}, verdict: guard.VerdictPass,
			parts: map[string]string{"per_action": guard.VerdictPass, "window": guard.VerdictUnchecked}},
		"no limit checked": {
			input: "pay-second-in-week.json", unchecked: bothPeriods, verdict: guard.VerdictNotEvaluable,
			parts: map[string]string{"per_action": guard.VerdictUnchecked, "window": guard.VerdictUnchecked}},
	} {
		t.Run(name, func(t *testing.T) {
			var limits []byte
			if c.limits != "" {
				limits = []byte(c.limits)
			}
			_, rows := checkRules(t, read(t, filepath.Join(emitDir, c.input)), limits, c.unchecked)
			row := rowOf(t, rows, capsRule)
			if row.Verdict != c.verdict || !reflect.DeepEqual(partsOf(row), c.parts) {
				t.Fatalf("row %s %v, want %s %v", row.Verdict, partsOf(row), c.verdict, c.parts)
			}
		})
	}
}

// With no limit checked the caps row alone changes: on a purchase the guard
// allows, it still allows, and every other row is the engine's.
func TestCheckRulesNoLimitCheckedChangesTheRowOnly(t *testing.T) {
	in := read(t, filepath.Join(emitDir, "pay-history-under.json"))
	res, rows := checkRules(t, in, nil, bothPeriods)
	_, rep, err := evaluate(in, "", nil, bothPeriods, nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.Verdict != guard.Allow || rep.Decision != guard.Allow {
		t.Fatalf("decision %s, the engine's %s, want allow", res.Verdict, rep.Decision)
	}
	i := slices.IndexFunc(rep.Rules, func(r guard.RuleResult) bool { return r.Rule == capsRule })
	if i < 0 || rep.Rules[i].Verdict != guard.VerdictPass {
		t.Fatalf("the engine's caps row no longer reads pass; the case no longer differs: %+v", rep.Rules)
	}
	want := slices.Clone(rep.Rules)
	want[i].Verdict, want[i].Reason = guard.VerdictNotEvaluable, noLimitChecked
	if !reflect.DeepEqual(rows, want) {
		t.Fatalf("rows differ in more than the caps verdict and reason:\n got  %+v\n want %+v", rows, want)
	}
}

// The recorded hold (testdata/ard-hold/README.md): the per-order limit fails
// and asks, with the 7-day period left unchecked.
func TestCheckRulesARDHold(t *testing.T) {
	const dir = "testdata/ard-hold"
	res, rows := checkRules(t, read(t, filepath.Join(dir, "input.json")), read(t, filepath.Join(dir, "limits.json")), []string{PeriodWindow})
	var want Result
	if err := json.Unmarshal(read(t, filepath.Join(dir, "result.json")), &want); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(res, want) {
		t.Fatalf("got %+v\nwant %+v", res, want)
	}
	row := rowOf(t, rows, capsRule)
	parts := map[string]string{"per_action": guard.VerdictFail, "window": guard.VerdictUnchecked}
	if row.Verdict != guard.VerdictFail || row.Disposition != guard.DispositionAsk || !reflect.DeepEqual(partsOf(row), parts) {
		t.Fatalf("row %+v", row)
	}
}

// No embedded pack has a caps rule with one limit, so its row is built here.
func TestNothingComparedOneLimit(t *testing.T) {
	row := func(verdict string) guard.RuleResult {
		return guard.RuleResult{Rule: capsRule, Verdict: guard.VerdictPass,
			Parts: []guard.RulePart{{Limit: "window", Verdict: verdict}}}
	}
	got := nothingCompared(row(guard.VerdictUnchecked))
	if got.Verdict != guard.VerdictNotEvaluable || got.Reason != noLimitChecked || len(got.Parts) != 1 {
		t.Fatalf("unchecked: %+v", got)
	}
	if got, want := nothingCompared(row(guard.VerdictPass)), row(guard.VerdictPass); !reflect.DeepEqual(got, want) {
		t.Fatalf("checked: %+v", got)
	}
}

// A period the limits file does not cover is compared with the pack's default.
func TestCheckRulesUncoveredPeriodUsesTheDefault(t *testing.T) {
	_, rows := checkRules(t, read(t, filepath.Join(emitDir, "pay-second-in-week.json")), []byte(perOrder1m), nil)
	row := rowOf(t, rows, capsRule)
	i := slices.IndexFunc(row.Parts, func(p guard.RulePart) bool { return p.Limit == "window" })
	if i < 0 {
		t.Fatalf("no window part: %+v", row)
	}
	if w := row.Parts[i]; w.LimitSource != guard.LimitSourceDefault || w.ThresholdMinor != 10000 || w.Verdict != guard.VerdictPass {
		t.Fatalf("window part %+v", w)
	}
}

// A refund is outside caps: its row stays not_applicable with no parts, even
// with both periods left unchecked, where the Result drops the caps finding.
func TestCheckRulesNotApplicable(t *testing.T) {
	in := read(t, filepath.Join(emitDir, "refund-of-another-act.json"))
	for name, unchecked := range map[string][]string{"checked": nil, "both unchecked": bothPeriods} {
		t.Run(name, func(t *testing.T) {
			res, rows := checkRules(t, in, nil, unchecked)
			row := rowOf(t, rows, capsRule)
			if row.Verdict != guard.VerdictNotApplicable || len(row.Parts) != 0 {
				t.Fatalf("row %+v", row)
			}
			found := slices.ContainsFunc(res.Findings, func(f Finding) bool { return f.ID == capsRule })
			if found != (unchecked == nil) {
				t.Fatalf("caps finding present %v: %+v", found, res.Findings)
			}
		})
	}
	// A rule with no limits of its own that does not apply.
	_, rows := checkRules(t, in, nil, nil)
	if !slices.ContainsFunc(rows, func(r guard.RuleResult) bool {
		return r.Rule != capsRule && r.Verdict == guard.VerdictNotApplicable && len(r.Parts) == 0
	}) {
		t.Fatalf("no other not_applicable rule: %+v", rows)
	}
}

// Over every recorded input: each rule of the pack has exactly one row, in
// pack order, and a row with no limits of its own says what its finding says.
func TestCheckRulesRowsMatchTheFindings(t *testing.T) {
	inputs, err := filepath.Glob(filepath.Join(emitDir, "*.json"))
	if err != nil {
		t.Fatal(err)
	}
	packs := map[string]pack.Pack{}
	for _, e := range pack.Embedded() {
		p, err := e.Load()
		if err != nil {
			t.Fatal(err)
		}
		packs[p.ID] = p
	}
	checked := 0
	for _, path := range inputs {
		t.Run(filepath.Base(path), func(t *testing.T) {
			in := read(t, path)
			want, errCheck := Check(in, "", nil, nil)
			res, rows, err := CheckRules(in, "", nil, nil)
			if errCheck != nil || err != nil {
				if errCheck == nil || err == nil || errCheck.Error() != err.Error() || rows != nil || !reflect.DeepEqual(res, Result{}) {
					t.Fatalf("Check %v; CheckRules %v, %+v, %+v", errCheck, err, res, rows)
				}
				return
			}
			checked++
			gotBytes, errGot := json.Marshal(res)
			wantBytes, errWant := json.Marshal(want)
			if errGot != nil || errWant != nil || string(gotBytes) != string(wantBytes) {
				t.Fatalf("result differs: %s\n%s", gotBytes, wantBytes)
			}
			p, ok := packs[res.RulesetID]
			if !ok {
				t.Fatalf("pack %s", res.RulesetID)
			}
			if len(rows) < len(p.Rules) {
				t.Fatalf("%d rows for %d rules", len(rows), len(p.Rules))
			}
			for i, rule := range p.Rules {
				row := rows[i]
				if row.Rule != rule.ID {
					t.Fatalf("row %d is %s, want %s", i, row.Rule, rule.ID)
				}
			}
			for i, row := range rows {
				if i >= len(p.Rules) && slices.ContainsFunc(p.Rules, func(r pack.Rule) bool { return r.ID == row.Rule }) {
					t.Fatalf("a second row for %s", row.Rule)
				}
				if len(row.Parts) > 0 || strings.HasPrefix(row.Check, "caps/") {
					continue
				}
				j := slices.IndexFunc(res.Findings, func(f Finding) bool { return f.ID == row.Rule })
				if j < 0 {
					t.Fatalf("no finding for %s", row.Rule)
				}
				if f := res.Findings[j]; f.Check != row.Check || f.Verdict != row.Verdict || f.Disposition != row.Disposition {
					t.Fatalf("row %+v, finding %+v", row, f)
				}
			}
		})
	}
	if checked == 0 {
		t.Fatal("no input was checked")
	}
}

// CheckRules refuses what Check refuses, with no result and no rows.
func TestCheckRulesRefusals(t *testing.T) {
	good := read(t, filepath.Join(emitDir, "pay-no-history.json"))
	for name, c := range map[string]struct {
		in        []byte
		pack      string
		limits    []byte
		unchecked []string
		is        error
	}{
		"not an envelope":            {in: []byte(`{"x":1}`)},
		"tampered record":            {in: read(t, filepath.Join(emitDir, "pay-tampered.json"))},
		"unknown pack":               {in: good, pack: "asg/nothing/9"},
		"empty limits":               {in: good, limits: []byte{}, is: ErrLimitsProfile},
		"unknown period":             {in: good, unchecked: []string{"weekly"}},
		"a period set and unchecked": {in: good, limits: []byte(perOrder500), unchecked: []string{PeriodPerAction}},
	} {
		t.Run(name, func(t *testing.T) {
			_, errCheck := Check(c.in, c.pack, c.limits, c.unchecked)
			res, rows, err := CheckRules(c.in, c.pack, c.limits, c.unchecked)
			if errCheck == nil || err == nil || err.Error() != errCheck.Error() {
				t.Fatalf("Check %v, CheckRules %v", errCheck, err)
			}
			if c.is != nil && !errors.Is(err, c.is) {
				t.Fatalf("error %v is not %v", err, c.is)
			}
			if rows != nil || !reflect.DeepEqual(res, Result{}) {
				t.Fatalf("a refusal returned %+v %+v", res, rows)
			}
		})
	}
}
