#!/bin/bash
# check-generic.sh: fail if names that must stay out of this repository appear in it.
#
#   GENERIC_GUARD_TERMS='regex' ./scripts/check-generic.sh [--range BASE..HEAD]
#
# Scans the tracked files and, with --range, the commit messages in that range.
# It reports FILE:LINE only, never the matching text: CI logs are public, and the
# match is exactly the name we are keeping out. With no terms configured it says so
# and exits 0, so forks and local runs are not blocked.
set -u
terms="${GENERIC_GUARD_TERMS:-}"
if [ -z "$terms" ]; then
  echo "generic guard: GENERIC_GUARD_TERMS is not set, nothing to check"
  exit 0
fi
range=""
if [ "${1:-}" = "--range" ]; then range="${2:-}"; fi

bad=0
hits="$(git grep -I -n -i -E -e "$terms" -- . ':!.github' ':!scripts/check-generic.sh' | cut -d: -f1,2)"
if [ -n "$hits" ]; then
  echo "generic guard: a configured term appears in the tree at:"
  echo "$hits" | sed 's/^/  /'
  bad=1
fi
if [ -n "$range" ]; then
  if git log "$range" --format='%H %B' | grep -q -i -E -e "$terms"; then
    echo "generic guard: a configured term appears in a commit message in $range:"
    git log "$range" --format='%H' | while read -r c; do
      git log -1 --format=%B "$c" | grep -q -i -E -e "$terms" && echo "  $c"
    done
    bad=1
  fi
fi
[ "$bad" = 0 ] && echo "generic guard: clean"
exit "$bad"
