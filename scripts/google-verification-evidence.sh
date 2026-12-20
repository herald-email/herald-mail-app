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
tests=(
    TestGoogleOAuthScopesAreProviderAware
    TestPKCEChallengeBoundToCallback
    TestPKCEExchangeSendsVerifier
    TestGoogleRevokeRequestAndErrors
    TestOAuthWaitRequestsOnlyTargetService
    TestOAuthWaitRejectsExplicitPartialConsentBeforeSaving
    TestOAuthWaitModel_CodeSuccessDoesNotSaveBeforeValidation
    TestOAuthWaitModel_CodeSuccessRejectsAuthenticatedEmailMismatch
    TestSettingsDisconnectStopsOldBackendAndResetsState
    TestSettingsAccountsListDeleteKeys
    TestSecureTokensMigrationAndTampering
    TestServiceSecretsMigrationRestartAndRotation
    TestServiceRotationRetriesLockedStoreAfterRestart
    TestServiceCleanupRejectsUntrustedSlot
    TestKeyringMultiAccountRoundTrip
    TestGoogleDisconnectSharedPartialAndRestart
    TestGoogleDisconnectRetriesLockedKeyringWithoutRevokingAgain
    TestGoogleDisconnectReauthorizationPreservesNewGrant
    TestAccountPurgeContactProvenanceAfterRestart
    TestPurgeAccountCacheRemovesOnlySelectedAccount
    TestAccountPurgeScopedRecipientsWithoutCachedMail
    TestAccountPurgeDerivesLegacyFolderOwnership
    TestDisconnectPurgesStandaloneAndPairedCalendarFromMailCaches
    TestDisconnectPurgesOnlyOwnedGeneratedMemories
    TestGmailDisconnectCancelsPendingRequest
    TestDisconnectStopsMultiAccountListeners
    TestDisconnectStopsQueuedCleanup
    TestAccountPurgeEnrichmentUsesOnlyExactContact
    TestSharingPersistsRevocationAcrossSettingsAndRefresh
    TestSharingPreventsRequestsAndSeparatesBackground
    TestSharingRecheckedWhenBackgroundWorkStarts
    TestAIProviderRedirectsAndErrorsStayPrivate
    TestAgentDoesNotFollowProviderRedirectOrExposePayload
    TestMCPConsentBlocksPrivateDataAndRevokes
    TestMCPConsentReadOnlyDeniesEffects
)
mkdir -p reports
report=$(mktemp "reports/google-verification-$(date -u +%Y%m%dT%H%M%SZ)-XXXXXX")
echo "Local evidence report $report"
trap 'if [ "$?" -ne 0 ]; then echo "INCOMPLETE" >> "$report"; fi' EXIT
{
    echo "Surface: synthetic Go tests for TUI model, local backend, OAuth, AI and MCP"
    echo "Uses temporary fixtures and loopback doubles. No verification or assessment verdict."
    date -u +%Y-%m-%dT%H:%M:%SZ
    git rev-parse --verify HEAD
    state=$(git status --porcelain)
    if [ -n "$state" ]; then echo "Working tree modified"; else echo "Working tree clean"; fi
    go version
    if [ "$#" = 1 ]; then
        if ! [ -f "$1" ]; then echo 'Missing release binary' >&2; exit 2; fi
        printf 'Supplied binary SHA256 '
        shasum -a 256 < "$1" | awk '{print $1}'
    else
        echo "No release binary supplied"
    fi
    echo "Storage preflight override for synthetic fixtures only. Test volume encryption separately."
} >> "$report"
pattern=$(IFS='|'; echo "${tests[*]}")
# The Go runner must not silently succeed if a test was deleted, skipped or renamed.
if ! HERALD_ALLOW_UNVERIFIED_STORAGE=1 go test -count=1 -tags sqlite_fts5 -v \
    ./internal/{app,config,backend,oauth,cache,cleanup,ai,agent,mcpserver} \
    -run "^($pattern)$" 2>&1 | awk '/^--- (PASS|FAIL|SKIP): Test[A-Za-z0-9_]+ /{print $2,$3} /^FAIL[[:space:]]+github.com\/herald-email\/herald-mail-app\/internal\/[a-z]+[[:space:]]/{print $1,$2}' >> "$report"; then
    echo 'A package failed. Run the affected tests locally for details.' >&2
    exit 1
fi
for test in "${tests[@]}"; do
    if ! grep -Fxq "PASS: $test" "$report"; then
        echo "Missing passing result for $test" >&2
        exit 1
    fi
done
echo "Passed ${#tests[@]} required synthetic tests" | tee -a "$report"
