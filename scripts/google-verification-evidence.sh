#!/usr/bin/env bash
# Local, synthetic evidence only. Never gather an environment dump, build
# metadata (linker flags), provider payloads, user config or raw Go test logs.
set -euo pipefail
umask 077
cd "$(dirname "$0")/.."
if [ "$#" -gt 1 ]; then
    echo "Usage: $0 [path-to-release-binary]" >&2
    exit 2
fi
mkdir -p reports
report=$(mktemp "reports/google-verification-$(date -u +%Y%m%dT%H%M%SZ)-XXXXXX")
echo "Local evidence report $report"
trap 'if [ "$?" -ne 0 ]; then echo "INCOMPLETE" >> "$report"; fi' EXIT
python3 scripts/verification_evidence.py checks "$report" "$@"
if [ -n "${GITHUB_OUTPUT:-}" ]; then
    printf 'evidence=%s.json\n' "$report" >> "$GITHUB_OUTPUT"
fi
