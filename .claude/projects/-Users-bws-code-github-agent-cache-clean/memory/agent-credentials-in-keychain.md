---
name: agent-credentials-in-keychain
description: Claude Code and Codex store credentials in macOS Keychain, not just files — a file-only scanner misses them
metadata:
  type: project
---

Per official docs (verified 2026-11-29): on macOS, **Claude Code stores credentials in the macOS Keychain** (`.credentials.json` is only the Linux/Windows fallback), and **Codex** can store them in Keychain via `cli_auth_credentials_store: keyring`.

**Why this matters architecturally:** a file-only scanner will conclude "no credential file present" and may allow cleaning a directory that actually holds live credentials in the keychain. The SenseScrub registry must mark Keychain-backed credential entries as `RiskProtected` on macOS even when no file exists on disk.

Related native-command rule: uv docs say "never safe to modify the cache directly" (use `uv cache clean`/`prune`); npm recommends `npm cache clean`. For such caches the tool should prefer invoking the native command over hand-deleting files — same pattern as the `thread_history_*.sqlite` → native `codex delete` degradation. Plan this as the "native-command-first" rule for M1.

**How to apply:** when building the registry/detector, add Keychain-aware credential entries for claude/codex/gemini/copilot on darwin; and implement a native-command-preferred path for npm/uv caches.
