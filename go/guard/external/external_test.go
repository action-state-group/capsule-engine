package external

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/action-state-group/capsule-engine/go/guard"
	"github.com/action-state-group/capsule-engine/go/pack"
)

const emitDir = "../testdata/emit"

func read(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// TestCheckARDHold: the recorded hold (testdata/ard-hold/README.md), a
// per-order limit below the price. result.json is what guard check printed for
// it before the evaluation moved here.
func TestCheckARDHold(t *testing.T) {
	const dir = "testdata/ard-hold"
	res, err := Check(read(t, filepath.Join(dir, "input.json")), "", read(t, filepath.Join(dir, "limits.json")), []string{PeriodWindow})
	if err != nil {
		t.Fatal(err)
	}
	var want Result
	if err := json.Unmarshal(read(t, filepath.Join(dir, "result.json")), &want); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(res, want) {
		t.Fatalf("got %+v\nwant %+v", res, want)
	}
	var caps []Finding
	for _, f := range res.Findings {
		if strings.HasPrefix(f.Check, "caps/") {
			caps = append(caps, f)
		}
	}
	if len(caps) != 1 || caps[0].ID != "r05-spending-limits#per_purchase" || caps[0].Verdict != guard.VerdictFail || caps[0].Disposition != guard.DispositionAsk {
		t.Fatalf("caps findings %+v", caps)
	}
}

// TestCheckRefusals: what guard check refuses, a direct call refuses too, with
// no result.
func TestCheckRefusals(t *testing.T) {
	good := read(t, filepath.Join(emitDir, "pay-no-history.json"))
	var env map[string]json.RawMessage
	if err := json.Unmarshal(good, &env); err != nil {
		t.Fatal(err)
	}
	env["not_in_the_schema"] = json.RawMessage(`1`)
	extra, err := json.Marshal(env)
	if err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		in        []byte
		pack      string
		limits    []byte
		unchecked []string
		want      string
	}{
		// Decodes and would be checked, but for the input schema.
		"member the schema refuses": {in: extra, want: "external-check-input-v0.schema.json: does not validate"},
		"not an envelope":           {in: []byte(`{"x":1}`), want: "does not validate"},
		"not JSON":                  {in: nil, want: "not JSON"},
		"tampered record":           {in: read(t, filepath.Join(emitDir, "pay-tampered.json")), want: "cannot be decoded"},
		"unknown pack":              {in: good, pack: "asg/nothing/9", want: "no embedded pack"},
		"empty limits":              {in: good, limits: []byte{}, want: ErrLimitsProfile.Error()},
		"unknown period":            {in: good, unchecked: []string{"weekly"}, want: "names per_action, window"},
		"empty period":              {in: good, unchecked: []string{""}, want: "names per_action, window"},
	} {
		t.Run(name, func(t *testing.T) {
			res, err := Check(c.in, c.pack, c.limits, c.unchecked)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("error %v, want %q", err, c.want)
			}
			if !reflect.DeepEqual(res, Result{}) {
				t.Fatalf("a refusal returned a result: %+v", res)
			}
		})
	}
	// An empty list leaves nothing unchecked, as nil does.
	a, errA := Check(good, "", nil, nil)
	b, errB := Check(good, "", nil, []string{})
	if errA != nil || errB != nil || !reflect.DeepEqual(a, b) {
		t.Fatalf("nil and empty unchecked differ: %v %v", errA, errB)
	}
}

type hostLimits struct {
	caps   map[string]map[string]int64
	source guard.LimitSource
}

func (l hostLimits) InForce(key, class string, _ time.Time) (guard.LimitInForce, bool) {
	v, ok := l.caps[key][class]
	return guard.LimitInForce{ValueMinor: v, Source: l.source}, ok
}

// TestCheckEqualsAHostApplyingTheProfile: Check with a person's limits answers
// what a host gets that applies the same profile to the Go guard itself.
func TestCheckEqualsAHostApplyingTheProfile(t *testing.T) {
	const profile = `{"format":"policy-profile/v0","packs":[` +
		`{"pack":"asg/seller","parameters":{"caps":{"caps_minor":{"money.purchase":1}}}},` +
		`{"pack":"asg/everyday","parameters":{"caps":{"caps_minor":{"money.purchase":3000},"per_action_minor":{"money.purchase":1500}}}}]}`
	in := read(t, filepath.Join(emitDir, "pay-second-in-week.json"))
	got, err := Check(in, "", []byte(profile), nil)
	if err != nil {
		t.Fatal(err)
	}
	a, h, err := guard.DecodeCheckInput(in)
	if err != nil {
		t.Fatal(err)
	}
	p, err := pack.LoadEveryday0310()
	if err != nil {
		t.Fatal(err)
	}
	e, err := guard.NewEngine(p)
	if err != nil {
		t.Fatal(err)
	}
	prof, err := guard.DecodeProfile([]byte(profile))
	if err != nil {
		t.Fatal(err)
	}
	e.WithOperatorLimits(hostLimits{prof.Packs["asg/everyday"].Caps, guard.LimitSource{Source: guard.LimitSourceProfile, ProfileDigest: prof.Digest}})
	e.WithoutApprovalRecords()
	d, err := e.CheckWithHistory(a, h)
	if err != nil {
		t.Fatal(err)
	}
	if want := resultOf(e.Report(a, d)); !reflect.DeepEqual(got, want) {
		t.Fatalf("differs from a host applying the profile:\n got  %+v\n want %+v", got, want)
	}
}

// TestShortReasonAnotherDeal: dedupe's reason for a repeat in another deal
// reads in Sherlock2's words (capsule-engine#355), and only that whole reason
// does: a reason that quotes it, as recipient_role's quotes the role the
// action gave, keeps its own first clause.
func TestShortReasonAnotherDeal(t *testing.T) {
	const full = "the same act was taken in another deal inside the window: confirm it is not a duplicate"
	if got, want := shortReason(full), "the act matches one already taken in another deal recently"; got != want {
		t.Fatalf("shortReason(%q) = %q, want %q", full, got, want)
	}
	quoted := "recipient_role '" + full + "' is not a role this rule knows; personal data passes only to 'merchant'"
	if got, want := shortReason(quoted), "recipient_role '"+full[:strings.Index(full, ": ")]; got != want {
		t.Fatalf("shortReason(quoted) = %q, want %q", got, want)
	}
}
