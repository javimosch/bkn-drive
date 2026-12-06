#!/bin/bash
# check-generic.sh: fail if names that must stay out of this repository appear in it.
#
#   ./scripts/check-generic.sh                    the tracked files (working tree)
#   ./scripts/check-generic.sh --staged           what is staged (used by the pre-commit hook)
#   ./scripts/check-generic.sh --message FILE     a commit message file (commit-msg hook)
#   ./scripts/check-generic.sh --range A..B       the commit messages in a range (pre-push, CI)
#
# The terms are a regular expression, read from $GENERIC_GUARD_TERMS or, failing that,
# the first non-comment line of $GENERIC_GUARD_TERMS_FILE (default
# ~/.config/bkn-drive/generic-guard-terms). They live OUTSIDE the repository on purpose:
# the list of names to keep out must not be published with it. In CI it is a secret.
#
# It reports FILE:LINE only, never the matching text: CI logs are public, and the match is
# exactly the name being kept out. With no terms configured it says so and exits 0.
set -u
terms="${GENERIC_GUARD_TERMS:-}"
file="${GENERIC_GUARD_TERMS_FILE:-$HOME/.config/bkn-drive/generic-guard-terms}"
if [ -z "$terms" ] && [ -r "$file" ]; then
  terms="$(grep -v -E '^\s*(#|$)' "$file" | head -n1)"
fi
if [ -z "$terms" ]; then
  echo "generic guard: no terms configured (GENERIC_GUARD_TERMS or $file), nothing to check"
  exit 0
fi

tree=1; staged=0; msgfile=""; range=""
while [ $# -gt 0 ]; do
  case "$1" in
    --staged)  staged=1; tree=0 ;;
    --message) msgfile="${2:-}"; tree=0; shift ;;
    --range)   range="${2:-}"; tree=0; shift ;;
    --tree)    tree=1 ;;
    *) echo "check-generic.sh: unknown option $1" >&2; exit 2 ;;
  esac
  shift
done

excl=(-- . ':!.github' ':!scripts/check-generic.sh')
bad=0
scan() { # $1 = where, rest = git grep options
  local where="$1"; shift
  local hits
  hits="$(git grep "$@" -I -n -i -E -e "$terms" "${excl[@]}" | cut -d: -f1,2)"
  if [ -n "$hits" ]; then
    echo "generic guard: a configured term appears in $where at:"
    echo "$hits" | sed 's/^/  /'
    bad=1
  fi
}
[ "$tree" = 1 ] && scan "the tree"
[ "$staged" = 1 ] && scan "what is staged" --cached

if [ -n "$msgfile" ]; then
  if grep -q -i -E -e "$terms" "$msgfile" 2>/dev/null; then
    echo "generic guard: the commit message contains a configured term"
    bad=1
  fi
fi
if [ -n "$range" ]; then
  while read -r c; do
    if git log -1 --format=%B "$c" | grep -q -i -E -e "$terms"; then
      echo "generic guard: a configured term appears in the message of commit $c"
      bad=1
    fi
  done < <(git log "$range" --format=%H)
fi
[ "$bad" = 0 ] && echo "generic guard: clean"
exit "$bad"
