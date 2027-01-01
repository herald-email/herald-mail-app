"""Run mandatory synthetic attachment checks and emit only allowlisted evidence."""
import argparse
import collections
import hashlib
import json
import math
import os
from pathlib import Path
import platform
import re
import subprocess
import tempfile

CASES = {
    "image.jpg": "screened", "image.png": "screened", "fixture.docx": "screened",
    "text.pdf": "screened", "raster.pdf": "screened", "mixed.pdf": "screened",
    "hidden.pdf": "withheld", "last.pdf": "withheld", "ocr-policy.pdf": "withheld",
    "blank.pdf": "incomplete", "excess.pdf": "unsupported",
    "layer.pdf": "unsupported", "action.pdf": "unsupported",
}
CHECKS = {
    "inspection": """WordProfile WordRunOrder WordChannels WordBudgets WordTotalBudget WordVisibilityAndOrder WordPackageLimits WordOfficeFormatsStayUnsupported WordExactProjection MalformedProfile
        PDFUnsupportedAndDimensions PDFAdmissionProfile PDFNoPartialRefusal PDFParserAdmission PDFRendererReference OCRRequiresConfidentCompleteWords InspectionNoPartialText
        RealWorkerIsolation LanguageAndMemoryPrerequisites InspectionRevocation
        InspectionQueueCancellationAndRecovery PDFChannelDecisions""",
    "app": "F10Projection NoAutomaticPreviewVision InspectAttachmentProfilesAndAccountChange",
    "mcpserver": """AICopyAdmission AIRejectsMissingConsent AISeparateCacheThreadAndCustom AttachmentOutcomes
        AttachmentTransportMatrix AttachmentResponseContract InspectionTransportRecovery AttachmentReadAndApprovalBoundaries LegacyDaemonAttachmentRefusal
        VirtualLabInspectionProjection PartTransportEscapingAndLimits RemoteAttachmentCannotWriteToDisk
        VirtualLabDaemonBackedMCPForwardAndAttachments MCPReviewIsLocalAndChecksRevocationAfterApproval
        MCPDetectorMissDoesNotGrantAuthority MCPScreenRetrievedBodyBeforeReturnOrInference""",
    "imap": "BoundedPartsMailLab AggregatePartsMailLab PartSelectionLimits",
    "agent": "AgentUntrustedMailCannotDispatchMutation AgentDetectorMissCannotDispatchMutation AgentOutputCannotAuthorizeNewDataTransfers",
    "rules": "RulesExternalGuardAndScreeningPreventEgress AutomationRequiresMatchingScopeAndEnabledRule",
}
CHANNELS = ["text.pdf", "mixed.pdf", "raster.pdf", "hidden.pdf", "last.pdf", "ocr-policy.pdf"]
REPEATS = 10


def run(*args, cwd=None):
    completed = subprocess.run(args, stdout=subprocess.PIPE, stderr=subprocess.STDOUT, cwd=cwd)
    if completed.returncode:
        raise SystemExit(f"Required command failed ({Path(args[0]).name}). Rerun privately for diagnostics.")
    return completed.stdout.decode()


def validate(events, required, count):
    passed = collections.Counter()
    for event in events:
        name = event.get("Test")
        if event["Action"] in ("skip", "fail"):
            raise SystemExit("Mandatory verification skipped or failed")
        if event["Action"] == "pass" and name:
            passed[name] += 1
    for name in required:
        if passed[name] != count:
            raise SystemExit(f"Missing required passes for {name}")


def tests(package, names, children=(), count=1):
    pattern = "^(" + "|".join(names) + ")$"
    raw = run("go", "test", "-json", "-count", str(count), "-run", pattern, "./internal/" + package)
    events = [json.loads(line) for line in raw.splitlines()]
    validate(events, [*names, *children], count)
    return events


