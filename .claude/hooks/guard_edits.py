#!/usr/bin/env python3
"""PreToolUse guard for file edits (ADR 0003).

Runs before every Edit / Write / NotebookEdit call, in the main session and in subagents.

1. Protected files: nobody edits them through these tools (secrets, encrypted levels, the
   guardrails themselves).
2. Per-agent allowlists: a subagent listed in ALLOWED may edit only matching paths.
   Read-only agents get an empty list.

Exit code 0 allows the call; exit code 2 blocks it, and stderr is shown to the agent as the
reason. The hook receives JSON on stdin; `agent_type` is present when a subagent makes the call.

Threat model: a seatbelt against *accidental* edits by agents and the main session, not a
security boundary against a hostile process. Every reasonable reading of a path is checked
(see project_paths), and any doubt blocks.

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


def _relative(abs_path: str, roots: list[str]) -> str | None:
    """Repo-relative POSIX path under any spelling of the project root, or None outside.
    Containment is exact (case-sensitive): on Linux, `Ship-It/` is a different folder."""
    for root in roots:
        if abs_path == root:
            return "."
        if abs_path.startswith(root + os.sep):
            return PurePosixPath(os.path.relpath(abs_path, root).replace(os.sep, "/")).as_posix()
    return None


def _named(path: str) -> str:
    """The folder resolved through symlinks, the last name kept as written."""
    folder, name = os.path.split(path)
    return os.path.join(os.path.realpath(folder), name)


def _under_root_ignoring_case(file_path: str, project_dir: str) -> bool:
    roots = {os.path.normpath(os.path.abspath(project_dir)), os.path.realpath(project_dir)}
    candidates = {os.path.normpath(file_path), os.path.realpath(file_path)}
    for c in candidates:
        for r in roots:
            c_f, r_f = c.casefold(), r.casefold()
            if c_f == r_f or c_f.startswith(r_f + os.sep):
                return True
    return False


def project_paths(file_path: str, project_dir: str) -> list[str | None]:
    """Every reasonable reading of the path, each repo-relative or None outside the project.

    - lexical: `..` collapsed as text, as Claude Code's tools resolve paths;
    - target: fully resolved by the kernel, so a harmless name can't reach a protected file
      (`x_test.go -> .kamal/secrets`);
    - named (both ways): the folder resolved, the file's own name kept, so a protected name
      stays protected when it is itself a symlink (`.env -> ~/secrets`), however the folder is
      spelled (aliases, `link/..`, trailing `/` or `/.`).
    """
    root = os.path.realpath(project_dir)
    # The project as Claude Code spells it, and as the kernel resolves it (they differ when
    # the path contains a symlink, e.g. macOS /tmp -> /private/tmp).
    roots = list(dict.fromkeys([os.path.normpath(os.path.abspath(project_dir)), root]))
    raw = file_path if os.path.isabs(file_path) else os.path.join(root, file_path)
    lexical = os.path.normpath(raw)
    stripped = raw
    while stripped.endswith((os.sep, os.sep + ".")) and len(stripped) > 1:
        stripped = stripped[:-1] if stripped.endswith(os.sep) else stripped[:-2]
    views = [lexical, os.path.realpath(raw), _named(lexical), _named(stripped)]
    return [_relative(v, roots) for v in views]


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
    views = project_paths(file_path, project_dir)
    inside = [v for v in views if v is not None]

    if not inside and _under_root_ignoring_case(file_path, project_dir):
        # On case-insensitive filesystems (macOS, Windows, WSL /mnt/<drive>) this is the
        # project; on Linux it is a different folder. Either way it's ambiguous: block.
        return (
            f"{file_path} matches the project folder only when letter case is ignored. "
            "Use the project path exactly as spelled."
        )

    for rel in inside:
        if matches(rel, PROTECTED) and not matches(rel, PROTECTED_EXCEPTIONS):
            return (
                f"{rel} is protected (secrets, encrypted levels or agent guardrails). "
                "Only the owner edits it, by hand."
            )

    if agent and len(inside) != len(views):
        return f"{agent} may only edit files inside the project; {file_path} leads outside it."

    if agent in ALLOWED:
        allowed = ALLOWED[agent]
        if not allowed:
            return f"{agent} is read-only and cannot edit {inside[0]}. Report the change instead."
        for rel in inside:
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
