# SPDX-License-Identifier: Apache-2.0
"""``capsule-engine packs`` verbs -- the packs-runtime's own CLI surface.

  propose -- the GENERIC, READ-ONLY "would this pack
             work" measurability report for ANY pack: resolves/MISSING-
             INSTRUMENT per outcome, from the pack's own tier/mode/
             evidence_instrument fields, over a JSONL corpus. Ported from
             capsule-ledger's ``capsule setup propose --pack`` (moved here
             -- the packs runtime's home) --
             this mode never touches ``.capsule-setup/`` and persists
             nothing, so it carries no dependency on the setup/Candidate
             machinery that stayed in capsule-compiler.
  preflight -- the countersign pack checks (method_freeze, declared_count)
             run locally on a bundle before a countersignature is requested.
  evaluate -- decide a live pack's rows on a list of actions, as JSON (the
             entry point for ``terms test``): met / not_met / not_evaluable
             per row after the last action, plus the engine version.
"""
from __future__ import annotations

import argparse
import json
import sys
from pathlib import Path

from ..packs import PackDefinitionError, load_pack_dir
from ..packs import measurability_report as pack_measurability_report
from ..packs.errors import MALFORMED_PACK

__all__ = ["add_parser"]


def _load_units_jsonl(path: str) -> list[dict]:
    units = []
    with open(path, encoding="utf-8") as fh:
        for line in fh:
            line = line.strip()
            if line:
                units.append(json.loads(line))
    return units


def _cmd_packs_propose(args: argparse.Namespace) -> int:
    """READ-ONLY: prints resolves/MISSING-INSTRUMENT per outcome, persists
    nothing -- there are no T1 declarations to confirm afterward. Confirmable
    persistence for a generic pack is a separate design decision (a
    MeasurabilityRow is not a Candidate/ProposedOutcome), not built here."""
    if args.corpus is None:
        print("capsule-engine packs propose: --corpus is required", file=sys.stderr)
        return 2
    if args.entity_key is None:
        print(
            "capsule-engine packs propose: --entity-key is required (no default -- names the unit field "
            "identifying a repeat entity for fold_counterparty/fold_cohort rows, e.g. task_id, session_id)",
            file=sys.stderr,
        )
        return 2
    try:
        pack = load_pack_dir(Path(args.pack))
    except PackDefinitionError as exc:
        print(f"capsule-engine packs propose: pack failed to load ({exc.reason}): {exc}", file=sys.stderr)
        return 1

    units = _load_units_jsonl(args.corpus)
    key = args.entity_key
    try:
        report = pack_measurability_report.build_measurability_report(
            pack, units, entity_key=pack_measurability_report.entity_key_field(key)
        )
    except pack_measurability_report.MissingEntityKeyField as exc:
        print(f"capsule-engine packs propose: {exc}", file=sys.stderr)
        return 2

    print(f"pack: {pack.pack_id}")
    print(f"corpus: {args.corpus} ({len(units)} unit(s))")
    print(f"entity_key: {key}")
    print("READ-ONLY report -- no declarations persisted")
    print()
    print(pack_measurability_report.render_terminal(report), end="")
    return 0


_EVALUATE_RESULTS = {"pass": "met", "fail": "not_met"}
# The placeholders a case's actions take when they name no operator or developer.
_EVALUATE_PRINCIPAL = "case-operator"


def _evaluate_step(raw: object, pack) -> dict:
    """One case action as ``decide_steps`` takes it: ``at`` is the action's
    ``timestamp``, ``verb`` defaults to ``action_type``, and operator and
    developer default to placeholders, and ``action_class`` to the one the
    pack's ``action_semantics`` declares for the action's ``verb``. A key that is
    not an ``Action`` field is refused rather than ignored, so a typo cannot
    pass a case unevaluated, and so is an action with no time: the wall clock
    would make a case's result depend on the day it runs."""
    import dataclasses

    from ..guards import Action

    if not isinstance(raw, dict):
        raise ValueError("each action must be a JSON object")
    step = dict(raw)
    if "at" in step:
        if "timestamp" in step:
            raise ValueError("an action gives both 'at' and 'timestamp'")
        step["timestamp"] = step.pop("at")
    if not isinstance(step.get("timestamp"), str) or not step["timestamp"]:
        raise ValueError("each action needs 'at' (a time string, RFC 3339)")
    step.setdefault("verb", step.get("action_type", "decide"))
    # A pack names its action types by ``Action.verb`` (the required-fields check keys on it).
    declared = {s.action_type: s.action_class for s in pack.action_semantics}
    if "action_class" not in step and step["verb"] in declared:
        step["action_class"] = declared[step["verb"]]
    step.setdefault("operator", _EVALUATE_PRINCIPAL)
    step.setdefault("developer", _EVALUATE_PRINCIPAL)
    unknown = sorted(set(step) - {f.name for f in dataclasses.fields(Action)})
    if unknown:
        raise ValueError(f"unknown action field(s): {', '.join(unknown)}")
    return step


