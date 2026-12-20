"""Verify the contents of a Linux and macOS pair of security-tests ZIPs offline."""
from datetime import datetime
import hashlib
import io
import json
from pathlib import Path
import re
import stat
import sys
import zipfile
import zlib

from verification_evidence import CHECKS


REPORT = re.compile(r"reports/google-verification-[0-9]{8}T[0-9]{6}Z-[a-zA-Z0-9]{6}\.json")
EXPECTED = {f"{package}.{name}": "pass" for package, name in CHECKS}
FLAGS = ("working_tree_clean", "synthetic", "storage_preflight_override")
FIELDS = {"commit", "target", "go_version", "utc", "checks", *FLAGS}


def unique_object(pairs):
    obj = dict(pairs)
    if len(obj) != len(pairs):
        raise ValueError("Duplicate JSON key")
    return obj


def read_record(data):
    # Both CI files are tiny. Never extract the ZIP or accept an extra payload.
    with zipfile.ZipFile(io.BytesIO(data)) as archive:
        entries = archive.infolist()
        names = [entry.filename for entry in entries]
        reports = [name for name in names if REPORT.fullmatch(name)]
        if len(entries) != 2 or len(reports) != 1 or "verification.txt" not in names:
            raise ValueError("Unexpected CI archive contents")
        for entry in entries:
            if (entry.orig_filename != entry.filename or entry.file_size > 16384
                    or stat.S_IFMT(entry.external_attr >> 16) not in (0, stat.S_IFREG)
                    or entry.compress_type not in (zipfile.ZIP_STORED, zipfile.ZIP_DEFLATED)
                    or entry.flag_bits & 1):
                raise ValueError("Invalid CI archive member")
        report = json.loads(archive.read(reports[0]).decode("utf-8"), object_pairs_hook=unique_object)
        return report, archive.read("verification.txt")


def verify_archive(path, commit, system):
    with path.open("rb") as source:
        data = source.read(65537)
    if len(data) > 65536:
        raise ValueError("Oversized CI archive")
    record, marker = read_record(data)
    if (not isinstance(record, dict) or record.keys() != FIELDS or record["commit"] != commit
            or any(record[flag] is not True for flag in FLAGS) or record["checks"] != EXPECTED):
        raise ValueError("Incomplete or inconsistent synthetic checks")
    datetime.strptime(record["utc"], "%Y-%m-%dT%H:%M:%SZ")
    target, version = record["target"], record["go_version"]
    if target not in (f"{system}/amd64", f"{system}/arm64") or not re.fullmatch(r"go1\.26\.[0-9]+", version):
        raise ValueError("Unexpected CI runner or toolchain")
    expected = (f"Commit {commit}\ngo version {version} {target}\n"
                "go test -race ./... and FTS5 storage tests passed\n")
    if marker != expected.encode("ascii"):
        raise ValueError("CI success marker does not match the record")
    return target, version, hashlib.sha256(data).hexdigest()


def verify(commit, linux, macos):
    if not re.fullmatch("[0-9a-f]{40}", commit):
        raise ValueError("Expected the full commit ID")
    ubuntu, version, linux_digest = verify_archive(linux, commit, "linux")
    darwin, mac_version, mac_digest = verify_archive(macos, commit, "darwin")
    if version != mac_version:
        raise ValueError("CI toolchains differ")
    return {
        "commit": commit, "go_version": version, "checks_per_target": len(EXPECTED),
        "working_tree_clean": True, "synthetic": True, "storage_preflight_override": True,
        "race_and_fts5_markers": True,
        "artifact_sha256": {ubuntu: linux_digest, darwin: mac_digest},
    }


if __name__ == "__main__":
    if len(sys.argv) != 4:
        sys.exit("Usage: python3 scripts/verify_ci_evidence.py COMMIT LINUX.zip MACOS.zip")
    try:
        result = verify(sys.argv[1], Path(sys.argv[2]), Path(sys.argv[3]))
    except (OSError, ValueError, TypeError, RuntimeError, zipfile.BadZipFile, zlib.error, EOFError):
        # Exceptions and member names may contain paths, response data or credentials.
        sys.exit("Invalid CI evidence. Check the commit, original ZIPs, runner order and test results.")
    print(json.dumps(result, indent=2))
