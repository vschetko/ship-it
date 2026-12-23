#!/usr/bin/env python3
"""CI check for .claude/agents/*.md (ADR 0003).

Claude Code ignores an unknown frontmatter field without any error, so a typo such as
`disallowedtools` silently switches a rule off. This script fails on unknown fields, missing
required fields, and a `name` that doesn't match the file name.

Skills (spec 0002 item 2): the repo alone must be enough on any machine, so it also fails when
an agent's `skills:` entry has no folder with a SKILL.md in the skills dir, or when a skill
folder there is not recorded in the skills dir's README.md (source, commit, licence).

Usage: python3 scripts/check_agent_frontmatter.py [agents_dir [skills_dir]]
       (defaults: .claude/agents, .claude/skills)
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
LIST_ITEM = re.compile(r"^\s*-\s*(.+?)\s*$")  # YAML allows `- x` at column 0 under a key


def _unquote(value: str) -> str:
    return value.strip().strip("'\"")


def skills_of(frontmatter: str) -> list[str]:
    """The `skills:` entries, as a block list or an inline [a, b] list."""
    skills, in_skills = [], False
    for line in frontmatter.splitlines():
        m = TOP_LEVEL_KEY.match(line)
        if m:
            in_skills = m.group(1) == "skills"
            value = line.split(":", 1)[1].strip()
            if in_skills and value.startswith("["):
                skills += [_unquote(v) for v in value.strip("[]").split(",") if v.strip()]
            elif in_skills and value:
                skills.append(_unquote(value))
            continue
        item = LIST_ITEM.match(line)
        if in_skills and item:
            skills.append(_unquote(item.group(1)))
    return skills


def check_skills(path: Path, frontmatter: str, skills_dir: Path) -> list[str]:
    errors = []
    for skill in skills_of(frontmatter):
        folder = skills_dir / skill
        if not folder.is_dir():
            errors.append(f"{path}: skill '{skill}' has no folder {folder}")
        elif not (folder / "SKILL.md").is_file():
            errors.append(f"{path}: skill '{skill}' has no {folder / 'SKILL.md'}")
    return errors


def check_readme(skills_dir: Path) -> list[str]:
    """Every skill folder is recorded in README.md, by its name in backticks."""
    folders = sorted(p.name for p in skills_dir.iterdir() if p.is_dir()) if skills_dir.is_dir() else []
    if not folders:
        return []
    readme = skills_dir / "README.md"
    if not readme.is_file():
        return [f"{readme}: missing; it records each skill's source, commit and licence"]
    text = readme.read_text(encoding="utf-8")
    return [
        f"{readme}: skill folder '{name}' is not recorded (source, commit, licence)"
        for name in folders
        if f"`{name}`" not in text
    ]


def check(path: Path, skills_dir: Path = Path(".claude/skills")) -> list[str]:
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
    errors += check_skills(path, text[4:end], skills_dir)
    return errors


def main() -> int:
    agents_dir = Path(sys.argv[1] if len(sys.argv) > 1 else ".claude/agents")
    skills_dir = Path(sys.argv[2] if len(sys.argv) > 2 else ".claude/skills")
    files = sorted(agents_dir.glob("*.md"))
    if not files:
        print(f"no agent files in {agents_dir}", file=sys.stderr)
        return 1
    errors = [e for f in files for e in check(f, skills_dir)] + check_readme(skills_dir)
    for e in errors:
        print(e, file=sys.stderr)
    if not errors:
        print(f"{len(files)} agent files OK")
    return 1 if errors else 0


if __name__ == "__main__":
    sys.exit(main())
