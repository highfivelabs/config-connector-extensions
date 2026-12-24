#!/usr/bin/env bash
# Copyright 2026 High Five Labs
# SPDX-License-Identifier: Apache-2.0
#
# What a pull request must run, from the paths it changes (decided
# 2026-11-10: the whole suite nightly, otherwise only what changed).
#
#   hack/ci/select.sh plan BASE HEAD   the plan for git diff BASE...HEAD
#   hack/ci/select.sh plan-files       the plan for the paths on stdin
#   hack/ci/select.sh run GROUP...     check:static, build, the groups' tests
#   hack/ci/select.sh full             task check
#
# run and full do one shard's part when krm-ci splits the test job (its
# test_shards; KRM_SHARD of KRM_SHARDS, HFL-1800): every shard tests its
# share of the packages (krm-ci's ci/krm/shard.sh: each package in exactly
# one shard), and shard 1 also does everything that is not a package's tests.
#
# The plan, as GITHUB_OUTPUT lines:
#   mode=none    docs only: nothing heavy runs
#   mode=groups  check:static, build and the tests of the groups only
#   mode=full    task check
#   groups=...   the groups (mode=groups)
#   e2e=true     task operator-e2e runs too
#
# Each path is one of:
#   docs      *.md, docs/, LICENSE, NOTICE; UPSTREAM.md unless a row
#             with a commit (the pin) changed
#   group G   apis/G/, pkg/controller/direct/G/ (kind group G: its unit
#             and envtest tests are in those packages); hack/coverage/
#             and docs/coverage/ (group coverage: its tests and
#             task coverage:check)
#   adjacent  what a kind's pull request also touches and check:static or
#             the operator e2e covers: config/crds/, pkg/controller/
#             controllers.go, pkg/test/mockenv/, tests/operator/; and
#             .github/ (the lint job checks the workflows; hack/ci/ stays
#             full: its tool pins and test settings act only while the
#             tests run)
#   full      everything else: go.mod, patches/, the pin, upstream.yaml,
#             cmd/, pkg/ (the runtime, the operator), hack/ (hack/ci/ too),
#             Taskfile.yml, taskfiles/, config/ (the rest)
# A pull request is full if any path is; else groups if any path is a
# group or adjacent; else none. The nightly run (nightly.yml) runs
# everything on main, which catches what a group's tests miss.
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
cd "$ROOT"

