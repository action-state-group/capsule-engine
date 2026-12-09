# SPDX-License-Identifier: Apache-2.0
"""Hot-loading catalog: a configured directory of wicket-definition YAML files
(mirrors ``folds/catalog.py`` exactly -- same hot-load contract, same
lookup-by-id-or-digest shape)."""
from __future__ import annotations

from dataclasses import dataclass
from functools import lru_cache
from pathlib import Path

from .definition import WicketDefinition
from .errors import WicketDefinitionError
from .loader import load_definition_text

DUPLICATE_WICKET_ID = "duplicate_wicket_id"

__all__ = ["CatalogEntry", "CatalogLoadError", "Catalog"]


@dataclass(frozen=True)
class CatalogEntry:
    definition: WicketDefinition
    digest: str
    source_path: Path


@dataclass(frozen=True)
class CatalogLoadError:
    source_path: Path
    reason: str
    message: str


# Room for four versions of every shipped definition file.
_SHIPPED_DEFINITIONS = 58
_IDENTITY_CACHE_SIZE = _SHIPPED_DEFINITIONS * 4
# A longer text (far past any shipped file) is parsed every time, not kept.
_MAX_CACHED_CHARS = 64 * 1024


@lru_cache(maxsize=_IDENTITY_CACHE_SIZE)
def _identity(text: str) -> tuple[str, str]:
    """A definition's (id, digest), all a lookup needs of a file it passes
    over. Keyed on the file's text, so an edited file is parsed anew; a refused
    definition raises and is not kept."""
    definition = load_definition_text(text)
    return definition.wicket_id, definition.definition_digest()


def _entry(path: Path, text: str, digest: str) -> CatalogEntry:
    # Parsed for each caller: a definition holds mutable values.
    return CatalogEntry(definition=load_definition_text(text), digest=digest, source_path=path)


class Catalog:
    def __init__(self, directory: str | Path) -> None:
        self.directory = Path(directory)

    def _scan(self) -> tuple[list[tuple[str, str, Path, str]], list[CatalogLoadError]]:
        """Each accepted file as (id, digest, path, text), and each refused one."""
        entries: list[tuple[str, str, Path, str]] = []
        errors: list[CatalogLoadError] = []
        if not self.directory.is_dir():
            return entries, errors

        paths = sorted(p for p in self.directory.iterdir() if p.suffix in (".yaml", ".yml"))
        seen_ids: dict[str, Path] = {}
        for path in paths:
            try:
                text = path.read_text()
                identity = _identity if len(text) <= _MAX_CACHED_CHARS else _identity.__wrapped__
                ident, digest = identity(text)
            except WicketDefinitionError as exc:
                errors.append(CatalogLoadError(source_path=path, reason=exc.reason, message=str(exc)))
                continue
            if ident in seen_ids:
                errors.append(
                    CatalogLoadError(
                        source_path=path,
                        reason=DUPLICATE_WICKET_ID,
                        message=f"wicket_id {ident!r} already defined in {seen_ids[ident]}",
                    )
                )
                continue
            seen_ids[ident] = path
            entries.append((ident, digest, path, text))
        return entries, errors

    def list_entries(self) -> list[CatalogEntry]:
        return [_entry(path, text, digest) for _, digest, path, text in self._scan()[0]]

    def list_errors(self) -> list[CatalogLoadError]:
        return self._scan()[1]

    def get(self, wicket_id_or_digest: str) -> CatalogEntry | None:
        for ident, digest, path, text in self._scan()[0]:
            if wicket_id_or_digest in (ident, digest):
                return _entry(path, text, digest)
        return None
