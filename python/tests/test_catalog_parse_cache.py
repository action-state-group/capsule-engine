# SPDX-License-Identifier: Apache-2.0
"""Both definition catalogs keep a file's id and digest by its text: an edited file is read
anew, digest included, and a returned definition is the caller's own copy."""
from __future__ import annotations

import pytest

from capsule_engine.folds import catalog as fold_catalog_module
from capsule_engine.folds.catalog import Catalog as FoldCatalog
from capsule_engine.guards.wickets import catalog as wicket_catalog_module
from capsule_engine.guards.wickets.catalog import Catalog as WicketCatalog

WICKET = "wicket_id: demo/1.0.0\ncheck: dedupe\nconfig:\n  window: {value}\n"
FOLD = """fold_id: demo/1.0.0
reads:
  - path: action.class
    erasure_class: commitment-ok
filter:
  - field: action.class
    op: in
    value: [{value}]
reduce:
  reducer: count
emit: demo_count
"""


def _wicket_value(definition):
    return definition.config["window"]


def _fold_value(definition):
    return definition.filter[0].value


CATALOGS = [
    pytest.param(WicketCatalog, WICKET.replace("{value}", "[{value}]"), _wicket_value, id="wicket"),
    pytest.param(FoldCatalog, FOLD, _fold_value, id="fold"),
]


@pytest.mark.parametrize(("catalog_class", "template", "value_of"), CATALOGS)
def test_a_rewritten_definition_moves_its_digest(tmp_path, catalog_class, template, value_of):
    path = tmp_path / "demo.yaml"
    path.write_text(template.format(value="a"))
    catalog = catalog_class(tmp_path)
    before = catalog.get("demo/1.0.0")
    path.write_text(template.format(value="b"))
    after = catalog.get("demo/1.0.0")
    assert value_of(after.definition) == ["b"]
    assert after.digest == after.definition.definition_digest() != before.digest
    assert catalog.get(before.digest) is None
    assert catalog.get(after.digest) == after


@pytest.mark.parametrize(("catalog_class", "template", "value_of"), CATALOGS)
def test_changing_a_returned_definition_changes_no_later_read(tmp_path, catalog_class, template, value_of):
    (tmp_path / "demo.yaml").write_text(template.format(value="a"))
    catalog = catalog_class(tmp_path)
    digest = catalog.get("demo/1.0.0").digest
    for read in (lambda: catalog.get("demo/1.0.0"), lambda: catalog.list_entries()[0]):
        value_of(read().definition).append("changed")
        again = read()
        assert value_of(again.definition) == ["a"]
        assert again.definition.definition_digest() == digest == again.digest


@pytest.mark.parametrize(("catalog_class", "template", "value_of"), CATALOGS)
def test_a_file_passed_over_is_parsed_once(tmp_path, monkeypatch, catalog_class, template, value_of):
    module = {WicketCatalog: wicket_catalog_module, FoldCatalog: fold_catalog_module}[catalog_class]
    parsed = []
    load = module.load_definition_text
    monkeypatch.setattr(module, "load_definition_text", lambda text: parsed.append(text) or load(text))
    module._identity.cache_clear()
    path = tmp_path / "demo.yaml"
    path.write_text(template.format(value="a"))
    catalog = catalog_class(tmp_path)
    assert catalog.get("absent/1.0.0") is None
    assert catalog.get("absent/1.0.0") is None
    assert len(parsed) == 1
    path.write_text(template.format(value="b"))
    assert catalog.get("absent/1.0.0") is None
    assert len(parsed) == 2


@pytest.mark.parametrize(("catalog_class", "template", "value_of"), CATALOGS)
def test_an_oversized_file_is_not_kept(tmp_path, catalog_class, template, value_of):
    module = {WicketCatalog: wicket_catalog_module, FoldCatalog: fold_catalog_module}[catalog_class]
    module._identity.cache_clear()
    (tmp_path / "demo.yaml").write_text(template.format(value="a") + "#" * module._MAX_CACHED_CHARS)
    assert catalog_class(tmp_path).get("demo/1.0.0") is not None
    assert module._identity.cache_info().currsize == 0
