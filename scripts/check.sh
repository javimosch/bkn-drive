#!/bin/bash
# check.sh: the checks CI runs, runnable on your machine (and by the git hooks).
#
#   ./scripts/check.sh            everything, with the race detector (what pre-push runs)
#   ./scripts/check.sh --fast     no race detector (what pre-commit runs)
#   ./scripts/check.sh --staged   the generic guard scans what is staged instead of the tree
#
# The isolation tests need a real bkn. If BKN_BIN / BKN_EXAMPLES are not set, a bkn built by
# ./scripts/dev-bkn.sh (in ~/.cache/bkn-drive) is used when present; otherwise they are
# SKIPPED, and this script says so loudly rather than pretending they ran.
set -u
cd "$(git rev-parse --show-toplevel)" || exit 1
fast=0; staged=0
for a in "$@"; do
  case "$a" in --fast) fast=1 ;; --staged) staged=1 ;; *) echo "unknown option $a" >&2; exit 2 ;; esac
done

cache="${XDG_CACHE_HOME:-$HOME/.cache}/bkn-drive"
if [ "$fast" = 1 ]; then
  # fast = what runs on every commit: the isolation tests (a real bkn, ~10s) wait for pre-push
  unset BKN_BIN BKN_EXAMPLES
elif [ -z "${BKN_BIN:-}" ] && [ -x "$cache/bkn" ] && [ -d "$cache/bkn-src/examples/drive" ]; then
  export BKN_BIN="$cache/bkn" BKN_EXAMPLES="$cache/bkn-src/examples/drive"
fi

fail=0
step() { printf '\n== %s\n' "$1"; }

step "gofmt"
unformatted="$(gofmt -l .)"
if [ -n "$unformatted" ]; then echo "not gofmt-clean (run gofmt -w):"; echo "$unformatted"; fail=1; else echo ok; fi

step "go vet"
go vet ./... || fail=1

step "build"
go build -o /dev/null . || fail=1

if [ "$fast" = 1 ]; then step "unit tests"; race=""; else step "unit tests (-race)"; race="-race"; fi
out="$(mktemp)"
go test $race -count=1 ./... >"$out" 2>&1
rc=$?   # the exit code of go test itself: never judge a run by a piped tail
tail -n 15 "$out"
rm -f "$out"
[ "$rc" = 0 ] || fail=1

if [ -n "${BKN_BIN:-}" ] && [ -n "${BKN_EXAMPLES:-}" ]; then
  echo "(the isolation tests ran against $BKN_BIN)"
elif [ "$fast" = 1 ]; then
  echo "(the isolation tests run at pre-push, or with ./scripts/check.sh)"
else
  echo "!! the isolation tests were SKIPPED: no bkn available. Run ./scripts/dev-bkn.sh once, or set BKN_BIN and BKN_EXAMPLES."
fi

step "generic guard"
if [ "$staged" = 1 ]; then ./scripts/check-generic.sh --staged || fail=1; else ./scripts/check-generic.sh || fail=1; fi

echo
if [ "$fail" = 0 ]; then echo "all checks passed"; else echo "CHECKS FAILED"; fi
exit "$fail"
