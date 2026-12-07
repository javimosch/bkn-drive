#!/bin/sh
# One-time bkn setup for event galleries. Run on the bkn host with bkn's env
# loaded (BKN_HOME, BKN_DATA, BKN_FILES_DIR, BKN_ADMIN_TOKEN, ...).
# Usage: setup-events.sh <bkn-src>/examples/drive <bkn-drive-repo> <events-account-email> <quota-bytes> <max-file-bytes>
set -eu
EX=$1; REPO=$2; EMAIL=$3; QUOTA=${4:-10737418240}; MAXFILE=${5:-524288000}
URL=${BKN_URL:-http://127.0.0.1:8804}

# Set the size cap NOW: re-running `ns create` later regenerates the signing key.
bkn files ns create drive-blobs --max-bytes "$MAXFILE" --signing-key auto
bkn script create drive          --file "$EX/drive.js"          --run-access user
bkn script create drive-upload   --file "$EX/drive-upload.js"
bkn script create drive-register --file "$REPO/bkn-scripts/drive-register.js" --run-access user
# Hook cap covers the non-streaming fallback (base64 = 4/3 of the file).
bkn hooks create drive-upload --script drive-upload --max-bytes $((MAXFILE * 4 / 3 + 1048576)) --rate-limit 600

echo "Create the account:  bkn auth user create $EMAIL --password-stdin"
echo "Then set the quota:"
echo "curl -s -H \"Authorization: Bearer \$BKN_ADMIN_TOKEN\" -H 'Content-Type: application/json' \\"
echo "  -d '{\"op\":\"policy-set\",\"target\":\"global\",\"max_storage_bytes\":$QUOTA,\"max_upload_bytes\":$MAXFILE}' $URL/v1/script/drive/run"
