#!/usr/bin/env python3
# SPDX-License-Identifier: Apache-2.0
"""Neutrality gate — fail the build if reserved vocabulary appears in this repo.

A small set of concepts is reserved and must not appear here. The reserved
list is deliberately NOT stored in this repository — a gate that enumerated
the terms would itself disclose them. Instead the list is supplied at run
time via the ``NEUTRALITY_TERMS`` repository secret, and this script is pure
matching logic parameterized by that secret.

Fail-closed: if the secret is absent/empty the gate errors (exit 2) rather
than passing silently — a missing list must never read as "clean".

Secret schema (JSON):
    {"substring": [...], "word": [...], "allow_phrases": [...]}
  - substring   : matched case-insensitively anywhere
  - word        : matched case-insensitively at word boundaries (low-collision
                  short names that must not false-positive inside other words)
  - allow_phrases: already-approved sentences that legitimately carry a token; a
                  match is exempt only when it is part of such a phrase carried
                  on the same line (narrow — keyed on the phrase, not the file).

Output redaction: unless ``NEUTRALITY_REVEAL`` is truthy, a run that finds a term
prints one constant verdict: no term, file, line or count. CI never sets it, on any
event, because the build logs are public. Set it only for a local run.

Usage: python .github/neutrality_scan.py [ROOT=.]
Exit 0 = clean; 1 = reserved vocabulary found; 2 = misconfig.
"""
from __future__ import annotations

import json
import os
import re
import sys
from pathlib import Path

SCAN_SUFFIXES = (
    ".py", ".go", ".md", ".rst", ".txt", ".xml", ".toml", ".cfg",
    ".yml", ".yaml", ".json",
)

WITHHELD_VERDICT = (
    "neutrality: content check failed. Details are withheld from CI logs; "
    "AGENTS.md says how a maintainer sees them."
)


def _load_config() -> tuple[re.Pattern[str], tuple[str, ...]]:
    raw = os.environ.get("NEUTRALITY_TERMS", "").strip()
    if not raw:
        print(
            "error: NEUTRALITY_TERMS secret is empty or unset. The neutrality "
            "gate is fail-closed — configure the repository secret. (On fork PRs "
            "secrets are withheld by design; run this gate on same-repo PRs.)",
            file=sys.stderr,
        )
        raise SystemExit(2)
    try:
        cfg = json.loads(raw)
    except json.JSONDecodeError as exc:
        print(f"error: NEUTRALITY_TERMS is not valid JSON: {exc}", file=sys.stderr)
        raise SystemExit(2) from exc
    # A wrong shape must exit 2, not end in a traceback with a hit's exit code.
    if not isinstance(cfg, dict) or not all(
        isinstance(v, list) and all(isinstance(t, str) for t in v)
        for v in (cfg.get(k, []) for k in ("substring", "word", "allow_phrases"))
    ):
        print("error: NEUTRALITY_TERMS must be a JSON object of string lists.", file=sys.stderr)
        raise SystemExit(2)
    substring = tuple(cfg.get("substring", ()))
    word = tuple(cfg.get("word", ()))
    allow = tuple(p.lower() for p in cfg.get("allow_phrases", ()))
    if not substring and not word:
        print("error: NEUTRALITY_TERMS carries no terms.", file=sys.stderr)
        raise SystemExit(2)
    parts = [re.escape(t) for t in substring]
    parts += [r"\b" + re.escape(t) + r"\b" for t in word]
    return re.compile("|".join(parts), re.IGNORECASE), allow


def _line_offenders(line: str, pattern: re.Pattern[str], allow: tuple[str, ...]) -> list[str]:
    carried = [p for p in allow if p in line.lower()]
    hits: list[str] = []
    for m in pattern.finditer(line):
        token = m.group(0)
        # Exempt only when the matched token is part of a permitted phrase carried
        # on this same line; any other match still fails.
        if any(token.lower() in p for p in carried):
            continue
        hits.append(token)
    return hits


def scan(root: Path, pattern: re.Pattern[str], allow: tuple[str, ...]) -> list[str]:
    offenders: list[str] = []
    for path in sorted(root.rglob("*")):
        if not path.is_file() or path.suffix.lower() not in SCAN_SUFFIXES:
            continue
        if ".git/" in str(path):
            continue
        try:
            text = path.read_text(encoding="utf-8", errors="replace")
        except OSError:
            continue
        for i, line in enumerate(text.splitlines(), 1):
            for token in _line_offenders(line, pattern, allow):
                offenders.append(f"{path.relative_to(root)}:{i}: {token!r}")
    return offenders


def main(argv: list[str] | None = None) -> int:
    argv = sys.argv[1:] if argv is None else argv
    root = Path(argv[0]) if argv else Path(".")
    pattern, allow = _load_config()
    offenders = scan(root, pattern, allow)
    if offenders:
        if os.environ.get("NEUTRALITY_REVEAL", "").strip().lower() not in ("1", "true", "yes", "on"):
            print(WITHHELD_VERDICT)
            return 1
        print(f"NEUTRALITY VIOLATION: reserved vocabulary present ({len(offenders)} hit(s)):")
        for o in offenders:
            print(f"  {o}")
        print("\nThis repo must carry none of the reserved vocabulary. "
              "Remove the flagged content.")
        return 1
    print("OK: no reserved vocabulary found.")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
