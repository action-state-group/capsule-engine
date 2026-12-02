# SPDX-License-Identifier: Apache-2.0
"""``build_measurability_report`` over a neutral sample pack: an outcome naming an
instrument the corpus does not carry reports MISSING INSTRUMENT, an outcome naming
none reports as resolving, and the oracle refuses a declared claim the corpus
contradicts."""
from __future__ import annotations

from pathlib import Path

import pytest

from capsule_engine.packs.corpus_verify import CorpusVerificationError, verify_declared_not_measured
from capsule_engine.packs.loader import load_pack_dir
from capsule_engine.packs.measurability_report import (
    STATUS_MISSING_INSTRUMENT,
    STATUS_RESOLVES,
    build_measurability_report,
    entity_key_field,
)

PACK = load_pack_dir(Path(__file__).parent / "fixtures" / "packs" / "measurability-sample")
CORPUS = [
    {"session_id": "s-1", "messages": [{"role": "user", "content": "hello"}]},
    {"session_id": "s-2", "messages": [{"role": "assistant", "content": "hi"}]},
]


def test_the_report_names_the_missing_instrument_and_the_row_with_none():
    rows = build_measurability_report(PACK, CORPUS, entity_key=entity_key_field("session_id"))
    assert {r.outcome_id: r.status for r in rows} == {
        "M-NEEDS-FIELD": STATUS_MISSING_INSTRUMENT,
        "M-NO-INSTRUMENT": STATUS_RESOLVES,
    }


def test_a_declared_claim_holds_on_a_corpus_without_the_field():
    verify_declared_not_measured(PACK, CORPUS)


def test_the_oracle_refuses_a_declared_claim_the_corpus_contradicts():
    corpus = CORPUS + [{"session_id": "s-3", "messages": [{"approver_id": "a-1"}]}]
    with pytest.raises(CorpusVerificationError, match="M-NEEDS-FIELD"):
        verify_declared_not_measured(PACK, corpus)
