# capsule-engine Go guard

> **Deprecated.** This module has moved to `github.com/action-state-group/actionstate/engine/go`. v0.10.1 is the last release under this path and changes no code.

`github.com/action-state-group/capsule-engine/go` is the Go implementation of
this repository's guard. The Python package (`../python/capsule_engine`) is the
reference; these packages decide the same actions the same way, and
capsulectl plugins compile them in.

| Package | What it is |
|---|---|
| `canon` | JCS canonical JSON values, used by every digest |
| `pack` | the pack runtime: loading a pack, its wicket and fold definitions and their digests, pinned at the digests the engine computed |
| `packs` | the embedded pack versions the Go guard serves (everyday, seller, inference), generated from `../python/capsule_engine/packs/catalog` |
| `guard/external` | `guard check`'s evaluation: one external-check-input/v0 in, one external-check-result/v0 out |
| `guard` | the engine: every ported wicket check, the action-class gate, folds, deal records and history, external-check-input/v0 envelopes, sale bundles, and the per-rule report |

`portedDefinitions` (`guard/engine.go`) is the exact list of wicket and fold
definitions, by id and digest, that this code implements. A pack citing any
other definition is refused (`ErrNotPorted`), so a changed definition is never
run under an old port.

## What the caller decides

The module holds no product's choices. The caller passes:

- which pack version to check each party role against (the module has
  `pack.LoadEveryday038`, `pack.LoadSeller015`, ..., and no default);
- the catalog a source holding only its `pack-source.yaml` resolves against (`pack.LoadPath(dir,
  pack.Catalog{...})`);
