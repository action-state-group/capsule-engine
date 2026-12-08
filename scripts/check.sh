#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Local checks (asg-agent-team-ethan#409, #844). Runs the commands CI runs,
# with the same flags, and exits non-zero if any of them fails.
#
#   scripts/check.sh --light   before a push (.asg-local-check)
#   scripts/check.sh           the full check
#
# --light runs lint, vet, format and the DCO check, plus the tests the commits
# since the base branch touch (light_plan below names them); pull requests run
# the rest. --plan prints what --light would add for the changed paths read
# from stdin, and runs nothing. When a job you expect on a pull request is
# missing or skipped on its head, run the full check.
#
# The full check runs what the pull request and main workflows run: ci.yml,
# conformance.yml, slow-suites.yml, the vendor-drift.yml checks, the
# publish-python.yml build, and dco.yml's sign-off check on the commits since
# the base branch (CHECK_DCO_BASE, default origin/main). In both modes the
# groups run at the same time after one shared install, so the wall time is
# the longest group's; pytest runs in parallel too, the same tests as a serial
# `pytest -q`. The full check's vendor-drift clones scitt-payload-binding and
# tau2-bench (shallow, about 450 MB) at their default branches' heads. Not run
# locally: neutrality.yml (its term list is a CI-only secret).
#
# Needs Python 3.12, and 3.11 for the full check (with uv on PATH, `uv python install` fetches
# them when missing; without uv, python3.12 and python3.11 on PATH), Go at
# go/go.mod's version, rustup (rust/rust-toolchain.toml installs its pin),
# git and network access for the pinned checkouts. Python runs in
# $CHECK_VENV (default .venv), a Python 3.12 venv as CI uses, created and
# installed as CI installs it.
set -euo pipefail

mode=full
case "$#:${1-}" in
  0:) ;;
  1:--light) mode=light ;;
  1:--plan) mode=plan ;;
  *)
    echo "usage: scripts/check.sh [--light | --plan]" >&2
    exit 2
    ;;
esac

caller_dir=$PWD
repo="$(cd "$(dirname "$0")/.." && pwd)"
cd "$repo"
cache="${XDG_CACHE_HOME:-$HOME/.cache}/capsule-engine-check"

step() { printf '\n== %s\n' "$*"; }

