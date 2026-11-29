/**
 * fixture.ts — synthetic candidates for `npm run dev` previews (no backend).
 *
 * Values mirror a real scan of a sample machine so the UI is exercised against
 * realistic shapes. The Wails build replaces this with live backend data; this
 * file is NEVER used in production builds.
 */
import type { Candidate } from "@/types";

const c = (
  agent: string,
  color: string,
  kind: Candidate["kind"],
  path: string,
  display: string,
  risk: Candidate["risk"],
  size: number,
  files: number,
  ageBucket: Candidate["ageBucket"],
  locked = false,
  lockReason = "",
): Candidate => ({
  key: { agentId: agent.toLowerCase(), componentId: kind, targetId: path },
  agentName: agent,
  agentColor: color,
  kind,
  componentId: kind,
  targetId: path,
  resolvedPath: display,
  displayPath: display,
  risk,
  size,
  files,
  modTime: new Date(Date.now() - 7 * 864e5).toISOString(),
  ageBucket,
  selected: risk === "safe" && !locked,
  locked,
  lockReason,
  description: "",
  runSafe: kind === "temp",
});

export const FIXTURE_CANDIDATES: Candidate[] = [
  c("Codex", "#10a37f", "temp", "computer-use", "~/.codex/computer-use/", "safe", 65 * 1024 * 1024, 174, "week"),
  c("Cursor", "#4b8bbe", "temp", "cus", "~/.cursor/computer-use-sidecar/", "safe", 6 * 1024 * 1024, 7, "week"),
  c("OpenCode", "#e8954a", "other", "whole", "~/.config/opencode/", "safe", 128 * 1024 * 1024, 1204, "older"),
  c("Claude Code", "#d97757", "mcp", "npx", "~/.npm/_npx/", "safe", 412 * 1024 * 1024, 8921, "week"),
  c("Claude Code", "#d97757", "session", "projects", "~/.claude/projects/", "sensitive", 96 * 1024 * 1024, 14, "month"),
  c("Codex", "#10a37f", "session", "sessions", "~/.codex/sessions/", "sensitive", 2 * 1024 * 1024, 1, "today"),
  c("Gemini CLI", "#4285f4", "skill", "skills", "~/.gemini/skills/ <cache>", "regret", 8 * 1024 * 1024, 96, "week"),
  c("Codex", "#10a37f", "config", "auth", "~/.codex/auth.json", "protected", 200, 1, "today", true, "受保护文件名：auth.json"),
  c("Claude Code", "#d97757", "credential", "cred", "~/.claude/.credentials.json", "protected", 137, 1, "today", true, "受保护文件名：.credentials.json"),
  c("Codex", "#10a37f", "other", "runtimes", "~/.cache/codex-runtimes/", "unknown", 1.2 * 1024 * 1024 * 1024, 340, "older", true, "未识别，仅统计不清理"),
];
