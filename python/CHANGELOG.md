# Changelog: capsule-engine (Python)

The Python package, released to PyPI as `capsule-engine` under `python/v<version>` tags. The Go
module has its own changelog, `go/CHANGELOG.md`.

## Unreleased

## 0.4.1 — 2026-12-15

- Deprecated (evidencebook#1290): the PyPI description now says the package moved to https://github.com/action-state-group/evidencebook, folder `engine/python`. This is the final release from this repository (0.4.1; the Go module's is go/v0.10.0).

- Added (capsule-engine#348): `capsule-engine packs validate --pack DIR` loads a live pack with `load_pack_dir` and prints `{"kind": "live", "pack_id": ..., "definition_digest": ...}` (SHA-256 over the canonical definition, the digest a manifest's `PackRef.digest` cites), or exits 2 with `capsule-engine packs validate: pack refused: <reason code>: <message>` on one stderr line (`... pack could not be read: ...` for an unreadable file). The digest is computed inside that refusal, so a value the canonical form cannot hold is refused with its code, and a member of a type the loader does not check by name (a list for `holds_integration`) is refused as `malformed_pack` rather than printing a traceback. The loader now refuses a `pack-source.yaml` whose `obligations` is not a list (`malformed_pack`) or whose `requirement_tier` is not a string (`invalid_tier`); both raised `TypeError` before.

- Removed (capsule-engine#343): the catalog packs `asg/eu-ai-act-obligations/0.1.1` and `asg/eu-ai-act-deterministic/0.1.0`, the TRACE field map `eu_ai_act_trace_field_map` and `scripts/generate_eu_ai_act_trace_fixtures.py`. The EU AI Act obligation rows now live in one pack, evidencebook-skills `eu-ai-act-obligations` 0.4.0 (evidencebook-skills#710, #721). The register compiler keeps the EU register as a test vector under `python/tests/fixtures/register-vectors/eu-ai-act-obligations/`, and the TRACE reader and attainment tests run on a neutral sample pack. The countersign profile id `asg/eu-ai-act-obligations/1` is unchanged.
- Added (capsule-engine#327): pack `asg/everyday/0.3.10`, citing `counterparty_seen_before/5.0.0` (definition digest `a8dbea32...8df5`) in place of 4.0.0. On a history that may be missing acts (the live history's `incomplete` record), a purchase with no earlier act counted to its payee is no longer failed as a first-time merchant: the check records `n/a` in scope with the reason that the history supplied is incomplete, and the engine asks rather than allows, as caps does on that history (`CheckOutcome.asks_when_unevaluated`; `GuardDecision.asked_unevaluated_checks` now names `counterparty_seen_before` too). The outcome does not change: the first-time merchant 4.0.0 reported asked the same way (rule 6 asked on that history). A counted earlier act still passes, a complete history with none still fails, and a purchase naming no payee still fails as no payee named. Rules r02 and r06 say so. 0.3.9 is frozen, citing 4.0.0, and `recipient_seen_before` is unchanged.

- Added (capsule-engine#301): replay reads x-deal-v1 records (evidencebook v0.18.1) beside x-deal-v0. `_block` and `act_view` finds the one profile block; a v1 `perform` or `settle` is read as an act step and `detail_change` as `change`; the journal and journey overlay records that keep v0's bodies (`check`, `claim`, `message` and the rest) read as their v0 namesakes. A v1 `settle` in a history counts at the amount of its capsule's `settlement` member (a payer leg is money out, a payee leg money in, `body.reverses` the act reversed). Fails closed: a payer `settle` with no readable settlement member, and a history act whose record names two profile blocks, an unknown profile version, or a v1 block that does not name itself, is unread (a history entry the window cannot leave out), and a checked record in that state carries a `deal_id_conflict`, so the engine refuses it rather than reading it as no deal. A settlement amount above 2^53-1 is unreadable (the Go guard holds the same bound). `x-deal-v0` records are read as before.

## 0.4.0 — 2026-11-19

Python 0.4.0, a minor release with breaking changes: live packs are authored as `pack-source.yaml` (#252), the leftover capsule-ledger names are gone (#177), and the contract-named referee, the countersign pack module and `packs evaluate` are new. Reading `pack.yaml` and the `CAPSULE_LEDGER_*` variables are deprecated and will be removed in 0.5.0.

- Added (capsule-engine#160, #293): the countersign pack module `capsule_engine.countersign.CountersignPackModule`, which checks a payload-free v2 bundle for the profiles `asg/outcomes/1` and `asg/eu-ai-act-obligations/1`: a `method_freeze` record and a `declared_count` record, each result named after the record's `action_type`, using capsule-anchor's five result words. A holder may disclose one `declared_count` record's payload; a disclosure that does not match its sealed digest, or is not the closed shape, is refused (`DisclosureRefused`). `capsule-engine packs` gains a preflight for it. Its results validate as capsule-anchor's `CheckResult` through `recompute_statement` and keep the declared count out of every result's `detail` (#294, #295). It declares `reads_disclosed_kinds = frozenset({"declared_count"})`, the kind capsule-anchor (after its #100) requires a profile's module to name before it reads a `disclosures` overlay, and its `DisclosureRefused` subclasses capsule-anchor's `DisclosureRefused` when capsule-anchor is importable, so the anchor answers a refusal with a 422 (still a plain `ValueError` subclass otherwise; no new dependency) (#296).
- Changed (capsule-engine#290): now requires agent-action-capsule 0.16.0 or later.
- Added (capsule-engine#269): `StoreHistory.log` and `StoreHistory.artifacts` give read access to the open store's CLL entry log and artifact store, so a caller holding a store directory reuses `open_store` instead of re-deriving its layout; `LOG_FILE`, `ARTIFACTS_FILE`, `TRUSTED_KEYS_FILE`, `NAMESPACE` and `parse_instant` are now in `capsule_engine.guards.history.__all__` and are supported API. They are the raw stores and layout names: `log` and `artifacts` are for reading only (a write through them bypasses the history's lock and its artifact-put-then-append order), and a change to the store layout will be a breaking change announced here.
- Added (capsule-engine#286): `capsule-engine packs evaluate --pack DIR [--input FILE]` decides a live pack's rows on a list of actions (`{"actions": [...]}`, `at` read as the action's timestamp) in order on a throwaway ledger and prints, as JSON, each row as `met`, `not_met` or `not_evaluable` after the last action, with the last `decision` (`allow`, `deny`, `escalate` or `not_evaluable`), the engine version and the pack's id and digest. Every action needs `at`; `action_class` defaults from the pack's `action_semantics`; a pass on an unevaluable decision, a row no check measures and a declared outcome are `not_evaluable`; a row whose rule is out of scope for the last action is listed under `excluded_not_applicable` (`{row, reason}`), not in `rows`; an in-scope row whose check could not run (a field it needs is absent, the taxonomy differs) stays `not_evaluable`, as the Evidence Contract's NOT_APPLICABLE is never spelled `not_evaluable` (capsule-engine#288; the top-level key `verdict` is renamed `decision`, unreleased). An unloadable pack or unusable input exits 2 with the reason on stderr.
- Changed (capsule-engine#177): leftover capsule-ledger names are gone. The MCP server's
  `serverInfo.name` is now `capsule-engine` (it was `capsule-ledger`); clients key their config on the
  name the user picks, so only a client that matches on `serverInfo.name` needs the new value. The three
  pack `AI-BOOTSTRAP.md` files import `capsule_engine.*` (the `capsule_ledger.*` imports they named do not
  exist), and the funnel report and the telemetry disclosure say capsule-engine. The environment
  variables are renamed `CAPSULE_ARM`, `CAPSULE_TELEMETRY`, `CAPSULE_TELEMETRY_SINK_PATH` and
  `CAPSULE_STATE_DIR`; the old `CAPSULE_LEDGER_*` names are still read when the new one is unset, and are
  removed in 0.5.0. Telemetry state moves to `~/.local/state/capsule-engine`; an install whose state is
  still in `~/.local/state/capsule-ledger` keeps reading it until the new directory has state.

- Changed, breaking (capsule-engine#252): one pack format. A pack is authored as `pack-source.yaml` with
  `scope: {kind: live}`, the format evidencebook-skills' `pack_compile.py` compiles to an Evidence
  Contract. It is the `pack.yaml` shape plus `pack_version` (the version in `pack_id`) and, on each
  cited wicket, the `check` it implements, which must match the cited definition; an obligation may
  carry `requirement_tier`. None of these is in the definition digest, so every pack keeps its
  digest and its verdicts. Every catalog pack, and every frozen everyday, seller and inference
  version, now ships as `pack-source.yaml`, so code that opens their `pack.yaml` directly finds none;
  `load_pack_dir` reads `pack-source.yaml`, and refuses a directory holding both files. `is_pack_dir`
  and `pack_file` are new.
- Deprecated (capsule-engine#252): reading `pack.yaml`, kept for packs authored outside this
  package; removed in 0.5.0.

- Added (capsule-engine#271): the contract-named referee, `capsule_engine.referee` and
  `capsule-engine referee judge`. A deal's terms name the referee by key, and each party's book key,
  deal and pack; both halves must open to the same entries. Given both halves, the openings of their
  commitments, each party's own deal records and the settlement legs, it seals one Evidence Result
  in the referee's book. The Result judges the shared deal terms under `ec:deal-terms@1`
  (`price-agreed`, `item-agreed`, `delivered-before-expiry`, `paid-before-release`) and each
  party's own pack over that party's own records of that deal, never the other party's pack. A
  rule its pack declares `declared_not_measured` reads `not_evaluable` and names the field it waits
  on. A missing or unusable input is `not_evaluable`, never `not_met`. The Result cites digests of
  the halves, legs, records and pack definitions only, never a decision's evidence. The same inputs
  give the same bytes. `verify_referee_result` is the receiving party's check.

## 0.3.0 — 2026-10-31

Python 0.3.0, a minor release with breaking changes: the engine reads and writes its records
through a `History` over the artifact store (#255, #257), and the bundle viewer, console and report
renderer are removed (#175, #254). It also adds the `rate_cap` check, the `required_fields` check
and the `asg/inference/0.1.0` pack (#263, #264). Its capsule-emit and checkpointed-local-log
requirements are PyPI versions again, not GitHub revisions.

- Added (capsule-engine#263): the `rate_cap` check and its wicket `rate_cap/1.0.0`. It compares the
  advertised input and output rates of the peer an inference is bought from, in millisatoshis per
  million tokens (mesh-llm's `Pricing` units), with `max_input_msat_per_million` and
  `max_output_msat_per_million`. A rate over its cap fails, naming the cap; an action missing a rate
  is `n/a` in scope and refused (fails closed, verdict `not_evaluable`). Both caps default to
  2^53-1, so the wicket bounds nothing until a profile sets them.
- Added: two normalized action fields, `input_msat_per_million` and `output_msat_per_million`
  (`Action`, sealed on the decision, and in the field basis a pack may bind to). Additive: a record
  without them keeps its bytes.
- Added: the `asg/inference/0.1.0` pack, a node's basic policy before it buys one inference: action
  type `inference.purchase` in the existing class `money.purchase`, citing `rate_cap/1.0.0`,
  `counterparty_list/1.0.0` and `dedupe/1.0.0`. Every rule declares NEVER. It ships no price bound.
- Added: `policy-profile/v0` may set `rate_cap.max_input_msat_per_million` and
  `rate_cap.max_output_msat_per_million` (`policy.profile.RATE_CAP_KEYS`), refused unless the
  installed `rate_cap` wicket declares them. They lay over the wicket's config at install, as
  `counterparty_list`'s values do.
- Added: the `required_fields` check (`guards/checks/required_fields.py`). An action whose `verb`
  names one of its pack's action types (`action_semantics`) is refused when it lacks a field that
  type requires: `n/a` in scope naming the field, fails closed. A capsule's own `action_type` stays
  `fyi` or `decide`. An action whose verb names no pack type gets no constraint, so every existing
  decision keeps its bytes. `GuardEngine(required_fields=)`, `packs.install.required_fields`.
- Added: an `action-ledger` conformance input may name its served pack and carry a canonical
  profile, installed and activated before its steps (`decide_steps(profile=)`). A coverage
  exemption may name the one pack it applies to. New set `conformance-vectors/guard/v0/inference.json`.

- **Breaking** (capsule-engine#255, ledger removal step 3): the engine reads and writes its records
  through a `History` (`capsule_engine.guards.history`) instead of a `cll.ledger` ledger, and
  imports nothing from `cll.ledger`. Each check asks the history for the records that can bear on
  it, by equality on indexed fields and, for dedupe, the window's start; its rule over them is
  unchanged, and every shared conformance vector decides as before. `StoreHistory` reads and writes a
  store directory: a checkpointed-local-log entry log beside capsule-emit's artifact store. A record
  is written with artifact `put`, then log `append`, and carries a producer envelope signed with
  an Ed25519 key derived from the operator's signing secret (`producer_identity`), never written to
  disk; the directory lists the public keys it trusts (`trusted_keys`). Opening it with a new
  secret adds that secret's key, and nothing removes one. A routine rotation keeps the old key, since
  the store reads a record only while its signer's key is listed; a key is deleted by hand only when
  its secret leaked, and every record it signed then fails to read (capsule-engine#258). A store
  whose log commits a record its artifact store does not hold is refused at open. A ledger
  directory written by an earlier release is not converted: it is refused as "not a store
  directory" (never opened as an empty store) and read with that release. `MemoryHistory` holds
  records in memory and replaces the temporary ledgers a live check, a replay and a sale's check
  used to write.
  - `GuardEngine`, `HoldEngine`, `build_engine`, `record_pack_activation`, `ConversationSession` and
    `ToolCallLane` take `history=` in place of `ledger=`. The checks, `history_ledger`,
    `build_key_timeline`, `find_latest_activation`, `activation_records`, `read_caps_limits` and the
    conversation readers take a `History`. A record is a `HistoryRecord` (`seq`, `capsule`,
    `capsule_id`); `append` takes no `consequential=`.
  - CLI: `guard dry-run --ledger`, `verify --ledger` and `init --ledger` are now `--store`, and
    `$CAPSULE_LEDGER` is now `$CAPSULE_STORE`, read by `verify` and the MCP server. `guard dry-run`
    still reads a JSONL file of capsules or a capsule bundle. A tenant's records are in
    `<tenant>/store`, not `<tenant>/ledger`. `bundle` is unchanged: it still reads a capsule-emit
    ledger with `--ledger`.
  - MCP: `ledger_query` rows no longer carry `consequential`.
  - The tau2 airline reference seals its policy checks with `capsule_emit.produce.seal`, which
    writes nothing, and records them in its own history.
  - The package requires `capsule-emit>=0.14.0,<0.15` (the artifact store index and `produce`,
    capsule-emit#381, #382) and `checkpointed-local-log>=0.8.0,<0.9` (the entry count,
    checkpointed-local-log#98), both published to PyPI.

- **Breaking** (capsule-engine#175): the engine's three rendering surfaces are removed. The engine
  computes; pages are drawn by capsule-viewer. Removed released verbs and entry points:
  `capsule-engine console`; `capsule-engine bundle --with-viewer` and `--viewer-out` (the bundle file
  and its verify link are unchanged); the `capsule_engine.bundle_viewer` and `capsule_engine.console`
  packages; `capsule_engine.report.render` (`render_report_html`, `encode_fragment`, `decode_fragment`,
  `TelemetryConfig`) with its `verify.js`. There is no like-for-like replacement here. To draw an
  evidence file, use `capsule_viewer.evidence_report.render_report_html(bundle, check)` or
  `check_and_render(bundle)`; these draw a bundle, not a dry-run report. `guard dry-run` now writes the
  report as JSON (the former `to_fragment_payload` is `capsule_engine.report.to_payload`) and no page is
  drawn for it today. An existing `--out report.html` now gets JSON inside a `.html` file; the default
  `--out` is `dry-run-report.json`. Rows carry capsule bodies only with `--share`, still refused when one
  holds a local-only field, and `--share` no longer prints a URL. `--telemetry-opt-in` and
  `--telemetry-endpoint` are removed with the HTML beacon, and `CAPSULE_LEDGER_TELEMETRY_ENDPOINT` is now
  ignored without a warning. Drawing a withheld payload beside its digest moves to
  action-state-group/capsule-viewer#105.
- Changed (capsule-engine#253): the vendored CPB registry (`registry/cpb_registry.json`, `conventions.json`) is re-vendored from scitt-payload-binding fa57e7c; the machine-mandate action-hash field set gains `member`.
- Changed (capsule-engine#234, ruling A on #214 hold A): under spend.weekly/3.1.0, a live check's
  history now lets a cancel or refund free the headroom of the partial charge it cites. It lowers
  that charge's counted amount by the amount it returns, never below the charge's sealed
  `spend_minor`. It must state the money moved in, cite the charge's `capsule_id` under chain
  relation `supersedes`, carry the charge's operator and developer, and be sealed between the
  charge and the check; nothing is matched on amount, merchant or time alone. Any other
  cancel or refund frees nothing, as before. The fold, its definition and the packs do not
  change, and nor does any sealed record shape: the lowering is applied to the charge's executed
  record (`report/replay.py` `_history_freed`). The caps evidence still counts such a reversal
  as unlinked. Frozen folds (spend.weekly/3.0.0 and 1.0.0) are unchanged. Go does the same
  (go/CHANGELOG.md); new vectors in `history-spend.json`.
- Changed (capsule-engine#182): `packs.obligation_results` words an `action_class_gate` rule's reason
  without a selector or an action-class name. Rules 11 and 12 read "Asks: first time sharing your
  {class} with {party}", filled from the role and classes the `recipient_role` check recorded
  (a sentence about "your details" and "this recipient" when it recorded none); every other gate
  rule says "This rule does not apply to this action.", "Asks: this kind of action needs your
  approval first." or "The rules do not recognise this kind of action, so it is held.". A rule's
  result and the sealed constraint reasons and evidence do not change.
- Added (capsule-engine#182): catalog packs `asg/everyday/0.3.9` and `asg/seller/0.1.6`, wording
  only. Rule 3's statement leads with "Your details go only to the merchant filling your order, a
  listing platform, or you", and both packs define a platform once: the marketplace, booking site or mail
  relay between you and the other party. Ids, checks and definitions are unchanged, so no rule decides
  differently; the definition digests move (everyday `acb8a0f7...`, seller `5e112a7f...`). 0.3.8 and
  0.1.5 stay frozen under `tests/fixtures/packs` and `go/packs`.

## 0.2.0 — 2026-10-23

- Added (capsule-engine#162, #235): `capsulectl-engine`, a capsulectl plugin (`cli-plugin/v1`).
  `capsulectl engine check --ruleset FILE` reads one external-check-input/v0 on stdin and prints
  one external-check-result/v0, tier `recomputed`, with a finding per clause of an
  `engine-ruleset/v0` JSON file (`schemas/engine-ruleset-v0.json`). The result's `definition_digest`
  is SHA-256 over the JCS bytes of the ruleset. The same launcher pins as a deal profile's rules
  checker. The first check is `record_type_coverage/1` over the history; an empty declaration is
  `not_applicable`, never a verdict. See docs/WHATS-IN-THIS-REPO.md.
- Changed (#235): `evaluate_record_type_coverage` counts only a string as a kind. An object or a
  list at `kind_field` raised `TypeError`; it is now not a kind.
- Changed (capsule-engine#217, #229): `GuardDecision.verdict` of a decision held only because the
  caps window could not be evaluated (`asked_unevaluated_checks`), with nothing failed and an
  approver for the class, is its outcome, `escalate`, no longer `not_evaluable`. With no
  approver the decision is still refused (`deny`) and its verdict is still `not_evaluable`.
  Outcomes and sealed capsules do not change.
- Changed (capsule-engine#214 hold A, #233, Steven's ruling A): what the caps window
  counts for an accepted act in a live check's history (and, under spend.weekly/3.1.0, in a
  replay), where it can now only rise.
  - An accepted act that seals no `spend_minor` counts at its stated `amount_minor`, never below
    0, under every fold. Under the frozen spend.weekly/3.0.0 and 1.0.0 (everyday 0.3.4 and 0.3.5,
    seller 0.1.0 and 0.1.1) it was left out of the total.
  - Under spend.weekly/3.1.0 (everyday 0.3.6 to 0.3.8) an accepted act counts at the larger of
    its stated `amount_minor` and its `spend_minor`, in a live check's history and in a replay's
    record of an executed act. It counted at the stated amount, so a spend above it was left out.
    A partial charge (spend below the stated amount) still counts at the stated amount.
  - Under 3.0.0 and 1.0.0 an act that seals a `spend_minor` still counts at it.

  Outcome change: such a check can move from allow to escalate (asking for approval), or to deny
  with no approver for the class, and under 3.1.0 a cap that passed on replay can now fail. The
  engine now decides as the Go guard (go/v0.1.3) does. A live history's record of such an act
  carries the stated amount as `stated_amount_minor` (ledger state, never sealed, never read by
  dedupe).

## 0.1.0 — 2026-10-23

- First PyPI release of the package. It installs the `capsule_engine` package and the
  `capsule-engine` command.