def _does_not_apply(outcome) -> bool:
    """Whether an ``n/a`` row is out of scope for the action, as the referee reads
    it (``referee._not_settled``): a check that did not run for a reason that
    leaves the rule in scope (a field it needs is absent, the taxonomy versions
    differ) is a gap, ``not_evaluable``, never an exclusion. An ``n/a`` row
    whose check measured the action and whose selector did not match is out of scope."""
    evidence = outcome.evidence if outcome is not None and isinstance(outcome.evidence, dict) else {}
    if evidence.get("taxonomy_mismatch") is not None:
        return False
    if outcome is not None and outcome.result == "n/a":
        return evidence.get("in_scope") is False
    return True


def _cmd_packs_evaluate(args: argparse.Namespace) -> int:
    """Decides the input's actions in order on one throwaway ledger (each
    decision is held before the next action is checked) and prints each of the
    pack's rows as the LAST action's decision leaves it: ``met`` (pass),
    ``not_met`` (fail), or ``not_evaluable`` (no check measures it, its check could not
    run on this action, or the decision itself was not evaluable, so a pass
    proves nothing). A row whose rule is out of scope for that action is listed
    under ``excluded_not_applicable``, not in ``rows``. An outcome the pack declares is listed
    ``not_evaluable``: outcomes are measured over a corpus
    (``packs propose``), not decided on actions. Exit 0 when the rows were decided,
    whatever they say; 2 when they could not be, with nothing on stdout and
    the reason on stderr."""
    from .. import __version__
    from ..packs.obligation_results import obligation_results
    from ..report.live_check import decide_steps

    def unusable(why: str) -> int:
        print(f"capsule-engine packs evaluate: {why}", file=sys.stderr)
        return 2

    try:
        pack = load_pack_dir(Path(args.pack))
    except PackDefinitionError as exc:
        return unusable(f"pack failed to load ({exc.reason}): {exc}")
    except (OSError, UnicodeDecodeError) as exc:
        return unusable(f"pack failed to load: {exc}")
    try:
        text = sys.stdin.read() if args.input in (None, "-") else Path(args.input).read_text(encoding="utf-8")
        doc = json.loads(text)
        actions = doc.get("actions") if isinstance(doc, dict) else None
        if not isinstance(actions, list) or not actions:
            raise ValueError('input must be {"actions": [...]} with at least one action')
        steps = [_evaluate_step(a, pack) for a in actions]
        decisions = decide_steps(pack, steps)
        by_id = {r.obligation_id: r for r in obligation_results(pack, decisions[-1].constraints)}
    except (OSError, ValueError, TypeError, KeyError, AttributeError) as exc:  # JSONDecodeError is a ValueError
        return unusable(f"unusable input: {exc}")

    last = decisions[-1]
    by_check = {c.id: c for c in last.constraints}
    decision = last.verdict
    # A decision with an unevaluated check, taxonomy mismatch or deal conflict proves nothing
    # for a row that passed, whichever row failed: ``verdict`` alone hides it behind a deny.
    unevaluated = bool(
        last.not_evaluated_checks or last.asked_unevaluated_checks or last.taxonomy_mismatch or last.deal_id_conflict
    )
    rows = []
    excluded = []  # Evidence Contract: a row that does not apply is excluded, never spelled not_evaluable
    for o in pack.obligations:
        r = by_id.get(o.id)
        if r is not None and r.result == "n/a" and _does_not_apply(by_check.get(o.check)):
            excluded.append({"row": o.id, "reason": r.reason})
        elif r is not None and r.result == "n/a":
            rows.append({"row": o.id, "result": "not_evaluable", "reason": r.reason})
        elif r is None:
            rows.append({"row": o.id, "result": "not_evaluable", "reason": "no check measures this row"})
        elif unevaluated and r.result == "pass":
            rows.append({"row": o.id, "result": "not_evaluable", "reason": "the action could not be evaluated, so this pass proves nothing"})
        else:
            rows.append({"row": o.id, "result": _EVALUATE_RESULTS.get(r.result, "not_evaluable"), "reason": r.reason})
    for oc in pack.outcomes:
        rows.append({"row": oc.id, "result": "not_evaluable", "reason": "outcomes are measured over a corpus (packs propose), not decided on actions"})
    out = {
        "engine": {"name": "capsule-engine", "version": __version__},
        "pack": {"id": pack.pack_id, "digest": pack.definition_digest()},
        "decision": decision,
        "rows": rows,
        "excluded_not_applicable": excluded,
    }
    print(json.dumps(out, indent=2, sort_keys=True))
    return 0


