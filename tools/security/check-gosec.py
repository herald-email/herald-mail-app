"""Compare private gosec JSON locally, exposing only counts and rule IDs."""
from collections import Counter
import hashlib
import json
import pathlib
import sys

root = pathlib.Path.cwd()
scan = json.loads(pathlib.Path(sys.argv[1]).read_text())
if scan.get("Golang errors") or not scan.get("Stats", {}).get("files"):
    sys.exit("gosec could not load all requested packages")
actual = Counter()
for item in scan["Issues"] or ():
    resolved = pathlib.Path(item["file"]).resolve()
    # CGO builds can attribute findings to generated files in the Go cache.
    if not resolved.is_relative_to(root):
        continue
    file = resolved.relative_to(root)
    # Ignore renumbering, but do not let a resolved alert mask one at a new site.
    snippet = "\n".join(line.partition(":")[2].strip() for line in item["code"].splitlines())
    digest = hashlib.sha256(f"{file}\n{snippet}".encode()).hexdigest()
    actual[item["rule_id"] + ":" + item["severity"] + ":" + digest] += 1
baseline = root / "engineering/security/gosec-baseline.json"
if "--propose" in sys.argv:
    print(json.dumps(actual, indent=2, sort_keys=True))
    sys.exit()
previous = Counter(json.loads(baseline.read_text()))
new = actual - previous
print(f"gosec flagged {actual.total()} locations, {new.total()} outside baseline")
if new:
    sys.exit("Review unrecognized alerts privately for rules " +
             ", ".join(sorted({item.split(":")[0] for item in new})))
