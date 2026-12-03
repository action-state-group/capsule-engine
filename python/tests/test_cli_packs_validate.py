# SPDX-License-Identifier: Apache-2.0
"""`capsule-engine packs validate`: a live pack loaded by the engine's own
loader (``load_pack_dir``), so a pack author or tool learns whether the engine
accepts it without keeping a copy of the loader (capsule-engine#348)."""
from __future__ import annotations

import json
import shutil
from pathlib import Path

import pytest

from capsule_engine.cli.main import main
from capsule_engine.packs import load_pack_dir

FIXTURES = Path(__file__).parent / "fixtures" / "packs"
REPO = Path(__file__).resolve().parents[2]
CATALOG = REPO / "python" / "capsule_engine" / "packs" / "catalog"
LIVE = FIXTURES / "live-evaluate"


def _run(capsys, pack: Path) -> tuple[int, str, str]:
    rc = main(["packs", "validate", "--pack", str(pack)])
    out = capsys.readouterr()
    return rc, out.out, out.err


def _refused(capsys, pack: Path, want: str) -> str:
    rc, out, err = _run(capsys, pack)
    assert rc == 2 and out == ""
    assert err.count("\n") == 1 and err.endswith("\n"), err
    assert err.startswith("capsule-engine packs validate: ")
    assert want in err, err
    return err


@pytest.mark.parametrize(
    "pack",
    [LIVE, FIXTURES / "measurability-sample", CATALOG / "everyday", CATALOG / "seller"],
    ids=["inline-wicket", "outcomes-only", "everyday", "seller"],
)
def test_a_pack_the_loader_accepts_prints_its_id_and_digest(capsys, pack):
    rc, out, err = _run(capsys, pack)
    assert rc == 0 and err == ""
    assert out.count("\n") == 1
    loaded = load_pack_dir(pack)
    assert json.loads(out) == {"kind": "live", "pack_id": loaded.pack_id, "definition_digest": loaded.definition_digest()}


def test_the_digest_is_the_one_the_go_packs_pin(capsys):
    # go/packs/everyday-0.3.10 is generated from the catalog's everyday pack.
    provenance = json.loads((REPO / "go" / "packs" / "everyday-0.3.10" / "PROVENANCE.json").read_text())
    assert provenance["source"] == "python/capsule_engine/packs/catalog/everyday"
    _, out, _ = _run(capsys, CATALOG / "everyday")
    doc = json.loads(out)
    assert (doc["pack_id"], doc["definition_digest"]) == (provenance["pack_id"], provenance["engine_definition_digest"])


def _copy(tmp_path: Path) -> Path:
    pack = tmp_path / "pack"
    shutil.copytree(LIVE, pack)
    return pack


def _edit(pack: Path, old: str, new: str) -> None:
    src = pack / "pack-source.yaml"
    text = src.read_text()
    assert old in text
    src.write_text(text.replace(old, new, 1))


@pytest.mark.parametrize(
    ("old", "new", "reason"),
    [
        ("pack_id: asg/live-sample/0.1.0", "pack_id: Live Sample", "invalid_pack_id_namespace"),
        ("    check: dedupe\n\naction_semantics", "    check: dedupe\n    default_disposition: MAYBE\n\naction_semantics", "invalid_default_disposition"),
        ("pack_version: 0.1.0", "pack_version: 0.2.0", "pack_version_mismatch"),
        ("  kind: live", "  kind: after_the_fact", "invalid_pack_source_scope"),
        # Both raised TypeError in the loader before capsule-engine#348.
        ("obligations:\n  - id: no-duplicate-dispatch", "obligations: 1\nunused:\n  - id: no-duplicate-dispatch", "malformed_pack"),
        ("    check: dedupe\n\naction_semantics", "    check: dedupe\n    requirement_tier: []\n\naction_semantics", "invalid_tier"),
    ],
    ids=["pack-id", "disposition", "version", "scope", "obligations-not-a-list", "tier-not-a-string"],
)
def test_a_refused_pack_exits_2_with_the_reason_code(tmp_path, capsys, old, new, reason):
    pack = _copy(tmp_path)
    _edit(pack, old, new)
    _refused(capsys, pack, f"pack refused: {reason}: ")


def test_a_missing_pack_and_a_missing_fold_file_are_refused(tmp_path, capsys):
    _refused(capsys, tmp_path / "nope", "pack refused: pack_not_found: ")
    pack = _copy(tmp_path)
    (pack / "folds" / "spend_weekly.yaml").unlink()
    _refused(capsys, pack, "pack refused: ")


def test_a_refusal_with_line_breaks_is_one_line(tmp_path, capsys):
    pack = _copy(tmp_path)
    text = (pack / "pack-source.yaml").read_text()
    start = text.index("obligations:")
    (pack / "pack-source.yaml").write_text(text[:start] + text[text.index("action_semantics:"):])
    err = _refused(capsys, pack, "pack refused: missing_required_field: ")
    assert "; " in err


def test_a_control_character_from_the_file_is_escaped(tmp_path, capsys):
    pack = _copy(tmp_path)
    _edit(pack, "pack_id: asg/live-sample/0.1.0", 'pack_id: "asg/live\\u2028sample\\x07/0.1.0"')
    err = _refused(capsys, pack, "pack refused: invalid_pack_id_namespace: ")
    assert " " not in err and "\x07" not in err


def test_an_unreadable_source_exits_2(tmp_path, capsys):
    pack = _copy(tmp_path)
    (pack / "pack-source.yaml").write_bytes(b"pack_id: \xff\xfe\n")
    _refused(capsys, pack, "pack could not be read: ")
