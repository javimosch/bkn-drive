#!/bin/bash
# dev-bkn.sh: build the bkn this repository is tested against, once, into ~/.cache/bkn-drive.
# check.sh then finds it by itself and runs the isolation tests. The commit is the one in
# scripts/bkn-ref, the same one CI uses.
set -eu
cd "$(git rev-parse --show-toplevel)"
ref="$(tr -d '[:space:]' < scripts/bkn-ref)"
cache="${XDG_CACHE_HOME:-$HOME/.cache}/bkn-drive"
mkdir -p "$cache"
if [ ! -d "$cache/bkn-src/.git" ]; then git clone -q https://github.com/javimosch/bkn.git "$cache/bkn-src"; fi
git -C "$cache/bkn-src" fetch -q origin "$ref" 2>/dev/null || git -C "$cache/bkn-src" fetch -q origin
git -C "$cache/bkn-src" checkout -q "$ref"
( cd "$cache/bkn-src" && go build -o "$cache/bkn" . )
echo "built bkn $ref at $cache/bkn"
echo "isolation tests will now run from ./scripts/check.sh and the git hooks"