- the copy audiences it reads a carried thread's report for
  (`guard.SaleVerification.CopyAudiences`; nil reads the engine's);
- the schema id it writes a `guard.CheckReport` under (`Report` leaves it
  empty).

## The embedded packs

`packs/` is generated: `python scripts/generate_go_packs.py` writes it from
the catalog, together with `packs/embed.go`, `pack/registry_gen.go`,
`packs/engine/` (the action taxonomy and its PROVENANCE.json) and
`guard/testdata/engine-definitions.json`. Do not edit them by hand. A pack
version directory, once written, is frozen, so an older pinned pack keeps
loading at its digest. When the catalog cuts a new version of a served pack,
run the generator in the same change.

## Admission from outside Go

`cmd/capsule-engine` runs the admission evaluator for a caller that is not Go:

```bash
go install github.com/action-state-group/capsule-engine/go/cmd/capsule-engine@vX.Y.Z
capsule-engine admission evaluate --pack pack-definition.json [--pack-id ID --digest SHA256] [--input FILE] [--admit FILE] < input.json
```

`--pack` is a compiled admission `pack-definition.json`; with `--pack-id` and `--digest` it must be
exactly that pack. The input is JSON read from `--input` or stdin, in the form of a vector's `input`
(`conformance-vectors/admission/v0/cases.json`, `admission.DecodeInputs`): unknown members and
times that are not RFC 3339 are refused. Stdout is one JSON object: `verdict`, `source`, `tier`
(null when none), `band`, `rows`, `asks`, `pack` (`id`, `digest`), `block` (the admission_decision
block as JCS text) and `block_sha256`. Exit status 0 means a decision was made, whatever its verdict;
2 means none could be (usage, unreadable or refused pack, pin mismatch, unusable input), with nothing
on stdout and one line on stderr. The decision is about one counterparty and is local-only; the
command prints it to the caller's stdout and exports nothing. `cmd/capsule-engine` tests it over
every shared vector.

With `--admit FILE`, stdout also holds `admit`, the decision as the body of an x-deal-v1 `admit`
record for the caller to seal in its own journal (evidencebook `dealprofile/x-deal-v1/PROFILE.md`,
`admit`; capsule-engine#303), and `admits_deal`. The file holds what only the caller has:
`{"asks": [hex], "answers": [hex], "card_digest": hex}`, the SHA-256 digests of its own `ask` and
`answer` deal records of this admission and of the JCS bytes of the card document it read; unknown
or missing members are refused. The body's `rows` are every row that applied to the deal's tier, whatever
its result (a row not read included), as the pack names them, and its `nonce` is drawn fresh from `crypto/rand` on every run. `admit` is null for a decision
without a tier (a NO), which is not sealed. `admits_deal` says whether an agreement may cite the
admit: true for GO and for LIMIT at a tier that holds the deal's band, false otherwise. The library
call is `Decision.Admit(AdmitRefs)` (Rust `Decision::admit`), decided the same in both languages over
`conformance-vectors/admission/v0/admit.json`.

`capsule-engine admission validate --pack pack-definition.json [--pack-id ID --digest SHA256]`
loads the pack exactly as `admission evaluate` does (`admission.Load`, or `admission.LoadPinned`
with the pin) and decides nothing. A `--pack-id` or `--digest` given empty is refused, on both commands. Exit 0 prints one JSON line, `{"kind": "admission", "pack_id":
..., "definition_digest": ...}` (the SHA-256 of the pack file's bytes, the value `--digest` pins); exit 2 prints nothing on stdout
and the loader's refusal as one line on stderr, so a pack author or tool learns whether the
evaluator accepts a pack without a copy of the loader. Its tests run the loader's whole refusal
corpus (`conformance-vectors/admission/v0/refusals.json`) through it. It reads only the compiled
pack: compiling a `pack-source.yaml` stays with evidencebook-skills' `pack_compile.py`. A live
(guard) pack is validated by the Python package's `capsule-engine packs validate --pack DIR` (pip
`capsule-engine`), because the live loader is Python's; its `definition_digest` is the SHA-256 over
the canonical definition, not over the file's bytes. On every command
here a refusal is one line: line breaks in an error read `; `, and other control characters are
escaped.

## A rules checker for a deal profile

`capsule-engine guard check [--pack ID]` reads one `external-check-input/v0` on stdin and prints one
`external-check-result/v0`: the record and its history checked with this module's guard, one finding
per rule, caps as one finding per limit (`r05-spending-limits#per_purchase`, `#7d`). It is a deal
profile's rules checker (`capsulectl profile update --rules-checker FILE`, pinned by sha256). A
finding that moved the decision carries `disposition`, `ask` or `deny`: what the engine did with that
rule's result on its own (`guard.RuleResult.Disposition`). It is the engine's effective disposition,
not the pack's declared `DO`, `ASK` or `NEVER`: a declared ASK on an integrity check such as `dedupe`
still refuses, a first-time merchant asks whatever the rule declares, and nothing asks on an action
class with no approver. Every failing finding carries one; so does a check that held or refused the
action without failing (a caps window the history cannot decide, a check that fails closed); a pass
carries none. An escalation has only `ask`; a `deny` finding means the verdict is `deny`. The
packs and the two schemas are embedded, so the binary stands alone; the schemas are evidencebook's
public copies (`guard/external/schemas/PROVENANCE.json`). The pack is `--pack`, else the
input's `rules_pin`, else its `party_role` (a buyer, or no `party_role`: `asg/everyday/0.3.10`; a seller:
`asg/seller/0.1.5`). Those defaults are fixed in `partyPacks` (`guard/external/external.go`) and move only by a change there, so a deal that must run another embedded version names it with `--pack` or a `rules_pin`. A `party_role` with no pack leaves the action unevaluable: no pack runs, and the `not_evaluable` result carries the buyer pack's id and digest because a result must name one (the goldens hold the same). Exit 0 means a result was printed; exit 2 means none could be, with one line
on stderr that names no value from the input. It applies the pack's own caps limits, and a person's own when the host passes `--limits PROFILE.json` (a `policy-profile/v0` of limits the host says the person set; a failing finding of such a limit says `" you set"`). A period the person set no limit for falls to the pack's default, as before, unless the host names it in `--unchecked-caps per_action,window` (either or both): that period is not compared, gets no finding (never a `pass`), and the engine's caps evidence names its `limit_source` as `host_left_unchecked`. The flag is refused for a period the `--limits` file also sets; the policy-profile format is unchanged (capsule-engine#340). The result names the pack it ran (`ruleset_id`, `definition_digest`), so a default chosen by role is always visible. With `--matched-capsule-id`, dedupe's finding for a repeat in another deal also carries `matched_capsule_id`,
the earlier record's capsule id from the history sent, so the host can show the person that deal. The engine
puts it in no reason or rule row; the host must not seal it or send it to a counterparty. It is off by default, since a
host whose copy of the result schema lacks the member refuses the whole result. The output is held
byte for byte to `guard/testdata/emit/golden/` by `TestGuardCheckGoldens`. It is a subcommand of
`capsule-engine` rather than the `capsulectl-engine` plugin's `engine check`, which checks an
`engine-ruleset/v0` and runs no pack.

A Go caller that must run the same evaluation, for example to replay a check over a recorded input, calls `external.Check` (package `guard/external`) with the input, a pack id, the limits profile's bytes and the unchecked periods; the command itself calls it. `external.WithMatchedCapsuleID()` does the same as the flag, with the same rule: the id is for the host's own display only.

## Running it

```sh
GOWORK=off gofmt -l .
GOWORK=off go vet ./...
GOWORK=off go test ./...
```

From the repository root, `python scripts/generate_go_packs.py --check`
checks the embedded tree against the catalog, and
`python scripts/conformance_vectors.py --check` holds the Python engine to the
shared vectors that `guard/conformance_test.go` holds this module to.
`guard/report_golden_test.go` holds the per-rule report's wording to
`guard/testdata/report-goldens.json`. After a deliberate wording change, run
`go test ./guard -run TestReportGoldens -update-report-goldens` and review the
diff. CI runs `go test ./...` (which includes `guard/conformance_test.go` and
`guard/report_golden_test.go`) and `generate_go_packs.py --check` on every push
to `main` and every pull request that touches `go/`, `python/`, `rust/`,
`scripts/`, the vectors or the workflow (`.github/workflows/conformance.yml`),
and `conformance_vectors.py --check` nightly, on manual runs, and on pushes to
`main` and pull requests that touch its inputs
(`.github/workflows/slow-suites.yml`).

## Versions

Tags are `go/vX.Y.Z` (see `../RELEASING.md`). A tag pins the embedded pack
set and `portedDefinitions`; `CHANGELOG.md` lists what each tag adds. The
design is `../docs/design/go-guard-module.md`.