def _one_line(text: str) -> str:
    """``text`` as one line: a line break reads ``; `` and any other control
    character (C0, DEL, C1, U+2028, U+2029) is escaped as ``\\uXXXX``. A
    refusal can repeat text from the pack file, and some carry a multi-line
    example."""
    out = []
    for ch in text.replace("\r\n", "\n"):
        if ch == "\n":
            out.append("; ")
        elif ord(ch) < 0x20 or 0x7F <= ord(ch) <= 0x9F or ch in "\u2028\u2029":
            out.append(f"\\u{ord(ch):04x}")
        else:
            out.append(ch)
    return "".join(out)


def _cmd_packs_validate(args: argparse.Namespace) -> int:
    """Load a live pack directory with the engine's own loader
    (``load_pack_dir``: its ``pack-source.yaml`` or deprecated ``pack.yaml``,
    every fold file and inline constraint it references) and decide nothing.
    Exit 0 prints one JSON line, ``{"kind": "live", "pack_id": ...,
    "definition_digest": ...}`` (SHA-256 over the canonical definition, the
    digest a manifest's ``PackRef.digest`` cites); exit 2 prints nothing on stdout and one line
    on stderr, ``capsule-engine packs validate: pack refused: <reason code>:
    <message>`` (reason codes: ``packs/errors.py``; ``malformed_pack`` also
    for a member of a type the loader does not check by name), or ``pack
    could not be read: ...`` when a file cannot be read. Compiling a pack source into an
    Evidence Contract, and checks only a source allows, are evidencebook-skills'
    pack_compile.py."""

    def unusable(why: str) -> int:
        print(f"capsule-engine packs validate: {_one_line(why)}", file=sys.stderr)
        return 2

    try:
        pack = load_pack_dir(Path(args.pack))
        # The digest is part of loading: a value the loader reads but the
        # canonical form cannot hold (an integer past 2^53-1, a float) is
        # refused here, as PackDefinitionError.
        digest = pack.definition_digest()
    except PackDefinitionError as exc:
        return unusable(f"pack refused: {exc}")
    except (OSError, UnicodeDecodeError) as exc:
        return unusable(f"pack could not be read: {exc}")
    except (TypeError, ValueError, AttributeError, KeyError) as exc:
        # A member of the wrong type that the loader does not check by name
        # (a list where it reads a string) surfaces as one of these. It is
        # still a pack the engine cannot load, so it is refused the same way,
        # under the loader's code for a malformed pack.
        return unusable(f"pack refused: {MALFORMED_PACK}: {type(exc).__name__}: {exc}")
    print(json.dumps({"kind": "live", "pack_id": pack.pack_id, "definition_digest": digest}))
    return 0


