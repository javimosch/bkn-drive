#!/bin/bash
# install-hooks.sh: use the hooks tracked in .githooks (once per clone).
#   pre-commit  fast checks: gofmt, vet, build, tests, generic guard on what is staged
#   commit-msg  the generic guard on the message
#   pre-push    everything, with -race, plus the guard over the commits being pushed
# Skip one with `git commit --no-verify` (CI is the backstop that will not skip it).
set -eu
cd "$(git rev-parse --show-toplevel)"
chmod +x .githooks/* scripts/*.sh
git config core.hooksPath .githooks
echo "hooks installed (core.hooksPath = .githooks)"
if [ ! -r "${GENERIC_GUARD_TERMS_FILE:-$HOME/.config/bkn-drive/generic-guard-terms}" ] && [ -z "${GENERIC_GUARD_TERMS:-}" ]; then
  echo "note: no generic-guard terms configured; put a regex on one line in ~/.config/bkn-drive/generic-guard-terms"
fi
