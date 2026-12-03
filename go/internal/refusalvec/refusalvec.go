// Package refusalvec builds the admission loader's refusal vectors,
// conformance-vectors/admission/v0/refusals.json, into the bytes each case
// gives the loader. go/admission's loader test and the capsule-engine
// command's `admission validate` test read the same cases through it, so
// the case builder exists once.
package refusalvec

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/action-state-group/capsule-engine/go/canon"
)

// Vector is one refusal case: the pack bytes and a substring the loader's
// error must contain.
type Vector struct {
	Case string
	Src  []byte
	Want string
}

// file is refusals.json: edit cases (a base pack and the members set or
// deleted in it, then re-encoded as JCS) and raw cases (bytes as given).
type file struct {
	Cases []struct {
		Case string `json:"case"`
		Base string `json:"base"`
		Ops  []struct {
			Set    []any `json:"set"`
			Delete []any `json:"delete"`
			Value  any   `json:"value"`
		} `json:"ops"`
		Want string `json:"want"`
	} `json:"cases"`
	Raw []struct {
		Case  string `json:"case"`
		Bytes string `json:"bytes"`
		Want  string `json:"want"`
	} `json:"raw"`
}

// Load reads dir/refusals.json and builds every case, edit cases first, in
// file order. A base path is relative to dir.
func Load(dir string) ([]Vector, error) {
	raw, err := os.ReadFile(filepath.Join(dir, "refusals.json"))
	if err != nil {
		return nil, err
	}
	var v file
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.UseNumber()
	if err := dec.Decode(&v); err != nil {
		return nil, err
	}
	if len(v.Cases) == 0 || len(v.Raw) == 0 {
		return nil, fmt.Errorf("refusals.json: no refusal vectors")
	}
	var out []Vector
	for _, c := range v.Cases {
		base, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(c.Base)))
		if err != nil {
			return nil, err
		}
		bd := json.NewDecoder(strings.NewReader(string(base)))
		bd.UseNumber()
		var doc any
		if err := bd.Decode(&doc); err != nil {
			return nil, fmt.Errorf("%s: %w", c.Base, err)
		}
		for _, op := range c.Ops {
			if op.Delete != nil {
				doc, err = applyOp(doc, op.Delete, nil, true)
			} else {
				doc, err = applyOp(doc, op.Set, op.Value, false)
			}
			if err != nil {
				return nil, fmt.Errorf("refusals.json %q: %w", c.Case, err)
			}
		}
		js, err := json.Marshal(doc)
		if err != nil {
			return nil, err
		}
		cv, err := canon.FromJSON(js)
		if err != nil {
			return nil, err
		}
		jcs, err := canon.JCS(cv)
		if err != nil {
			return nil, err
		}
		out = append(out, Vector{Case: c.Case, Src: []byte(jcs), Want: c.Want})
	}
	for _, c := range v.Raw {
		out = append(out, Vector{Case: c.Case, Src: []byte(c.Bytes), Want: c.Want})
	}
	return out, nil
}

// applyOp sets or deletes the member at path (object keys and array
// indexes) in doc.
func applyOp(doc any, path []any, value any, del bool) (any, error) {
	if len(path) == 0 {
		return value, nil
	}
	switch node := doc.(type) {
	case map[string]any:
		k, ok := path[0].(string)
		if !ok {
			return nil, fmt.Errorf("an object key that is not a string")
		}
		if len(path) == 1 && del {
			delete(node, k)
			return node, nil
		}
		child, err := applyOp(node[k], path[1:], value, del)
		if err != nil {
			return nil, err
		}
		node[k] = child
		return node, nil
	case []any:
		n, ok := path[0].(json.Number)
		if !ok {
			return nil, fmt.Errorf("an array index that is not a number")
		}
		i64, err := n.Int64()
		if err != nil || i64 < 0 || int(i64) >= len(node) {
			return nil, fmt.Errorf("array index %s out of range", n)
		}
		child, err := applyOp(node[i64], path[1:], value, del)
		if err != nil {
			return nil, err
		}
		node[i64] = child
		return node, nil
	}
	return nil, fmt.Errorf("a path through a scalar")
}