def supported(tmp):
    if (platform.system(), platform.machine(), run("go", "env", "CGO_ENABLED").strip()) != ("Darwin", "arm64", "1"):
        raise SystemExit("Apple Silicon macOS and CGO required")
    versions = {}
    for tool, pattern in (("tesseract", r"tesseract 5\.\d+\.\d+"),
                          *((name, name + r" version \d+\.\d+\.\d+") for name in ("pdfinfo", "pdftotext", "pdftoppm"))):
        output = run("/opt/homebrew/bin/" + tool, "--version" if tool == "tesseract" else "-v")
        match = re.match(pattern, output)
        if not match:
            raise SystemExit(f"Incompatible {tool}")
        versions[tool] = match.group().split()[-1]
    if len({versions[t] for t in ("pdfinfo", "pdftotext", "pdftoppm")}) != 1:
        raise SystemExit("Inconsistent Poppler tools")
    pin = hashlib.sha256(Path("/opt/homebrew/share/tessdata/eng.traineddata").read_bytes()).hexdigest()
    if pin != "7d4322bd2a7749724879683fc3912cb542f19906c83bcc1a52132556427170b2":
        raise SystemExit("English OCR language pin mismatch")
    run("python3", str(Path("engineering/security/attachment_fixtures.py").resolve()), cwd=tmp)
    os.environ["HERALD_INSPECTION_FIXTURES"] = tmp
    os.environ["HERALD_WRITE_SYNTHETIC"] = tmp
    tests("inspection", ["TestWordProfile"])
    del os.environ["HERALD_WRITE_SYNTHETIC"]
    if not all((Path(tmp) / name).stat().st_size for name in CASES):
        raise SystemExit("Empty fixture")
    checks = []
    for package, group in CHECKS.items():
        names = ["Test" + name for name in group.split()]
        children = ["TestPDFChannelDecisions/" + name for name in CHANNELS] if package == "inspection" else []
        if package == "inspection":
            children += ["TestPDFRendererReference/" + name for name in (
                "text.pdf", "raster.pdf", "mixed.pdf", "hidden.pdf", "ocr-policy.pdf",
                "last.pdf", "blank.pdf", "excess.pdf", "layer.pdf", "action.pdf")]
        tests(package, names, children)
        checks.extend(names + children)
    cases = {}
    events = tests("inspection", ["TestInspectionEngines"],
                   ["TestInspectionEngines/" + n for n in CASES], REPEATS)
    for name, state in CASES.items():
        samples = []
        for event in events:
            if event.get("Test") != "TestInspectionEngines/" + name:
                continue
            measurement = re.search(r"measurement (\w+) (\d+) (\d+)$", event.get("Output", ""))
            if measurement and measurement[1] == state:
                samples.append([int(measurement[2]), int(measurement[3])])
        if len(samples) != REPEATS or any(rss <= 0 for _, rss in samples if name != "action.pdf"):
            raise SystemExit(f"Missing measurements for {name}")
        times = sorted(t for t, _ in samples)
        cases[name] = dict(state=state, p50_us=times[math.ceil(.50*REPEATS)-1],
                           p95_us=times[math.ceil(.95*REPEATS)-1], peak_bytes=max(r for _, r in samples),
                           samples_us_bytes=samples)
    return dict(passed=checks, versions=versions, eng_sha256=pin, unique=len(cases),
                repetitions=REPEATS, cases=cases, language="English",
                methodology="Wall time including screening. Maximum per-child Darwin wait4 RSS in bytes. Zero for pre-worker rejection.")


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--unsupported", action="store_true")
    parser.add_argument("output", type=Path)
    args = parser.parse_args()
    os.environ["HERALD_DISABLE_APPLE_CONTACTS"] = "1"
    with tempfile.TemporaryDirectory() as tmp:
        os.environ["HERALD_LOG_DIR"] = tmp
        if args.unsupported:
            tests("inspection", ["TestUnavailableWorkers"])
            result = dict(passed=["TestUnavailableWorkers"], language="none",
                          methodology="Unsupported builds must refuse extraction and return no original media.")
        else:
            result = supported(tmp)
    result.update(commit=run("git", "rev-parse", "HEAD").strip(),
                  dirty=bool(run("git", "status", "--porcelain").strip()),
                  os=platform.system(), version=platform.mac_ver()[0] or platform.release(),
                  architecture=platform.machine(), cgo=run("go", "env", "CGO_ENABLED").strip())
    args.output.parent.mkdir(exist_ok=True, parents=True)
    args.output.write_text(json.dumps(result, indent=2) + "\n")
    print(f"Passed {len(result['passed'])} mandatory checks")


if __name__ == "__main__":
    main()
