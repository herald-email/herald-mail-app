"""Run with python3 scripts/test_verification_evidence.py. No network or real accounts."""
import hashlib
import io
import json
import os
import subprocess
import tarfile
import tempfile
import unittest
from unittest.mock import patch
from pathlib import Path

import verification_evidence as evidence


class EvidenceTest(unittest.TestCase):
    def setUp(self):
        self.events = [
            {"Action": "pass", "Package": evidence.PREFIX + package, "Test": name}
            for package, name in evidence.CHECKS
        ]

    def collect(self, events):
        return evidence.collect(json.dumps(event) for event in events)

    def test_full_set_omits_raw_output(self):
        self.assertEqual(len(self.events), 35)
        self.assertEqual(len(set(evidence.CHECKS)), 35)
        result = self.collect([{"Action": "output", "Output": "PRIVATE-CANARY"}] + self.events)
        self.assertEqual(len(result), 35)
        self.assertNotIn("PRIVATE-CANARY", json.dumps(result))

    def test_incomplete_or_ambiguous_run_is_rejected(self):
        first = self.events[0]
        for events in (
            self.events[1:],
            self.events + [first],
            [dict(first, Package=evidence.PREFIX + "wrong")] + self.events[1:],
            [dict(first, Action="fail")] + self.events[1:],
            [dict(first, Action="skip")] + self.events[1:],
            self.events + [dict(first, Action="skip", Test=first["Test"] + "/nested")],
            self.events + [{"Action": "fail", "Package": first["Package"]}],
        ):
            with self.assertRaises(ValueError):
                self.collect(events)

    def test_ci_rejects_unexpected_checkout(self):
        with patch.dict(os.environ, GITHUB_SHA="a" * 40), patch.object(
            evidence, "command", return_value="b" * 40
        ):
            with self.assertRaises(ValueError):
                evidence.metadata()

    def test_release_requires_matching_clean_build_metadata(self):
        info = {"commit": "a" * 40, "go_version": "go1.26.12", "target": "darwin/arm64"}
        settings = {"vcs.revision": info["commit"], "vcs.modified": "false", "GOOS": "darwin",
                    "GOARCH": "arm64", "CGO_ENABLED": "1", "-ldflags": "PRIVATE-CANARY"}
        def metadata(**changes):
            return json.dumps({
                "Path": "github.com/herald-email/herald-mail-app/cmd/herald",
                "GoVersion": info["go_version"],
                "Settings": [{"Key": key, "Value": val} for key, val in {**settings, **changes}.items()],
            })

        for change in ({"vcs.revision": "b" * 40}, {"vcs.modified": "true"},
                       {"GOARCH": "amd64"}, {"GOOS": "linux"}, {"CGO_ENABLED": "0"}):
            with patch.object(evidence, "command", return_value=metadata(**change)):
                with self.assertRaises(ValueError):
                    evidence.check_binary("testfile", "herald", info)
        with patch.object(evidence, "command", return_value=metadata()):
            evidence.check_binary("testfile", "herald", info)
            with self.assertRaises(ValueError):
                evidence.check_binary("testfile", "herald-mcp-server", info)
            with self.assertRaises(ValueError):
                evidence.check_binary("testfile", "herald", dict(info, go_version="go1.26.11"))

    @patch.object(evidence, "check_binary")
    def test_release_tar_command_excludes_macos_metadata(self, check):
        with tempfile.TemporaryDirectory() as directory:
            stage = Path(directory) / "herald-v1-darwin-arm64"
            stage.mkdir()
            for name in evidence.BINARIES:
                (stage / name).write_text("PRIVATE-CANARY")
            path = stage.with_suffix(".tar.gz")
            subprocess.run(
                ["tar", "-czf", str(path), "-C", directory, stage.name],
                env=dict(os.environ, COPYFILE_DISABLE="1"), check=True,
            )
            result = evidence.release_hashes(path, {})
            self.assertEqual(check.call_count, 3)
            self.assertNotIn("PRIVATE-CANARY", json.dumps(result))
            self.assertEqual(set(result["binary_sha256"]), set(evidence.BINARIES))

    @patch.object(evidence, "check_binary")
    def test_release_hashes_are_for_packaged_bytes(self, check):
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / "herald-v1.2.3-linux-arm64.tar.gz"
            for names in (evidence.BINARIES[:-1], evidence.BINARIES):
                with tarfile.open(path, "w:gz") as archive:
                    for name in names:
                        data = name.encode()
                        info = tarfile.TarInfo("herald-v1.2.3-linux-arm64/" + name)
                        info.size = len(data)
                        archive.addfile(info, io.BytesIO(data))
                if len(names) == 2:
                    with self.assertRaises(ValueError):
                        evidence.release_hashes(path, {})
                    continue
                result = evidence.release_hashes(path, {})
                self.assertEqual(result["archive_sha256"], hashlib.sha256(path.read_bytes()).hexdigest())
                self.assertEqual(result["binary_sha256"], {
                    name: hashlib.sha256(name.encode()).hexdigest() for name in names
                })


if __name__ == "__main__":
    unittest.main()
