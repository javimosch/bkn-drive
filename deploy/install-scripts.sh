#!/bin/sh
# install-scripts.sh: install or update the scripts and hooks bkn-drive needs INSIDE bkn.
#
# Run it wherever the `bkn` command line can reach bkn's database (the bkn host), with bkn's
# own environment loaded (BKN_DATA, BKN_FILES_DIR, ...). It is idempotent: a missing script
# is created, an existing one is updated, so running it again after an upgrade is the upgrade.
#
#   BKN_DRIVE_EVENT_EMAIL=events@example.org ./deploy/install-scripts.sh
#
# BKN_DRIVE_EVENT_EMAIL (optional) is the events service account. It is stored privately in
# bkn so the invitation scripts can refuse it: that account must never be invited or reset.
set -eu
here=$(cd "$(dirname "$0")/.." && pwd)
S="$here/bkn-scripts"
BKN="${BKN_BIN:-bkn}"

script() { # name file [flags for create]
  name=$1; file=$2; shift 2
  if "$BKN" script show "$name" >/dev/null 2>&1; then
    "$BKN" script update "$name" --file "$file" "$@" >/dev/null && echo "updated script $name"
  else
    "$BKN" script create "$name" --file "$file" "$@" >/dev/null && echo "created script $name"
  fi
}
hook() { # name script [flags]
  name=$1; sc=$2; shift 2
  if "$BKN" hooks show "$name" >/dev/null 2>&1; then
    "$BKN" hooks update "$name" --script "$sc" "$@" >/dev/null && echo "updated hook $name"
  else
    "$BKN" hooks create "$name" --script "$sc" "$@" >/dev/null && echo "created hook $name"
  fi
}

script drive-register    "$S/drive-register.js"    --run-access user
MAILNET="${BKN_DRIVE_MAIL_HOST:-api.resend.com}"
script drive-invite      "$S/drive-invite.js"      --run-access user --allow-net "$MAILNET" --timeout 20000
script drive-members     "$S/drive-members.js"     --run-access user
script drive-tenant      "$S/drive-tenant.js"
script drive-invite-hook "$S/drive-invite-hook.js" --allow-net "$MAILNET" --timeout 20000
# public: the invitation token is the credential, and the rate limit is load-bearing
hook   drive-invite drive-invite-hook --max-bytes 4096 --rate-limit 30

if [ -n "${BKN_DRIVE_EVENT_EMAIL:-}" ]; then
  "$BKN" kv set drive.service_email "$BKN_DRIVE_EVENT_EMAIL" >/dev/null && echo "stored the service account (private)"
fi
