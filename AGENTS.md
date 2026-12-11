# Notes for contributors and coding agents

## Extend what exists

Before adding a new component, page, pack, format or pin, name the existing one it extends. If none fits, say why in the PR; a new kind of thing needs the product owner's approval.

## Check before you push

Before every push: `scripts/check.sh --light`, the command in `.asg-local-check`
(asg-agent-team-ethan#844). It runs lint, vet, format and the DCO sign-off check, plus the tests the
commits since `origin/main` touch (`light_plan` in the script; `--plan` prints the selection for a
list of paths): almost any change outside `rust/` and `.github/` runs the whole of pytest
(`test_generate_go_packs.py` only when its inputs change), a changed Go package also runs
`go test -race`, and a shared input (`conformance-vectors/`, `go/packs/`) selects every language
that reads it. It needs Python 3.12, Go, rustup and network access.

Pull request CI runs the full suite, and a merge waits for it: `ci` (pytest, release helper tests,
the clean-room wheel on 3.11 and 3.12), `conformance` (Go, Rust, packs, pack sources),
`slow-suites` (the Python conformance and referee vectors and
`python/tests/test_generate_go_packs.py`), `publish-python` (build and `twine check`),
`vendor-drift`, `dco` and `neutrality` (which needs a CI-only secret). All but `ci`, `dco` and
`neutrality` run only on pull requests that touch their inputs. When a job you expect is missing or
skipped on the head, run `scripts/check.sh` with no argument, the full local check (Python 3.11
too, and about 450 MB of shallow clones, as the script's header says). A red run on main or a
nightly opens a `ci-red` issue.

## When the neutrality check fails

CI logs are public, so on every event a `neutrality` run that finds a term says only that it
failed, with no term, file or line. For the details, a maintainer who holds the term list runs `main`'s
`.github/neutrality_scan.py` locally on a checkout of the commit that failed, with the list in
`NEUTRALITY_TERMS` and `NEUTRALITY_REVEAL=true`, and does not paste the output anywhere public.

## Guard decisions with local-only fields stay on this machine

Some fields are sealed into a guard decision's `asg_payload` only so that later checks on the same
machine can match against it. They are listed once, in `LOCAL_ONLY_PAYLOAD_FIELDS`
(`python/capsule_engine/guards/capsule.py`): the deal an act was checked in, the item a sale is about,
what a money-in record returns and reverses, and the digest of a caller's equivalence key (the raw
key is never sealed; an order or invoice number is guessable from its digest). Those values can
describe deals with other counterparties, so a decision capsule carrying any of them never enters an artifact made for
another party. The fields cannot be stripped from a sealed capsule, because `capsule_id` covers
them. So every export path refuses such records, naming the fields and the record count and never
a value. Today those paths are `capsule bundle` (the bundle file and its verify link) and
`capsule guard dry-run --share` (the report file). `python/tests/test_local_only_payload_fields.py` enforces this.

One value is local-only by its prefix rather than its field: a `target` starting with
`LOCAL_ONLY_TARGET_PREFIX` (`payee-fp:hmac-sha256-profile-key:`, beside the field list). That is a
payee keyed per profile, one value for one merchant across all of a profile's deals, so it links
them. The same refusal names `target` for it; a per-deal target is not refused.
`python/tests/test_payee_fp_profile.py` enforces this.

Adding a field to `LOCAL_ONLY_PAYLOAD_FIELDS`, sealing a new locally matched field on a decision,
or adding a path that exports decision capsules needs the share boundary reviewed. A new export
path calls `local_only_refusal` and gets a test in that file.

The Go guard (`go/`) holds to the same boundary. It seals no decision capsule and exports none:
it decides, and its caller seals. `RecordFor` builds an in-memory record for the history the next
check reads. The profile-keyed payee target that `go/guard/record.go` builds is matched locally
and never appears in a reason or a report value; `go/guard/local_only_test.go` enforces this. A
Go path added later that writes report or bundle output for another party needs the same
share-boundary review, and a test that it refuses local-only fields, as a Python one does.
One id of another deal does leave the checker: with `--matched-capsule-id` (off by default,
capsule-engine#375), `guard check` names the record dedupe matched in another deal, to the host
that sent that history, for its own display. The engine puts it in no reason and no rule row; the
host must not seal or share it (capsulectl drops it, evidencebook#1472).

## The Go guard and the Python guard ship together

The target is that the Go guard is the reference and the Python port passes the vectors Go
writes, and that every pack has one home, evidencebook-skills, with this engine embedding the
compiled packs by digest. Today's flow still differs on both, as of 2026-12-04, and this section
describes today's flow until each move lands: Python writes the expected vectors
(`scripts/conformance_vectors.py:8-9`; moving to Go is
[capsule-engine#351](https://github.com/action-state-group/capsule-engine/issues/351)), and the served packs
are authored in this repository's catalog, from which `scripts/generate_go_packs.py:2-17` writes
`go/packs/` (moving to evidencebook-skills is
[capsule-engine#352](https://github.com/action-state-group/capsule-engine/issues/352)).

`go/` is the Go implementation of this repo's guard, and today the Python package writes the
expected decisions. A wicket or fold change lands in one PR with both implementations. CI (`conformance`) checks the
embedded packs and the ported definitions against the catalog, and decides the shared vectors
(`conformance-vectors/guard/v0`) with both: Python at the PR's head must write every expected
decision as committed, and Go must decide each the same, apart from the cases pinned in
`KNOWN-DIFFERENCES.json`. On a pull request the Python side is `slow-suites` (job `vectors`) and the
Go side is `conformance`. A behavior change re-writes the vectors
(`python scripts/conformance_vectors.py --write`) and changes Go in the same PR. When a served
pack cuts a new version, run `scripts/generate_go_packs.py` and then `--write`, which moves every
case to the new version, and re-pin any known difference that moved. A new check, or a
new version of one, needs a case that runs it, because the coverage gate fails otherwise. `go/packs/`,
`go/packs/embed.go`, `go/pack/registry_gen.go` and
`go/guard/testdata/engine-definitions.json` are generated by `scripts/generate_go_packs.py`; run
it whenever a served pack (everyday, seller, inference) cuts a new version. Each pack's `pack-source.yaml` has one
source today (until capsule-engine#352): the catalog for the current version, and the `go/packs/<pack>-<version>` directory for a
frozen one. A live pack is authored as `pack-source.yaml` (`scope: {kind: live}`), never as a new
`pack.yaml`, which is a deprecated read path (#252); CI (`pack-sources`) compiles every
`pack-source.yaml` with evidencebook-skills' `pack_compile.py` and checks its Evidence Contract and
its `definition_digest` against this engine. The copies under `python/tests/fixtures/packs/` must match `go/packs` byte for
byte, and `generate_go_packs.py --check` fails CI on any drift. The design is
`docs/design/go-guard-module.md`.

The guard and the replay read an `x-deal-v1` record beside `x-deal-v0` (#301): one profile block per
record, read by `profileBlockOf` in Go and `_block` in Python, the version rule restated from
evidencebook's `dealprofile.Version` because evidencebook requires this module (an import would be
a cycle). `conformance-vectors/guard/v0/x-deal-v1-vectors.json` pairs one purchase sealed both ways,
and `go/guard/testdata/x-deal-v1-fixtures` holds evidencebook's released Appendix A records, both
readers decoding every one. A change to what evidencebook's profile calls a block or a record type
moves both readers in one PR.

## The admission evaluator ships in Go and Rust together

`go/admission` and the `admission` module of `rust/capsule-engine` are one evaluator
(capsule-engine#265). A change to either lands in the same PR with the other, and both decide
`conformance-vectors/admission/v0` the same: `cases.json` (verdict, source, tier and the
SHA-256 of the decision block's JCS bytes, written by `go test ./admission -update`),
`refusals.json` (what the loader refuses, by edit or by bytes) and
the `admission-*-<version>/` pack copies (each pack version's `pack-definition.json`, with its
fixtures when the source pack has them, copied from evidencebook-skills at the commit
`PROVENANCE.json` names; a version stays while a consumer pins it). The evaluators read no YAML:
an admission pack is authored as `pack-source.yaml` and compiled by evidencebook-skills'
`pack_compile.py` to `pack-definition.json`, JCS bytes pinned by `pack_id` and
`definition_digest` (their SHA-256), and that is all a loader reads. The test packs'
`.json` files under `packs/` are compiled the same way from the `.yaml` beside them. A
change to what a loader accepts changes the lint there (`scripts/admission_pack.py`) in a
PR of its own. `Card.Controller` is the caller's input and is read as given: the caller verifies a controller
binding before filling it, and `card.controller_declared` and `card.controller_trusted` inherit
that check (capsule-engine#284; the engine verifies none until evidencebook#193 lands). The
inference-service-history reader takes the requester's coverage ask, exactly one of an
`expected_pin` or a `min_freshness` by size or by time (`CoverageAsk`), and refuses an anchor that
does not meet it as `anchor_match`. The decision block is about one counterparty: it is local-only, as
the first section says, and no path here exports it.

The Rust crate also holds `guard`, the Rust port of the guard for the inference pack, which
decides `conformance-vectors/guard/v0/inference.json` (CI job `rust`). It reads the pack from
`go/packs`, so a new inference pack version moves Rust too.
