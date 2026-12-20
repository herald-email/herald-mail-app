"""Offline tests for the two security regression artifacts."""
import hashlib
import json
from pathlib import Path
import stat
import subprocess
import sys
import tempfile
import unittest
import zipfile

from verification_evidence import CHECKS


COMMIT = "a" * 40
REPORT = "reports/google-verification-20261220T000000Z-a1b2C3.json"
CANARY = "PRIVATE-CANARY"


def fixture(target="linux/amd64", commit=COMMIT, version="go1.26.12"):
    record = {
        "commit": commit, "target": target, "go_version": version, "utc": "2026-12-20T00:00:01Z",
        "working_tree_clean": True, "synthetic": True, "storage_preflight_override": True,
        "checks": {f"{package}.{name}": "pass" for package, name in CHECKS},
    }
    marker = (f"Commit {commit}\ngo version {version} {target}\n"
              "go test -race ./... and FTS5 storage tests passed\n")
    return record, marker


def write_zip(path, record, marker, name=REPORT, extra=False):
    with zipfile.ZipFile(path, "w", compression=zipfile.ZIP_DEFLATED) as archive:
        if marker is not None:
            archive.writestr("verification.txt", marker)
        archive.writestr(name, json.dumps(record) if isinstance(record, dict) else record)
        if extra:
            archive.writestr(CANARY, "unexpected")


class VerifyCI(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.linux = Path(tmp.name) / f"{CANARY}.zip"
        self.mac = Path(tmp.name) / "mac.zip"
        write_zip(self.linux, *fixture())
        write_zip(self.mac, *fixture("darwin/arm64"))

    def run_cli(self, commit=COMMIT):
        script = Path(__file__).with_name("verify_ci_evidence.py")
        out = subprocess.run(
            [sys.executable, "-B", script, commit, self.linux, self.mac],
            capture_output=True, text=True, timeout=10,
        )
        self.assertNotIn(CANARY, out.stdout + out.stderr)
        self.assertNotIn("Traceback", out.stderr)
        return out

    def reject(self, commit=COMMIT):
        out = self.run_cli(commit)
        self.assertEqual(out.returncode, 1)
        self.assertEqual(out.stdout, "")
        self.assertTrue(out.stderr)

    def test_matching_pair(self):
        out = self.run_cli()
        self.assertEqual(out.returncode, 0, out.stderr)
        summary = json.loads(out.stdout)
        self.assertEqual(summary["commit"], COMMIT)
        self.assertEqual(summary["go_version"], "go1.26.12")
        self.assertEqual(summary["checks_per_target"], 35)
        self.assertIs(summary["synthetic"], True)
        self.assertIs(summary["storage_preflight_override"], True)
        for target, path in (("linux/amd64", self.linux), ("darwin/arm64", self.mac)):
            self.assertEqual(summary["artifact_sha256"][target], hashlib.sha256(path.read_bytes()).hexdigest())

    def test_mixed_commits_targets_and_toolchains(self):
        self.reject(COMMIT[:8])
        self.reject("b" * 40)
        for args in ({"target": "darwin/arm64"}, {"version": "go1.26.11"}, {"commit": "b" * 40}):
            write_zip(self.linux, *fixture(**args))
            self.reject()

    def test_dirty_partial_or_ambiguous_record(self):
        record, marker = fixture()
        checks = record["checks"].copy()
        first = next(iter(checks))
        del checks[first]
        for change in (
            {"working_tree_clean": False}, {"synthetic": 1}, {"storage_preflight_override": False},
            {"utc": "2026-02-31T00:00:00Z"}, {"extra": CANARY}, {"checks": checks},
            {"checks": {**checks, CANARY: "pass"}}, {"checks": {**checks, first: "skip"}},
        ):
            write_zip(self.linux, {**record, **change}, marker)
            self.reject()
        duplicate = json.dumps(record).replace('"checks": {', f'"checks": {{"{first}": "fail", ')
        write_zip(self.linux, duplicate, marker)
        self.reject()

    def test_missing_or_inconsistent_marker(self):
        record, marker = fixture()
        for bad in (None, marker.replace(COMMIT, "c" * 40), marker.replace("linux", "darwin"),
                    marker.replace("passed", "failed"), marker + CANARY):
            write_zip(self.linux, record, bad)
            self.reject()

    def test_reject_unexpected_members_and_corruption(self):
        link = zipfile.ZipInfo(REPORT)
        link.external_attr = (stat.S_IFLNK | 0o777) << 16
        for kwargs in ({"extra": True}, {"name": "../" + REPORT}, {"name": link}):
            write_zip(self.linux, *fixture(), **kwargs)
            self.reject()
        self.linux.write_bytes(b"broken")
        self.reject()
        record, marker = fixture()
        write_zip(self.linux, json.dumps(record) + " " * 65536, marker)
        self.reject()


if __name__ == "__main__":
    unittest.main()
