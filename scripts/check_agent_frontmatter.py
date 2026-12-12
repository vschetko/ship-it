#!/usr/bin/env python3
"""CI check for .claude/agents/*.md (ADR 0003).

Claude Code ignores an unknown frontmatter field without any error, so a typo such as
`disallowedtools` silently switches a rule off. This script fails on unknown fields, missing
required fields, and a `name` that doesn't match the file name.

Usage: python3 scripts/check_agent_frontmatter.py [agents_dir]   (default: .claude/agents)
Update KNOWN when Claude Code documents new fields:
https://code.claude.com/docs/en/sub-agents.md
"""

import re
import sys
from pathlib import Path

KNOWN = {
    "name", "description", "tools", "disallowedTools", "model", "effort",
    "permissionMode", "hooks", "skills", "isolation", "memory", "color", "maxTurns",
    "mcpServers", "initialPrompt", "background", "omitClaudeMd", "autoCompactWindow",
    "experimental",
}
REQUIRED = {"name", "description"}
TOP_LEVEL_KEY = re.compile(r"^([A-Za-z_][\w-]*)\s*:")


def check(path: Path) -> list[str]:
    text = path.read_text(encoding="utf-8")
    if not text.startswith("---\n"):
        return [f"{path}: no frontmatter"]
    end = text.find("\n---", 4)
    if end == -1:
        return [f"{path}: frontmatter not closed"]
    keys, name = [], None
    for line in text[4:end].splitlines():
        m = TOP_LEVEL_KEY.match(line)  # indented lines (list items, nested maps) are skipped
        if m:
            keys.append(m.group(1))
            if m.group(1) == "name":
                name = line.split(":", 1)[1].strip().strip("'\"")
    errors = [f"{path}: unknown field '{k}'" for k in keys if k not in KNOWN]
    errors += [f"{path}: missing '{k}'" for k in sorted(REQUIRED - set(keys))]
    errors += [f"{path}: duplicate field '{k}'" for k in sorted({k for k in keys if keys.count(k) > 1})]
    if name is not None and name != path.stem:
        errors.append(f"{path}: name '{name}' doesn't match file name '{path.stem}'")
    return errors


def main() -> int:
    agents_dir = Path(sys.argv[1] if len(sys.argv) > 1 else ".claude/agents")
    files = sorted(agents_dir.glob("*.md"))
    if not files:
        print(f"no agent files in {agents_dir}", file=sys.stderr)
        return 1
    errors = [e for f in files for e in check(f)]
    for e in errors:
        print(e, file=sys.stderr)
    if not errors:
        print(f"{len(files)} agent files OK")
    return 1 if errors else 0


if __name__ == "__main__":
    sys.exit(main())
