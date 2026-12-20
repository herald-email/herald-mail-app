#!/usr/bin/env python3
"""Example approval helper for a trusted, interactive terminal on macOS/Linux."""
import json
import sys

def main():
    request = json.load(sys.stdin)
    if not isinstance(request, dict) or not request.get("tool"):
        return 1
    with open("/dev/tty", "w", encoding="utf-8") as out:
        print("Review one Herald MCP action", file=out)
        # Escape untrusted Unicode and terminal control characters.
        print(json.dumps(request, ensure_ascii=True, indent=2), file=out)
        print("Type APPROVE to allow this action once > ", file=out, end="", flush=True)
    with open("/dev/tty", encoding="utf-8") as inp:
        return 0 if inp.readline().strip() == "APPROVE" else 1

if __name__ == "__main__":
    try:
        sys.exit(main())
    except (OSError, ValueError, KeyboardInterrupt):
        sys.exit(1)
