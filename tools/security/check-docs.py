"""Check the user-facing security contract without accessing private profiles."""
import pathlib
import sys

required = {
    "README.md": ["mcp_approval_command", "HERALD_TOKEN_STORE_KEY", "Unix socket"],
    "docs/src/content/docs/features/attachments.md": ["ctrl+a", "local image", "reopening the draft"],
    "docs/src/content/docs/features/memories.md": ["vault", "linked note", "write time"],
    "docs/src/content/docs/features/settings.md": ["credential store", "MCP permissions"],
    "docs/src/content/docs/features/ai.md": ["cloud model", "background processing"],
    "docs/src/content/docs/first-run-wizard.md": ["credential store", "background", "MCP", "migration"],
    "docs/src/content/docs/custom-imap.md": ["bridge-trust -cert", "bridge-trust -check", "-replace", "bridge_certificate", "private key"],
    "docs/src/content/docs/provider-setup.md": ["credential store", "password.command"],
    "docs/src/content/docs/getting-started.md": ["credential store", "storage-check"],
    "docs/src/content/docs/security-privacy.md": [
        "storage-check", "HERALD_DISABLE_APPLE_CONTACTS",
        "HERALD_TOKEN_STORE_KEY", "password.command", "mcp_approval_command",
        "HERALD_ALLOW_UNVERIFIED_STORAGE", "Settings", "background", "revok", "disconnect"
    ],
    "docs/src/content/docs/advanced/mcp.md": ["mcp_approval_command", "Unix socket", "read"],
    "docs/src/content/docs/advanced/ssh-mode.md": ["-daemon auto"],
    "docs/src/content/docs/advanced/daemon.md": ["daemon.tcp", "Unix socket", "bearer", "unsafe PID file"],
    "docs/src/content/docs/reference/config.md": ["service_ref", "daemon.tcp", "mcp_approval_command", "herald migrate --check", "herald migrate --dry-run", "herald migrate --rollback", ".migration/"],
    "engineering/security/GOOGLE_DATA_CONTROLS.md": ["mcp_approval_command", "service_ref", "background"],
}
errors = []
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
if errors:
    sys.exit("\n".join(errors))
print("Security documentation checks passed")
