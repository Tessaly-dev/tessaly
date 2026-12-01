// SPDX-License-Identifier: Apache-2.0
import { chmodSync, mkdtempSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import path from "node:path";

// A fake "claude" that acts like Claude Code with hooks: it reads the
// command from the --settings file Tessaly passes, and runs it with the
// JSON Claude Code sends after a tool call and at the end of a turn,
// with a transcript that records the turn's token usage.
const script = `#!/bin/sh
settings="$2"
hook=$(sed -n 's/.*"command": "\\(.*\\)".*/\\1/p' "$settings" | head -n 1)
printf '{"hook_event_name":"PostToolUse","tool_name":"Bash","tool_input":{"command":"go test ./..."},"cwd":"%s"}' "$PWD" | sh -c "$hook"
printf '{"hook_event_name":"PostToolUse","tool_name":"Edit","tool_input":{"file_path":"%s/login.go"},"cwd":"%s"}' "$PWD" "$PWD" | sh -c "$hook"
transcript="$(mktemp -d)/session.jsonl"
printf '{"type":"user","message":{"content":"fix it"}}\n{"type":"assistant","message":{"id":"m1","model":"claude-x","usage":{"input_tokens":1200,"output_tokens":300,"cache_read_input_tokens":11000}}}\n' > "$transcript"
printf '{"hook_event_name":"Stop","transcript_path":"%s"}' "$transcript" | sh -c "$hook"
echo "task: $3"
exec cat
`;

// fakeClaudeBin writes the fake "claude" to a new folder and returns the
// folder, to put first on PATH.
export function fakeClaudeBin(): string {
  const bin = mkdtempSync(path.join(tmpdir(), "tess-e2e-bin-"));
  writeFileSync(path.join(bin, "claude"), script);
  chmodSync(path.join(bin, "claude"), 0o755);
  return bin;
}