# classify PATH: prints "docs", "adjacent", "full" or "group G".
classify() {
  local p="$1" g
  case "$p" in
    # UPSTREAM.md holds the pin (a table row with a commit) and prose that
    # a kind's pull request updates; only a changed pin row is full.
    UPSTREAM.md) if [[ "${PIN_CHANGED:-1}" == 1 ]]; then echo full; else echo docs; fi ;;
    # docs/coverage/ is hack/coverage's output and hand-kept inputs
    # (priority.csv, sources.yaml): coverage:check holds them (HFL-909).
    docs/coverage/*) echo "group coverage" ;;
    *.md|docs/*|LICENSE|NOTICE) echo docs ;;
    apis/*/*)
      g="${p#apis/}"; echo "group ${g%%/*}" ;;
    pkg/controller/direct/*/*)
      g="${p#pkg/controller/direct/}"; echo "group ${g%%/*}" ;;
    hack/coverage/*) echo "group coverage" ;;
    config/crds/*|pkg/controller/controllers.go|pkg/test/mockenv/*|tests/operator/*) echo adjacent ;;
    .github/*) echo adjacent ;;
    *) echo full ;;
  esac
}

# pkgs GROUP: the group's Go packages that exist. hack/coverage is a
# module of its own, so its tests run apart (run_groups).
pkgs() {
  local d
  if [[ "$1" == coverage ]]; then return; fi
  for d in "apis/$1" "pkg/controller/direct/$1"; do
    [[ -d "$d" ]] && echo "./$d/..."
  done
  return 0
}

plan() {
  local p c mode=none groups="" full="" lines=""
  while IFS= read -r p; do
    [[ -n "$p" ]] || continue
    c="$(classify "$p")"
    lines="$lines$c	$p
"
    case "$c" in
      full) full=1 ;;
      group*) groups="$groups ${c#group }"; [[ "$mode" == none ]] && mode=groups ;;
      adjacent) [[ "$mode" == none ]] && mode=groups ;;
    esac
  done
  [[ -n "$full" ]] && mode=full
  groups="$(echo "$groups" | tr ' ' '\n' | sed '/^$/d' | sort -u | tr '\n' ' ' | sed 's/ $//')"
  [[ "$mode" == groups ]] || groups=""
  local e2e=false
  [[ "$mode" == none ]] || e2e=true
  echo "mode=$mode"
  echo "groups=$groups"
  echo "e2e=$e2e"
  # The why, for the job summary (stderr).
  {
    echo "### What this pull request runs: $mode${groups:+ ($groups)}"
    echo
    echo "| Class | Paths | Example |"
    echo "| --- | --- | --- |"
    printf '%s' "$lines" | awk -F'\t' 'NF == 2 { n[$1]++; if (!($1 in ex)) ex[$1] = $2 } END { for (c in n) printf "| %s | %d | `%s` |\n", c, n[c], ex[c] }' | sort
  } >&2
}

sharded() { [[ "${KRM_SHARDS:-1}" != 1 ]]; }
first() { ! sharded || [[ "${KRM_SHARD:?}" == 1 ]]; }

# share PATTERN...: this shard's packages of the patterns, those with tests.
share() { "${KRM_CI_DIR:?}/ci/krm/shard.sh" "$@"; }

run_full() {
  if ! sharded; then task check; return; fi
  local mine
  mine="$(share ./... | xargs)"
  # The module has far more packages with tests than there are shards.
  [[ -n "$mine" ]] || { echo "select.sh full: shard ${KRM_SHARD} of ${KRM_SHARDS} has no packages" >&2; exit 1; }
  if first; then task check:untested; fi
  echo "select.sh: shard ${KRM_SHARD} of ${KRM_SHARDS} tests $(wc -w <<<"$mine" | xargs) packages"
  task test:pkgs PKGS="$mine"
}

run_groups() {
  [[ $# -gt 0 ]] || { echo "select.sh run: no groups; running check:static and build only"; }
  local g all=""
  for g in "$@"; do all="$all $(pkgs "$g" | tr '\n' ' ')"; done
  all="$(echo "$all" | xargs)"
  if first; then
    task check:static
    task build
  fi
  if sharded && [[ -n "$all" ]]; then
    # shellcheck disable=SC2086
    all="$(share $all | xargs)"
  fi
  if [[ -n "$all" ]]; then
    echo "select.sh: the tests of $*: $all"
    task test:pkgs PKGS="$all"
  fi
  for g in "$@"; do
    if [[ "$g" == coverage ]] && first; then
      echo "select.sh: the tests of coverage: hack/coverage (its own module), then coverage:check"
      (cd hack/coverage && go test ./... -count=1)
      task coverage:check
    fi
  done
}

case "${1:-}" in
  plan)
    [[ $# -eq 3 ]] || { echo "usage: hack/ci/select.sh plan BASE HEAD" >&2; exit 2; }
    # A diff that fails must fail the plan, never read as "nothing changed".
    files="$(git diff --name-only --no-renames "$2...$3")"
    pin="$(git diff "$2...$3" -- UPSTREAM.md)"
    PIN_CHANGED=0
    if grep -qE '^[-+][|].*[0-9a-f]{40}' <<<"$pin"; then PIN_CHANGED=1; fi
    PIN_CHANGED="$PIN_CHANGED" plan <<<"$files" ;;
  plan-files) plan ;;
  run) shift; run_groups "$@" ;;
  full) run_full ;;
  *) echo "usage: hack/ci/select.sh plan BASE HEAD | plan-files | run GROUP... | full" >&2; exit 2 ;;
esac