# light_plan: reads changed paths, one per line, and prints the test steps the
# light run adds to lint, vet, format and dco. The groups are not narrowed to
# single tests: tests reach files through imports, other test modules and
# scans of the docs. A shared input selects every language that reads it, and
# a path no rule names runs every test group.
light_plan() {
  local path dir pytest="" gen="" release="" gotest="" race="" cargo="" vectors="" packs="" sources=""
  while IFS= read -r path; do
    [[ -n "$path" ]] || continue
    case "$path" in
      go/packs/* | go/guard/testdata/* | conformance-vectors/*) cargo=1 vectors=1 ;;
    esac
    # test_generate_go_packs.py (minutes on its own) runs for the generator,
    # its test, what installs and collects it, and the files it reads and
    # writes. The engine code it imports is left to its pull request job;
    # packs-check below runs the generator on the real tree for any of it.
    case "$path" in
      scripts/generate_go_packs.py | python/tests/test_generate_go_packs.py | python/tests/conftest.py | \
        python/pyproject.toml | *packs/* | *catalog_defs/* | python/capsule_engine/guards/action_taxonomy.json | \
        go/pack/registry_gen.go | go/guard/testdata/engine-definitions.json) gen=1 packs=1 ;;
    esac
    case "$path" in
      *pack-source.yaml | scripts/check_pack_sources.py) sources=1 ;;
    esac
    case "$path" in
      python/capsule_engine/*) pytest=1 release=1 vectors=1 packs=1 ;;
      python/*) pytest=1 release=1 ;;
      go/README.md | go/CHANGELOG.md) pytest=1 ;;
      go/*)
        gotest=1 pytest=1 packs=1
        case "$path" in
          go/go.mod | go/go.sum) race+=" ./..." ;;
          */testdata/*) ;;
          *.go)
            dir=$(dirname "$path")
            # A deleted package has no files left to race.
            if compgen -G "$dir/*.go" >/dev/null; then
              dir=".${dir#go}"
              [[ " $race " == *" $dir "* ]] || race+=" $dir"
            fi
            ;;
        esac
        ;;
      conformance-vectors/*) gotest=1 pytest=1 ;;
      rust/*) cargo=1 ;;
      scripts/*vectors*.py) pytest=1 vectors=1 ;;
      .github/*) release=1 ;;
      LICENSE | .gitignore | .asg-local-check) ;;
      scripts/* | docs/* | examples/* | *.md) pytest=1 ;;
      *) pytest=1 release=1 gotest=1 cargo=1 vectors=1 packs=1 gen=1 ;;
    esac
  done
  [[ -z "$pytest" ]] || echo "pytest"
  [[ -z "$gen" ]] || echo "gen-packs-tests"
  [[ -z "$release" ]] || echo "release-tests"
  [[ -z "$gotest" ]] || echo "go-test"
  [[ -z "$race" ]] || echo "go-race$race"
  [[ -z "$cargo" ]] || echo "cargo-test"
  [[ -z "$packs" ]] || echo "packs-check"
  [[ -z "$sources" ]] || echo "pack-sources"
  [[ -z "$vectors" ]] || echo "vectors"
}

if [[ "$mode" == plan ]]; then
  light_plan
  exit 0
fi
mkdir -p "$cache"

# The base branch the light selection and the DCO check compare with.
dco_base="${CHECK_DCO_BASE:-origin/main}"
if [[ "$dco_base" == origin/* ]]; then
  step "fetch $dco_base"
  git fetch -q origin "${dco_base#origin/}"
fi

plan=""
if [[ "$mode" == light ]]; then
  # Each assigned alone, so a missing base or a failing diff fails the run
  # instead of selecting nothing.
  base="$(git merge-base HEAD "$dco_base")"
  changed="$(git -c core.quotepath=off diff --name-only --no-renames "$base" HEAD)"
  plan="$(light_plan <<<"$changed")"
  step "light: tests selected for $dco_base..HEAD"
  echo "${plan:-none (lint, vet, format and dco only)}"
fi
# planned STEP: the step's arguments, or fails when the plan does not name it.
planned() {
  local line
  line="$(grep -E "^$1( |\$)" <<<"$plan")" || return 1
  echo "${line#"$1"}"
}

python_for() { # python_for 3.12 -> path of an interpreter of that version
  if command -v uv >/dev/null; then
    uv python install -q "$1" >&2
    # --system: without it uv returns a virtualenv it finds in a parent
    # directory first, such as the main checkout's .venv above a worktree,
    # whose interpreter may have no pip (capsule-engine#335).
    uv python find --system "$1"
  elif command -v "python$1" >/dev/null; then
    command -v "python$1"
  else
    echo "python$1 not found (install it, or install uv)" >&2
    return 1
  fi
}

# The pins CI checks out, read from the workflows so there is one source.
anchor_pin=$(grep -o 'capsule-anchor @ git+[^"]*' .github/workflows/ci.yml)
skills_ref=$(awk '/repository: action-state-group\/evidencebook-skills/{getline; print $2; exit}' \
  .github/workflows/conformance.yml)
[[ -n "$anchor_pin" && -n "$skills_ref" ]] || { echo "could not read the pins from the workflows" >&2; exit 1; }

# clone_at DIR URL [REF]: a cached checkout at REF, or a fresh shallow clone
# of the default branch's head when REF is empty (as actions/checkout does).
clone_at() {
  local dir=$1 url=$2 ref=${3:-}
  if [[ -n "$ref" ]]; then
    [[ -d "$dir/.git" ]] || git clone -q --filter=blob:none "$url" "$dir"
    git -C "$dir" cat-file -e "$ref^{commit}" 2>/dev/null || git -C "$dir" fetch -q origin
    git -C "$dir" checkout -q --detach "$ref"
  else
    rm -rf "$dir"
    git clone -q --depth 1 "$url" "$dir"
  fi
}

venv="${CHECK_VENV:-$repo/.venv}"
# Absolute, read against the caller's directory: the steps below change it.
[[ "$venv" = /* ]] || venv="$caller_dir/$venv"
venv_version() { "$venv/bin/python" -c 'import sys; print("%d.%d" % sys.version_info[:2])'; }
if [[ ! -x "$venv/bin/python" ]]; then
  step "create $venv (Python 3.12)"
  "$(python_for 3.12)" -m venv "$venv"
elif [[ "$(venv_version)" != 3.12 ]]; then
  echo "$venv has Python $(venv_version); CI tests with 3.12." >&2
  echo "Remove it (rm -rf $venv) to have this script create a 3.12 one, or set CHECK_VENV." >&2
  exit 1
fi
py="$venv/bin/python"
step "install (ci.yml test; conformance packs, pack-sources; publish-python build)"
"$py" -m pip install -q -e "./python[dev]" "$anchor_pin" pyyaml rfc8785 build twine

# Every group below reads the checkout and writes only under its own temporary
# or cache directory, so they run at the same time; each logs to its own file.
# The wall time is about the longest group's (pytest), not their sum.
logs="$(mktemp -d)"
pids=()
# Each group runs in its own process group (set -m), so an interrupt or an
# early exit stops the whole group, pytest workers and cargo included, before
# the logs go: a run left behind could be using a cache checkout the next run
# replaces.
stop_groups() {
  local pid
  # ${a[@]+...}: bash 3.2 (macOS /bin/bash) calls an empty array unbound under set -u.
  for pid in ${pids[@]+"${pids[@]}"}; do kill -TERM -- "-$pid" 2>/dev/null || true; done
  for pid in ${pids[@]+"${pids[@]}"}; do wait "$pid" 2>/dev/null || true; done
}
trap 'stop_groups; rm -rf "$logs"' EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

group_python() {
  step "ruff (ci.yml test)"
  "$venv/bin/ruff" check --config python/pyproject.toml .
  step "pytest, all of it (ci.yml test; slow-suites.yml generate-go-packs-tests)"
  (cd python && "$py" -m pytest -q -n auto)
  step "release helper tests (ci.yml test)"
  (cd python && "$py" -m pytest -q ../.github/test_release.py)
}

group_wheel() {
  for v in 3.11 3.12; do
    step "clean-room wheel, Python $v (ci.yml clean-room-wheel)"
    (cd python && PYTHON="$(python_for "$v")" bash scripts/clean_room_wheel.sh)
  done
  # From a clean export of the tree, as clean_room_wheel.sh builds: a build in
  # python/ writes build/ and *.egg-info there while pytest imports from it.
  step "build and twine check (publish-python.yml build)"
  # Under $logs, which the EXIT trap removes, so a failed build leaves nothing.
  local work
  work="$(mktemp -d "$logs/build.XXXXXX")"
  git ls-files -z --cached --others --exclude-standard python \
    | COPYFILE_DISABLE=1 tar --null -T - -cf - | tar -xf - -C "$work"
  (cd "$work/python" && "$py" -m build -q --outdir "$work/dist" && "$py" -m twine check "$work"/dist/*)
}

group_go() {
  step "go (conformance.yml go)"
  cd go
  export GOWORK=off
  test -z "$(gofmt -l .)" || { gofmt -l .; return 1; }
  go vet ./...
  go test ./...
}

group_rust() {
  step "rust (conformance.yml rust)"
  cd rust
  rustup toolchain install
  cargo fmt --check
  cargo clippy --locked --all-targets -- -D warnings
  cargo test --locked
}

group_packs() {
  step "packs (conformance.yml packs)"
  "$py" scripts/generate_go_packs.py --check
  step "pack-sources (conformance.yml pack-sources), evidencebook-skills at $skills_ref"
  clone_at "$cache/evidencebook-skills" https://github.com/action-state-group/evidencebook-skills.git "$skills_ref"
  "$py" scripts/check_pack_sources.py "$cache/evidencebook-skills"
  step "vectors (slow-suites.yml vectors)"
  "$py" scripts/conformance_vectors.py --check
  "$py" scripts/referee_vectors.py --check
}

group_vendor_drift() {
  step "vendor-drift (vendor-drift.yml), upstream default branches"
  clone_at "$cache/scitt-payload-binding" https://github.com/action-state-group/scitt-payload-binding.git
  "$py" python/scripts/vendor_cpb_registry.py --check "$cache/scitt-payload-binding"
  clone_at "$cache/tau2-bench" https://github.com/sierra-research/tau2-bench.git
  "$py" python/scripts/vendor_tau2_airline_conversations.py --check \
    --tau2-results-dir "$cache/tau2-bench/data/tau2/results/final"
}

# dco.yml: every commit the pull request adds carries a sign-off, matched as
# dco.yml matches it. The base is the branch the pull request targets,
# origin/main unless CHECK_DCO_BASE names another ref.
group_dco() {
  step "dco (dco.yml), commits in $dco_base..HEAD"
  local base shas missing=0 sha
  base="$(git merge-base HEAD "$dco_base")"
  # Assigned first, so a failing rev-list fails the group instead of
  # checking nothing.
  shas="$(git rev-list "$base..HEAD")"
  for sha in $shas; do
    if ! git log --format=%B -n 1 "$sha" | grep -qiE "^Signed-off-by: .+ <.+@.+>"; then
      echo "missing Signed-off-by: $(git log --format='%h %s' -n 1 "$sha")"
      missing=1
    fi
  done
  return "$missing"
}

# The light groups: lint, vet and format always, tests as the plan names them.
group_light_python() {
  step "ruff"
  "$venv/bin/ruff" check --config python/pyproject.toml .
  if planned pytest >/dev/null; then
    step "pytest"
    (cd python && "$py" -m pytest -q -n auto --ignore=tests/test_generate_go_packs.py)
  fi
  if planned gen-packs-tests >/dev/null; then
    step "pytest tests/test_generate_go_packs.py"
    (cd python && "$py" -m pytest -q -n auto tests/test_generate_go_packs.py)
  fi
  if planned release-tests >/dev/null; then
    step "release helper tests"
    (cd python && "$py" -m pytest -q ../.github/test_release.py)
  fi
}

group_light_go() {
  local pkgs
  cd go
  export GOWORK=off
  step "gofmt and go vet"
  test -z "$(gofmt -l .)" || { gofmt -l .; return 1; }
  go vet ./...
  if planned go-test >/dev/null; then
    step "go test"
    go test ./...
  fi
  if pkgs="$(planned go-race)"; then
    step "go test -race$pkgs"
    # shellcheck disable=SC2086  # one word per package
    go test -race $pkgs
  fi
}

group_light_rust() {
  cd rust
  rustup toolchain install
  step "cargo fmt and clippy"
  cargo fmt --check
  cargo clippy --locked --all-targets -- -D warnings
  if planned cargo-test >/dev/null; then
    step "cargo test"
    cargo test --locked
  fi
}

group_light_packs() {
  if planned packs-check >/dev/null; then
    step "generate_go_packs.py --check"
    "$py" scripts/generate_go_packs.py --check
  fi
  if planned pack-sources >/dev/null; then
    step "pack-sources, evidencebook-skills at $skills_ref"
    clone_at "$cache/evidencebook-skills" https://github.com/action-state-group/evidencebook-skills.git "$skills_ref"
    "$py" scripts/check_pack_sources.py "$cache/evidencebook-skills"
  fi
  if planned vectors >/dev/null; then
    step "conformance and referee vectors"
    "$py" scripts/conformance_vectors.py --check
    "$py" scripts/referee_vectors.py --check
  fi
}

if [[ "$mode" == light ]]; then
  groups=(light_python light_go light_rust light_packs dco)
else
  groups=(python wheel go rust packs vendor_drift dco)
fi
set -m
for g in "${groups[@]}"; do
  ( set -euo pipefail; s=$SECONDS; "group_$g"; echo "== $g passed in $((SECONDS - s))s" ) >"$logs/$g.log" 2>&1 &
  pids+=("$!")
done
step "running ${groups[*]} in parallel (logs: $logs)"

failed=()
for i in "${!groups[@]}"; do
  if wait "${pids[$i]}"; then
    tail -n 1 "$logs/${groups[$i]}.log"
  else
    failed+=("${groups[$i]}")
  fi
done
pids=()
set +m
for g in ${failed[@]+"${failed[@]}"}; do
  printf '\n== %s FAILED; its log:\n' "$g"
  cat "$logs/$g.log"
done
if ((${#failed[@]})); then
  echo "failed: ${failed[*]}" >&2
  exit 1
fi

step "all checks passed"
