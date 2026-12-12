#!/usr/bin/env python3
"""PreToolUse guard for file edits (ADR 0003).

Runs before every Edit / Write / NotebookEdit call, in the main session and in subagents.

1. Protected files: nobody edits them through these tools (secrets, encrypted levels, the
   guardrails themselves).
2. Per-agent allowlists: a subagent listed in ALLOWED may edit only matching paths.
   Read-only agents get an empty list.

Exit code 0 allows the call; exit code 2 blocks it, and stderr is shown to the agent as the
reason. The hook receives JSON on stdin; `agent_type` is present when a subagent makes the call.

Known limit: this guards the editing tools only. An agent with Bash can still write files
through the shell. The slice steps catch that with a `git status` check after each agent runs
(ADR 0003).
"""

import fnmatch
import json
import os
import sys
from pathlib import PurePosixPath

# fnmatch's "*" also matches "/", so "*_test.go" matches at any depth.
PROTECTED = [
    "*.enc.yaml",
    ".sops.yaml",
    ".env",
    ".env.*",
    "*/.env",
    "*/.env.*",
    ".kamal/secrets*",
    "*.agekey",
    "*age-key*",
    ".claude/settings.json",
    ".claude/settings.local.json",
    ".claude/hooks/*",
    ".claude/agents/*",
]

# Files matching PROTECTED that are nevertheless safe to edit.
PROTECTED_EXCEPTIONS = [
    ".env.example",
    "*/.env.example",
]

ALLOWED = {
    "test-writer": [
        "*_test.go",
        "*/testdata/*",
        "testdata/*",
        "web/*.test.ts",
        "web/*.test.tsx",
        "web/e2e/*",
    ],
    "doc-keeper": [
        "docs/pr-log.md",
        "docs/decisions-log.md",
    ],
    "sim-auditor": [],
    "balance-analyst": [],
}


def matches(path: str, patterns: list[str]) -> bool:
    """Case-insensitive glob match, so `.ENV` can't slip past `.env`."""
    folded = path.casefold()
    return any(fnmatch.fnmatchcase(folded, p.casefold()) for p in patterns)


def _relative(abs_path: str, root: str) -> str | None:
    if abs_path != root and not abs_path.startswith(root + os.sep):
        return None
    return PurePosixPath(os.path.relpath(abs_path, root).replace(os.sep, "/")).as_posix()


def project_paths(file_path: str, project_dir: str) -> tuple[str | None, str | None]:
    """The file's repo-relative path as written and as resolved through symlinks; None
    where it lies outside the project. Both are checked: a protected name must stay
    protected when it is a symlink (`.env -> ~/secrets`), and a harmless name must not
    reach a protected target (`x_test.go -> .kamal/secrets`)."""
    root = os.path.realpath(project_dir)
    if not os.path.isabs(file_path):
        literal = os.path.normpath(os.path.join(root, file_path))
    else:
        # An absolute path may spell the project root through a symlink: map it onto root.
        literal_root = os.path.normpath(project_dir)
        normalized = os.path.normpath(file_path)
        if normalized == literal_root or normalized.startswith(literal_root + os.sep):
            literal = os.path.join(root, os.path.relpath(normalized, literal_root))
        else:
            literal = normalized
    resolved = os.path.realpath(literal)
    return _relative(literal, root), _relative(resolved, root)


def decide(event: object, project_dir: str) -> str | None:
    """Return a block reason, or None to allow. Malformed input is blocked."""
    if not project_dir:
        return "guard_edits: CLAUDE_PROJECT_DIR is not set; blocking to be safe."
    if not isinstance(event, dict):
        return "guard_edits: hook input is not a JSON object; blocking to be safe."
    tool_input = event.get("tool_input") or {}
    if not isinstance(tool_input, dict):
        return "guard_edits: tool_input is not an object; blocking to be safe."
    file_path = tool_input.get("file_path") or tool_input.get("notebook_path")
    if not file_path:
        return None
    if not isinstance(file_path, str):
        return "guard_edits: file path is not a string; blocking to be safe."

    agent = event.get("agent_type")
    if agent is not None and not isinstance(agent, str):
        return "guard_edits: agent_type is not a string; blocking to be safe."
    literal, resolved = project_paths(file_path, project_dir)

    for rel in (literal, resolved):
        if rel is not None and matches(rel, PROTECTED) and not matches(rel, PROTECTED_EXCEPTIONS):
            return (
                f"{rel} is protected (secrets, encrypted levels or agent guardrails). "
                "Only the owner edits it, by hand."
            )

    if agent and (literal is None or resolved is None):
        return f"{agent} may only edit files inside the project; {file_path} leads outside it."

    if agent in ALLOWED:
        allowed = ALLOWED[agent]
        if not allowed:
            return f"{agent} is read-only and cannot edit {literal}. Report the change instead."
        for rel in (literal, resolved):
            if not matches(rel, allowed):
                return (
                    f"{agent} may edit only {', '.join(allowed)}; {rel} is outside that. "
                    "Put the needed change in your report instead."
                )

    return None


def main() -> int:
    # Fail closed: Claude Code treats any exit code other than 2 as a non-blocking error.
    try:
        event = json.load(sys.stdin)
        # Only the project dir Claude Code sets; cwd may be a subfolder, which would make
        # protected root files look "outside the project".
        reason = decide(event, os.environ.get("CLAUDE_PROJECT_DIR", ""))
    except Exception as err:  # noqa: BLE001 - any failure must block, never allow
        print(f"guard_edits: {type(err).__name__}: {err}; blocking to be safe.", file=sys.stderr)
        return 2
    if reason:
        print(reason, file=sys.stderr)
        return 2
    return 0


if __name__ == "__main__":
    sys.exit(main())
