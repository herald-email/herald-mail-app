"""Keep only known check names, source identity, toolchain and package hashes."""
import base64
import datetime
import hashlib
import json
import os
import secrets
import shutil
import subprocess
import sys
import tarfile
import tempfile
from pathlib import Path


PREFIX = "github.com/herald-email/herald-mail-app/internal/"
BINARIES = ("herald", "herald-mcp-server", "herald-ssh-server")
CHECKS = (
    ("oauth", "TestGoogleOAuthScopesAreProviderAware"),
    ("oauth", "TestPKCEChallengeBoundToCallback"),
    ("oauth", "TestPKCEExchangeSendsVerifier"),
    ("oauth", "TestGoogleRevokeRequestAndErrors"),
    ("app", "TestOAuthWaitRequestsOnlyTargetService"),
    ("app", "TestOAuthWaitRejectsExplicitPartialConsentBeforeSaving"),
    ("app", "TestOAuthWaitModel_CodeSuccessDoesNotSaveBeforeValidation"),
    ("app", "TestOAuthWaitModel_CodeSuccessRejectsAuthenticatedEmailMismatch"),
    ("app", "TestSettingsDisconnectStopsOldBackendAndResetsState"),
    ("app", "TestSettingsAccountsListDeleteKeys"),
    ("config", "TestSecureTokensMigrationAndTampering"),
    ("config", "TestServiceSecretsMigrationRestartAndRotation"),
    ("config", "TestServiceRotationRetriesLockedStoreAfterRestart"),
    ("config", "TestServiceCleanupRejectsUntrustedSlot"),
    ("config", "TestKeyringMultiAccountRoundTrip"),
    ("config", "TestGoogleDisconnectSharedPartialAndRestart"),
    ("config", "TestGoogleDisconnectRetriesLockedKeyringWithoutRevokingAgain"),
    ("config", "TestGoogleDisconnectReauthorizationPreservesNewGrant"),
    ("cache", "TestAccountPurgeContactProvenanceAfterRestart"),
    ("cache", "TestPurgeAccountCacheRemovesOnlySelectedAccount"),
    ("cache", "TestAccountPurgeScopedRecipientsWithoutCachedMail"),
    ("cache", "TestAccountPurgeDerivesLegacyFolderOwnership"),
    ("backend", "TestDisconnectPurgesStandaloneAndPairedCalendarFromMailCaches"),
    ("backend", "TestDisconnectPurgesOnlyOwnedGeneratedMemories"),
    ("backend", "TestGmailDisconnectCancelsPendingRequest"),
    ("backend", "TestDisconnectStopsMultiAccountListeners"),
    ("cleanup", "TestDisconnectStopsQueuedCleanup"),
    ("cache", "TestAccountPurgeEnrichmentUsesOnlyExactContact"),
    ("config", "TestSharingPersistsRevocationAcrossSettingsAndRefresh"),
    ("ai", "TestSharingPreventsRequestsAndSeparatesBackground"),
    ("ai", "TestSharingRecheckedWhenBackgroundWorkStarts"),
    ("ai", "TestAIProviderRedirectsAndErrorsStayPrivate"),
    ("agent", "TestAgentDoesNotFollowProviderRedirectOrExposePayload"),
    ("mcpserver", "TestMCPConsentBlocksPrivateDataAndRevokes"),
    ("mcpserver", "TestMCPConsentReadOnlyDeniesEffects"),
    ("config", "TestGoogleReviewRequiresCurrentDecisionAndConsent"),
    ("config", "TestGoogleReviewKimiRequiresContractAndCredentialBinding"),
    ("config", "TestGoogleReviewKimiHostRequiresContractWhenProviderRenamed"),
    ("ai", "TestGoogleReviewBlocksInferenceBeforeNetwork"),
    ("mcpserver", "TestMCPGoogleReviewHoldPrecedesReadEvenWithConsent"),
    ("aipolicy", "TestClientForcesStoreFalseOnCompletionsAndResponses"),
)


def sha256(stream):
    digest = hashlib.sha256()
    for chunk in iter(lambda: stream.read(1024 * 1024), b""):
        digest.update(chunk)
    return digest.hexdigest()


def check_binary(path, name, info):
    # Build flags can contain private configuration. Never emit the metadata,
    # even on a mismatch. Only compare release identity and toolchain fields.
    data = json.loads(command("go", "version", "-m", "-json", str(path)))
    expected = {"vcs.revision": info["commit"], "vcs.modified": "false", "CGO_ENABLED": "1"}
    expected["GOOS"], expected["GOARCH"] = info["target"].split("/")
    actual = {item["Key"]: item.get("Value") for item in data.get("Settings", []) if item["Key"] in expected}
    if (actual != expected or data.get("GoVersion") != info["go_version"]
            or data.get("Path") != "github.com/herald-email/herald-mail-app/cmd/" + name):
        raise ValueError("Packaged binary does not match release checkout or target")


