# SPDX-License-Identifier: Apache-2.0
"""Which tests `scripts/check.sh --light`, the pre-push check, picks for a change."""

from __future__ import annotations

import os
import subprocess
from pathlib import Path

import pytest

ROOT = Path(__file__).resolve().parents[2]
CHECK = ROOT / "scripts" / "check.sh"


def plan(*paths: str) -> list[str]:
    out = subprocess.run(
        ["bash", str(CHECK), "--plan"],
        cwd=ROOT,
        input="".join(f"{p}\n" for p in paths),
        capture_output=True,
        text=True,
        check=True,
    )
    return out.stdout.splitlines()


EVERY_TEST_GROUP = {"pytest all", "gen-packs-tests", "release-tests", "go-test", "cargo-test", "packs-check", "vectors"}


@pytest.mark.parametrize(
    ("paths", "steps"),
    [
        # A shared input selects every language that reads it; no Go code changed, so no race.
        (["conformance-vectors/guard/v0/inference.json"], {"pytest all", "go-test", "cargo-test", "vectors"}),
        # Read by the Python vector generator and the Rust guard.
        (
            ["go/guard/testdata/engine-definitions.json"],
            {"pytest all", "gen-packs-tests", "go-test", "cargo-test", "packs-check", "vectors"},
        ),
        # generate_go_packs.py --check compares these copies with go/packs.
        (
            ["python/tests/fixtures/packs/everyday/pack-source.yaml"],
            {"pytest all", "gen-packs-tests", "release-tests", "packs-check", "pack-sources"},
        ),
        # A product module runs the whole Python group: tests reach it through other imports.
        (
            ["python/capsule_engine/cli/format.py"],
            {"pytest all", "release-tests", "packs-check", "vectors"},
        ),
        (["python/tests/conftest.py"], {"pytest all", "release-tests"}),
        (["python/tests/test_check_light.py"], {"pytest tests/test_check_light.py"}),
        (["python/tests/test_deleted_long_ago.py"], set()),
        (
            ["go/guard/engine.go", "go/guard/history.go"],
            {"pytest all", "go-test", "go-race ./guard", "packs-check"},
        ),
        (["go/go.sum"], {"pytest all", "go-test", "go-race ./...", "packs-check"}),
        (["rust/capsule-engine/src/lib.rs"], {"cargo-test"}),
        (["docs/design/go-guard-module.md"], {"pytest all"}),
        (["README.md", "AGENTS.md", "go/README.md", ".asg-local-check"], set()),
        ([".github/release.py"], {"release-tests"}),
        # A path no rule names runs every test group.
        (["Makefile"], EVERY_TEST_GROUP),
    ],
)
def test_the_plan_follows_the_changed_paths(paths: list[str], steps: set[str]) -> None:
    assert set(plan(*paths)) == steps


def test_a_missing_base_fails_instead_of_selecting_nothing() -> None:
    out = subprocess.run(
        ["bash", str(CHECK), "--light"],
        cwd=ROOT,
        env={**os.environ, "CHECK_DCO_BASE": "no-such-ref"},
        capture_output=True,
        text=True,
        timeout=60,
    )
    assert out.returncode != 0
    assert "no-such-ref" in out.stderr
    assert "tests selected" not in out.stdout
