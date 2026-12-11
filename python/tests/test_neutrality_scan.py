# SPDX-License-Identifier: Apache-2.0
"""The neutrality scan, run as CI sets it, prints nothing about what it matched.

The term list here is made up. The reveal setting is read from the workflow
step that runs the scanner, so changing it there fails these tests.
"""
from __future__ import annotations

import json
import os
import subprocess
import sys
from pathlib import Path

import pytest
import yaml

GITHUB = Path(__file__).resolve().parents[2] / ".github"
SCANNER = GITHUB / "neutrality_scan.py"
TERM = "zzmadeupterm"
VERDICT = (
    "neutrality: content check failed. Details are withheld from CI logs; "
    "AGENTS.md says how a maintainer sees them.\n"
)


def _scan_step_env() -> dict:
    workflow = yaml.safe_load((GITHUB / "workflows" / "neutrality.yml").read_text(encoding="utf-8"))
    steps = [
        step
        for job in workflow["jobs"].values()
        for step in job["steps"]
        if "neutrality_scan.py" in step.get("run", "")
    ]
    assert [s["run"] for s in steps] == ["python .github/neutrality_scan.py ."]
    return steps[0]["env"]


def _run(root: Path, terms: str, reveal: str | None) -> tuple[int, str, str]:
    env = {k: v for k, v in os.environ.items() if k != "NEUTRALITY_REVEAL"}
    env["NEUTRALITY_TERMS"] = terms
    if reveal is not None:
        env["NEUTRALITY_REVEAL"] = reveal
    r = subprocess.run(
        [sys.executable, str(SCANNER), str(root)], env=env, capture_output=True, text=True
    )
    return r.returncode, r.stdout, r.stderr


@pytest.fixture
def tree_with_hits(tmp_path: Path) -> Path:
    (tmp_path / f"{TERM}.md").write_text(f"clean\n{TERM} and {TERM}\n", encoding="utf-8")
    return tmp_path


TERMS = json.dumps({"substring": [TERM]})


def test_a_hit_under_the_ci_setting_prints_only_the_verdict(tree_with_hits: Path) -> None:
    reveal = _scan_step_env()["NEUTRALITY_REVEAL"]
    assert reveal == "false"
    assert _run(tree_with_hits, TERMS, reveal) == (1, VERDICT, "")


def test_unset_reveal_prints_only_the_verdict(tree_with_hits: Path) -> None:
    assert _run(tree_with_hits, TERMS, None) == (1, VERDICT, "")


def test_a_local_run_can_ask_for_the_details(tree_with_hits: Path) -> None:
    code, out, _ = _run(tree_with_hits, TERMS, "true")
    assert code == 1
    assert f"{TERM}.md:2: '{TERM}'" in out


def test_a_clean_tree_passes(tmp_path: Path) -> None:
    (tmp_path / "doc.md").write_text("clean\n", encoding="utf-8")
    assert _run(tmp_path, TERMS, "false") == (0, "OK: no reserved vocabulary found.\n", "")


@pytest.mark.parametrize(
    "terms",
    [
        json.dumps({"substring": None}),
        json.dumps({"substring": TERM}),
        json.dumps({"substring": [TERM, 7]}),
        json.dumps({"word": [TERM], "allow_phrases": [None]}),
        json.dumps([TERM]),
    ],
)
def test_a_misshapen_list_is_a_config_error_that_echoes_nothing(
    tree_with_hits: Path, terms: str
) -> None:
    assert _run(tree_with_hits, terms, "false") == (
        2,
        "",
        "error: NEUTRALITY_TERMS must be a JSON object of string lists.\n",
    )