def release_hashes(path, info):
    # Only copy regular, allowlisted payloads to a private temporary file.
    # Never extract archive paths or execute the packaged binaries.
    root = path.name.removesuffix(".tar.gz")
    binaries = {}
    with tarfile.open(path, "r:gz") as archive:
        for entry in archive:
            if entry.isdir() and entry.name.rstrip("/") == root:
                continue
            name = entry.name.removeprefix(root + "/")
            if not entry.isfile() or entry.name != root + "/" + name or name not in BINARIES or name in binaries:
                raise ValueError("Unexpected release contents")
            with archive.extractfile(entry) as payload:
                with tempfile.NamedTemporaryFile() as binary:
                    shutil.copyfileobj(payload, binary)
                    binary.seek(0)
                    check_binary(binary.name, name, info)
                    binaries[name] = sha256(binary)
    if set(binaries) != set(BINARIES):
        raise ValueError("Missing release binary")
    with path.open("rb") as stream:
        return {"archive_sha256": sha256(stream), "binary_sha256": binaries}


def collect(lines):
    passed = set()
    for line in lines:
        event = json.loads(line)
        action = event["Action"]
        if action in ("skip", "fail", "build-fail"):
            raise ValueError("Skipped or failed check")
        name = event.get("Test")
        if action != "pass" or not name or "/" in name:
            continue
        key = (event["Package"].removeprefix(PREFIX), name)
        if event["Package"] != PREFIX + key[0] or key not in CHECKS or key in passed:
            raise ValueError("Unexpected check")
        passed.add(key)
    if len(passed) != len(CHECKS):
        raise ValueError("Missing check")
    return {package + "." + name: "pass" for package, name in CHECKS}


def run_checks():
    pattern = "^(" + "|".join(name for _, name in CHECKS) + ")$"
    packages = sorted({"./internal/" + package for package, _ in CHECKS})
    with tempfile.TemporaryDirectory() as tmp:
        env = dict(os.environ, HERALD_ALLOW_UNVERIFIED_STORAGE="1",
                   HERALD_LOG_DIR=tmp, HERALD_TOKEN_STORE_KEY=base64.b64encode(secrets.token_bytes(32)).decode("ascii"))
        result = subprocess.run(
            ["go", "test", "-count=1", "-tags", "sqlite_fts5", "-json", *packages, "-run", pattern],
            env=env, stdout=subprocess.PIPE, stderr=subprocess.DEVNULL, check=True,
        )
    return collect(result.stdout.splitlines())


def command(*args):
    return subprocess.check_output(args, text=True, stderr=subprocess.DEVNULL).strip()


def metadata():
    commit = command("git", "rev-parse", "--verify", "HEAD")
    if os.environ.get("GITHUB_SHA", commit) != commit:
        raise ValueError("Checkout changed")
    version, os_name, arch = command("go", "env", "GOVERSION", "GOOS", "GOARCH").splitlines()
    return {
        "commit": commit,
        "utc": datetime.datetime.now(datetime.timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ"),
        "go_version": version,
        "target": os_name + "/" + arch,
    }


def checks(report, binary=None):
    record = metadata()
    record["working_tree_clean"] = not command("git", "status", "--porcelain")
    record["synthetic"] = True
    record["storage_preflight_override"] = True
    with report.open("a") as output:
        print("Surface: synthetic Go tests for TUI model, local backend, OAuth, AI and MCP", file=output)
        print("Uses temporary fixtures and loopback doubles. No verification or assessment verdict.", file=output)
        print(record["utc"], record["commit"], sep="\n", file=output)
        print("Working tree clean" if record["working_tree_clean"] else "Working tree modified", file=output)
        print("go version", record["go_version"], record["target"], file=output)
        if binary is not None:
            with Path(binary).open("rb") as stream:
                record["binary_sha256"] = sha256(stream)
            print("Supplied binary SHA256", record["binary_sha256"], file=output)
        else:
            print("No release binary supplied", file=output)
        print("Storage preflight override for synthetic fixtures only. Test volume encryption separately.", file=output)
        record["checks"] = run_checks()
        for _, name in CHECKS:
            print("PASS:", name, file=output)
        summary = f"Passed {len(CHECKS)} required synthetic tests"
        print(summary, file=output)
    with Path(str(report) + ".json").open("x") as output:
        json.dump(record, output, indent=2)
        output.write("\n")
    print(summary)


if __name__ == "__main__":
    try:
        if sys.argv[1] == "release":
            artifact = Path(sys.argv[2])
            info = metadata()
            if not artifact.name.endswith("-" + info["target"].replace("/", "-") + ".tar.gz"):
                raise ValueError("Wrong release target")
            print(json.dumps({**info, **release_hashes(artifact, info), "build_identity_verified": True}, indent=2))
        else:
            checks(Path(sys.argv[2]), *sys.argv[3:])
    except (OSError, ValueError, KeyError, tarfile.TarError, subprocess.CalledProcessError):
        sys.exit("Incomplete verification evidence. Check the checkout, artifacts and required tests locally.")
