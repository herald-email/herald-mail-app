"""Check the user-facing security contract without accessing private profiles."""
import argparse
from html.parser import HTMLParser
import http.client
import pathlib
import sys

sharing_prompts = [
    "Allow AI data sharing?",
    "Allow background AI processing?",
    "Allow MCP clients to read all accounts?",
    "Also allow MCP actions?",
]

required = {
    "README.md": ["mcp_approval_command", "HERALD_TOKEN_STORE_KEY", "Unix socket"],
    "docs/src/content/docs/features/attachments.md": ["ctrl+a", "local image", "reopening the draft"],
    "docs/src/content/docs/features/memories.md": ["vault", "linked note", "write time"],
    "docs/src/content/docs/features/settings.md": [
        "credential store", "MCP permissions", "/security-privacy/#manage-sharing", "/advanced/account-disconnect/"
    ],
    "docs/src/content/docs/features/ai.md": ["cloud model", "background processing"],
    "docs/src/content/docs/first-run-wizard.md": [
        "credential store", "background", "MCP", "migration", "HERALD_DISABLE_APPLE_CONTACTS",
        "/security-privacy/#manage-sharing"
    ],
    "docs/src/content/docs/gmail-setup.md": ["credential store", "/advanced/account-disconnect/"],
    "docs/src/content/docs/using-herald/contacts.md": ["HERALD_DISABLE_APPLE_CONTACTS", "cached"],
    "docs/src/content/docs/custom-imap.md": ["bridge-trust -cert", "bridge-trust -check", "-replace", "bridge_certificate", "private key"],
    "docs/src/content/docs/provider-setup.md": ["credential store", "password.command"],
    "docs/src/content/docs/getting-started.md": ["credential store", "storage-check"],
    "docs/src/content/docs/security-privacy.md": [
        "storage-check", "HERALD_DISABLE_APPLE_CONTACTS",
        "HERALD_TOKEN_STORE_KEY", "password.command", "mcp_approval_command",
        "HERALD_ALLOW_UNVERIFIED_STORAGE", "Settings", "background", "revok", "disconnect",
        "## Manage sharing", *sharing_prompts, "retained history", "webhooks", "/uninstall/"
    ],
    "docs/src/content/docs/advanced/account-disconnect.md": [
        "pending_google_cleanup", "pending_service_cleanup", "final mail account",
        "shared", "HERALD_DISABLE_APPLE_CONTACTS", ".migration/", "/uninstall/"
    ],
    "docs/src/content/docs/uninstall.md": [
        "/advanced/account-disconnect/", "cache.database_path", ".migration/", ".tokens/",
        "credential store", "backups", "MCP"
    ],
    "docs/src/content/docs/advanced/mcp.md": ["mcp_approval_command", "Unix socket", "read", "/security-privacy/#manage-sharing"],
    "docs/src/content/docs/advanced/ssh-mode.md": ["-daemon auto"],
    "docs/src/content/docs/advanced/daemon.md": ["daemon.tcp", "Unix socket", "bearer", "unsafe PID file", "nonzero"],
    "docs/src/content/docs/reference/config.md": ["service_ref", "daemon.tcp", "mcp_approval_command", "herald migrate --check", "herald migrate --dry-run", "herald migrate --rollback", ".migration/"],
    "engineering/security/GOOGLE_DATA_CONTROLS.md": ["mcp_approval_command", "service_ref", "background"],
}


class MainText(HTMLParser):
    """Ignore scripts and site navigation, and compare visible guide text."""

    def __init__(self):
        super().__init__()
        self.inside = False
        self.ignored = 0
        self.parts = []

    def handle_starttag(self, tag, attrs):
        if tag == "main":
            self.inside = True
        if tag in ("script", "style", "nav", "svg", "header", "footer"):
            self.ignored += 1

    def handle_endtag(self, tag):
        if tag == "main":
            self.inside = False
        if tag in ("script", "style", "nav", "svg", "header", "footer"):
            self.ignored -= 1

    def handle_data(self, data):
        if self.inside and not self.ignored:
            self.parts.append(data)


def page_text(html):
    page = MainText()
    page.feed(html.decode("utf-8"))
    page.close()
    body = " ".join(" ".join(page.parts).split())
    if not body:
        raise ValueError("No main text")
    return body


def public_text(host, path):
    # Fixed public hosts, no redirects or cookies, no response bodies in logs.
    conn = http.client.HTTPSConnection(host, timeout=10)
    try:
        conn.request("GET", path)
        response = conn.getresponse()
        if response.status != 200 or response.headers.get_content_type() != "text/html":
            raise ValueError("Expected HTML page")
        limit = 2_000_000
        html = response.read(limit + 1)
        if len(html) > limit:
            raise ValueError("Oversize page")
        return page_text(html)
    finally:
        conn.close()


def check_published():
    source = pathlib.Path("docs/src/content/docs")
    for file in required:
        if source not in pathlib.Path(file).parents:
            continue
        slug = pathlib.Path(file).relative_to(source).with_suffix("")
        built = pathlib.Path("docs/dist/client") / slug / "index.html"
        if not built.is_file() or built.stat().st_mtime_ns < pathlib.Path(file).stat().st_mtime_ns:
            yield f"{slug}: rebuild the docs before comparing"
            continue
        try:
            if page_text(built.read_bytes()) != public_text("docs.herald-mail.app", f"/{slug.as_posix()}/"):
                yield f"{slug}: published text differs from the local build"
        except (OSError, ValueError, http.client.HTTPException):
            yield f"{slug}: could not verify page"

    # The website lives in a separate repository. This checks disclosures
    # only. Review the policy and actual release behavior together.
    markers = ("HERALD_TOKEN_STORE_KEY", "HERALD_DISABLE_APPLE_CONTACTS", "credential store",
               "migration", "Settings → AI", "background", "MCP", "Settings → Accounts")
    try:
        notice = public_text("herald-mail.app", "/privacy/").casefold()
        if any(word.casefold() not in notice for word in markers):
            yield "privacy: missing public disclosure markers"
    except (OSError, ValueError, http.client.HTTPException):
        yield "privacy: could not verify page"


parser = argparse.ArgumentParser(description=__doc__)
parser.add_argument("--published", action="store_true", help=(
    "After building docs, compare public guides with docs/dist/client and check privacy policy markers."
))
args = parser.parse_args()
errors = []
settings = pathlib.Path("internal/app/settings.go").read_text()
for prompt in sharing_prompts:
    if prompt not in settings:
        errors.append(f"Review the sharing guide against the current Settings prompt: {prompt}")
for file, words in required.items():
    body = pathlib.Path(file).read_text()
    for word in words:
        if word.lower() not in body.lower():
            errors.append(f"{file} missing {word}")
    for stale in ("Token data is written to config", "Ollama keeps requests local",
                  "writes them to the selected YAML", "Provider credentials live in the Herald config file",
                  "for credentials stored in YAML", "-daemon http://", "unused secure-store records are not automatically deleted",
                  "The default bind address is", "defaulting to `127.0.0.1:7272`"):
        if stale in body:
            errors.append(f"{file} contains an obsolete migration instruction")
if args.published and not errors:
    errors.extend(check_published())
if errors:
    sys.exit("\n".join(errors))
print("Security documentation checks passed")