def _cmd_packs_preflight(args: argparse.Namespace) -> int:
    """Run the countersign pack checks locally on a bundle, before requesting
    a countersignature: the same module the countersign instance loads."""
    from ..countersign import PROFILE_IDS, CountersignPackModule, DisclosureRefused
    from ..countersign.modules import parse_window_start

    if args.profile not in PROFILE_IDS:
        print(f"capsule-engine packs preflight: unknown profile {args.profile!r}; known: {', '.join(PROFILE_IDS)}", file=sys.stderr)
        return 2
    try:
        with open(args.bundle, encoding="utf-8") as fh:
            bundle = json.load(fh)
        window = parse_window_start(args.window_start) if args.window_start else None
    except (OSError, ValueError) as exc:
        print(f"capsule-engine packs preflight: {exc}", file=sys.stderr)
        return 2
    if not isinstance(bundle, dict) or not isinstance(bundle.get("records"), list):
        print("capsule-engine packs preflight: not a bundle: expected a JSON object with a 'records' list", file=sys.stderr)
        return 2
    try:
        results = CountersignPackModule(window).check(bundle, args.profile)
    except DisclosureRefused as exc:
        print(f"capsule-engine packs preflight: disclosure refused: {exc}", file=sys.stderr)
        return 2
    print(json.dumps({"profile": args.profile, "checks": [dict(r) for r in results]}, indent=2))
    return 1 if any(r.result == "failed" for r in results) else 0


def add_parser(sub: argparse._SubParsersAction) -> argparse.ArgumentParser:
    packs = sub.add_parser(
        "packs",
        help="packs-runtime verbs: propose (measurability report), evaluate (decide a live pack's rows), "
        "validate (load a live pack), preflight (countersign checks on a bundle)",
    )
    packs_sub = packs.add_subparsers(dest="packs_command")
    packs.set_defaults(packs_parser=packs)

    p_propose = packs_sub.add_parser(
        "propose",
        help="GENERIC READ-ONLY measurability report for any pack over a JSONL corpus",
    )
    p_propose.add_argument("--pack", required=True, help="path to a pack directory (pack-source.yaml)")
    p_propose.add_argument("--corpus", default=None, help="path to a JSONL file of units shaped {'messages': [...]}")
    p_propose.add_argument(
        "--entity-key",
        default=None,
        help="REQUIRED, no default: the unit field identifying a repeat entity for fold_counterparty/"
        "fold_cohort rows (e.g. task_id, session_id)",
    )
    p_propose.set_defaults(func=_cmd_packs_propose)

    p_evaluate = packs_sub.add_parser(
        "evaluate",
        help="decide a live pack's rows on a list of actions ({'actions': [...]}), as JSON",
    )
    p_evaluate.add_argument("--pack", required=True, help="path to a live pack directory (pack-source.yaml)")
    p_evaluate.add_argument("--input", default=None, help="JSON file {'actions': [...]}; stdin when omitted or -")
    p_evaluate.set_defaults(func=_cmd_packs_evaluate)

    p_validate = packs_sub.add_parser(
        "validate",
        help="load a live pack directory with the engine's loader and print its pack_id and definition_digest "
        "as JSON (exit 2 with the loader's refusal on stderr)",
        description="Load a live pack directory (its pack-source.yaml, and every fold file and inline constraint "
        "it references) with the engine's own loader, without evaluating any action. Exit 0 prints one JSON line: "
        "kind, pack_id and definition_digest (SHA-256 over the canonical definition, the digest a manifest's "
        "PackRef.digest cites). Exit 2 prints nothing on stdout and one line on stderr: 'capsule-engine packs "
        "validate: pack refused: <reason code>: <message>', or 'capsule-engine packs validate: pack could not be "
        "read: ...'. An admission pack is validated by the Go command, capsule-engine admission validate.",
    )
    p_validate.add_argument(
        "--pack", required=True, help="path to a live pack directory (the folder that holds pack-source.yaml)"
    )
    p_validate.set_defaults(func=_cmd_packs_validate)

    p_pre = packs_sub.add_parser(
        "preflight",
        help="run the countersign method-freeze and declared-count checks on a bundle locally, as JSON (exit 1 on failed, 2 on a refused disclosure; not present and not checked exit 0)",
    )
    p_pre.add_argument("--bundle", required=True, help="path to a v2 Evidence Bundle (JSON)")
    p_pre.add_argument("--profile", required=True, help="countersign profile id, e.g. asg/outcomes/1")
    p_pre.add_argument("--window-start", default=None, help="RFC 3339 instant the window opens (default: earliest judged record)")
    p_pre.set_defaults(func=_cmd_packs_preflight)

    return packs
