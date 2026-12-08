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


EVERY_TEST_GROUP = {"pytest", "gen-packs-tests", "release-tests", "go-test", "cargo-test", "packs-check", "vectors"}


@pytest.mark.parametrize(
    ("paths", "steps"),
    [
        # A shared input selects every language that reads it; no Go code changed, so no race.
        (["conformance-vectors/guard/v0/inference.json"], {"pytest", "go-test", "cargo-test", "vectors"}),
        # Read by the Python vector generator and the Rust guard.
        (
            ["go/guard/testdata/engine-definitions.json"],
            {"pytest", "gen-packs-tests", "go-test", "cargo-test", "packs-check", "vectors"},
        ),
        # generate_go_packs.py --check compares these copies with go/packs.
        (
            ["python/tests/fixtures/packs/everyday/pack-source.yaml"],
            {"pytest", "gen-packs-tests", "release-tests", "packs-check", "pack-sources"},
        ),
        (["python/capsule_engine/cli/format.py"], {"pytest", "release-tests", "packs-check", "vectors"}),
        # A file the generator copies, outside any packs directory.
        (
            ["python/capsule_engine/guards/action_taxonomy.json"],
            {"pytest", "gen-packs-tests", "release-tests", "packs-check", "vectors"},
        ),
        # A test module may be imported by another, so none is run on its own.
        (["python/tests/test_countersign_modules.py"], {"pytest", "release-tests"}),
        # The generator's tests are installed by one and collected through the other.
        (["python/pyproject.toml"], {"pytest", "gen-packs-tests", "release-tests", "packs-check"}),
        (["python/tests/conftest.py"], {"pytest", "gen-packs-tests", "release-tests", "packs-check"}),
        (["go/guard/engine.go", "go/guard/history.go"], {"pytest", "go-test", "go-race ./guard", "packs-check"}),
        (["go/go.sum"], {"pytest", "go-test", "go-race ./...", "packs-check"}),
        (["rust/capsule-engine/src/lib.rs"], {"cargo-test"}),
        # The word-discipline test scans these.
        (["README.md"], {"pytest"}),
        (["docs/design/go-guard-module.md"], {"pytest"}),
        (["LICENSE", ".asg-local-check"], set()),
        ([".github/release.py"], {"release-tests"}),
        # A path no rule names runs every test group.
        (["Makefile"], EVERY_TEST_GROUP),
    ],
)
def test_the_plan_follows_the_changed_paths(paths: list[str], steps: set[str]) -> None:
    assert set(plan(*paths)) == steps


def test_the_plan_writes_nothing(tmp_path: Path) -> None:
    unwritable = tmp_path / "cache"
    unwritable.write_text("a file, so no directory can be made under it")
    out = subprocess.run(
        ["bash", str(CHECK), "--plan"],
        cwd=ROOT,
        env={**os.environ, "XDG_CACHE_HOME": str(unwritable)},
        input="README.md\n",
        capture_output=True,
        text=True,
        check=True,
    )
    assert out.stdout == "pytest\n"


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
