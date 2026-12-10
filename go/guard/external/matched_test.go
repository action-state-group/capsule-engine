package external

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/action-state-group/capsule-engine/go/guard"
)

// matchedIDs is each finding's matched_capsule_id, by finding id.
func matchedIDs(res Result) map[string]string {
	out := map[string]string{}
	for _, f := range res.Findings {
		if f.MatchedCapsuleID != "" {
			out[f.ID] = f.MatchedCapsuleID
		}
	}
	return out
}

func historyID(t *testing.T, input []byte) string {
	t.Helper()
	var in struct {
		History []struct {
			ID string `json:"capsule_id"`
		} `json:"history"`
	}
	if err := json.Unmarshal(input, &in); err != nil || len(in.History) != 1 {
		t.Fatalf("want one history record: %v, %d", err, len(in.History))
	}
	return in.History[0].ID
}

// TestMatchedCapsuleID: only with the option, and only on dedupe's repeat in
// another deal, the finding names the history record it matched; the rest of
// the result is the default one, and no reason holds the id.
func TestMatchedCapsuleID(t *testing.T) {
	input := read(t, filepath.Join(emitDir, "pay-repeat-other-deal.json"))
	id := historyID(t, input)
	plain, err := Check(input, "", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	res, err := Check(input, "", nil, nil, WithMatchedCapsuleID())
	if err != nil {
		t.Fatal(err)
	}
	if got, want := matchedIDs(res), map[string]string{"r27-no-commitment-beyond-task-bounds": id}; !reflect.DeepEqual(got, want) {
		t.Fatalf("matched ids %v, want %v", got, want)
	}
	out, err := json.Marshal(plain)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(out), id) || strings.Contains(string(out), "matched_capsule_id") {
		t.Fatalf("the default result names the match: %s", out)
	}
	for i := range res.Findings {
		if strings.Contains(res.Findings[i].Reason, id) {
			t.Fatalf("a reason names the match: %q", res.Findings[i].Reason)
		}
		res.Findings[i].MatchedCapsuleID = ""
	}
	if !reflect.DeepEqual(res, plain) {
		t.Fatalf("the option changed more than the member:\n got  %+v\n want %+v", res, plain)
	}
}

// TestMatchedCapsuleIDAbsent: no member on a repeat in the same deal or with
// no repeat, and none for a history id of a shape the schema refuses, which
// still gives a result.
func TestMatchedCapsuleIDAbsent(t *testing.T) {
	repeat := read(t, filepath.Join(emitDir, "pay-repeat-other-deal.json"))
	id := historyID(t, repeat)
	cases := map[string][]byte{
		"no repeat": read(t, filepath.Join(emitDir, "pay-no-history.json")),
		// Only the history record's capsule_id: the same digits are a payee
		// fingerprint elsewhere in the input.
		"odd history id":     bytes.Replace(repeat, []byte(`"capsule_id": "`+id), []byte(`"capsule_id": "not-a-digest`), 1),
		"same deal repeated": read(t, filepath.Join(emitDir, "refund-repeat-same-act.json")),
	}
	for name, input := range cases {
		t.Run(name, func(t *testing.T) {
			res, err := Check(input, "", nil, nil, WithMatchedCapsuleID())
			if err != nil {
				t.Fatal(err)
			}
			// Each repeat still fails dedupe: the member is left out, not the match.
			failed := slices.ContainsFunc(res.Findings, func(f Finding) bool {
				return f.Check == "dedupe/1.0.0" && f.Verdict == guard.VerdictFail
			})
			if failed != (name != "no repeat") {
				t.Fatalf("dedupe failed = %v: %+v", failed, res.Findings)
			}
			if got := matchedIDs(res); len(got) != 0 {
				t.Fatalf("matched ids %v, want none", got)
			}
		})
	}
}

// TestMatchedCapsuleIDRules: CheckRules takes the option too, and it adds the
// id to the Result only: the rule rows are the default ones.
func TestMatchedCapsuleIDRules(t *testing.T) {
	input := read(t, filepath.Join(emitDir, "pay-repeat-other-deal.json"))
	_, plainRows, err := CheckRules(input, "", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	res, rows, err := CheckRules(input, "", nil, nil, WithMatchedCapsuleID())
	if err != nil {
		t.Fatal(err)
	}
	if got := matchedIDs(res); got["r27-no-commitment-beyond-task-bounds"] != historyID(t, input) || len(got) != 1 {
		t.Fatalf("matched ids %v", got)
	}
	if !reflect.DeepEqual(rows, plainRows) {
		t.Fatalf("the option changed the rows:\n got  %+v\n want %+v", rows, plainRows)
	}
}
