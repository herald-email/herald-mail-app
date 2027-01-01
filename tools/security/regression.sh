#!/usr/bin/env bash
set -euo pipefail
umask 077
tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT
export HERALD_DISABLE_APPLE_CONTACTS=1
export HERALD_ALLOW_UNVERIFIED_STORAGE=1
export HERALD_LOG_DIR="$tmp/logs"
export HERALD_TOKEN_STORE_KEY="$(openssl rand -base64 32)"
python3 tools/security/check-docs.py
go run ./tools/testmail-sanitize -validate internal/testmail/testdata/corpus
go mod verify
go test -race -count=1 -timeout 15m ./... > "$tmp/tests" 2>&1 || {
  grep -E '^FAIL[[:space:]]|^WARNING: DATA RACE|^--- FAIL: Test[A-Za-z0-9_]+' "$tmp/tests" | cut -d/ -f1 || true
  exit 1
}
echo 'Race and synthetic policy suites passed'
