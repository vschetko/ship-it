#!/usr/bin/env python3
"""CI check for the permission deny rules in .claude/settings.json (spec 0002 items 8, 9).

The deny rules are one guard layer of several (the edit-guard hook, the `git status` check
after each agent, the `main` ruleset on GitHub). Removing one must show up in CI, so this
script fails when any rule below is missing from `permissions.deny`.

Deny rules beat allow rules, and gitignore-style globs can't express ".env.* except
.env.example", so `.env.*` is denied whole and `.env.example` is collateral: the owner
accepted that over listing names one by one (spec 0002, decision 5).

Usage: python3 scripts/check_settings_guards.py [settings.json]   (default: .claude/settings.json)
"""

import json
import sys
from pathlib import Path

REQUIRED_DENY = [
    # Reading secrets (item 8). Mirrors PROTECTED in .claude/hooks/guard_edits.py.
    "Read(**/.env)",
    "Read(**/.env.*)",
    "Read(**/.kamal/secrets*)",
    "Read(**/*.enc.yaml)",
    "Read(**/*.agekey)",
    "Read(**/*age-key*)",
    # Pushing to main (the ruleset also refuses it).
    "Bash(git push * main)",
    "Bash(git push * main *)",
    "Bash(git push *:main)",
    "Bash(git push *:main *)",
    "Bash(git push *:refs/heads/main*)",
    # Force pushes.
    "Bash(git push --force*)",
    "Bash(git push * --force*)",
    "Bash(git push -f*)",
    "Bash(git push * -f*)",
    "Bash(git push * +*)",
    # Merging and deploying belong to the owner.
    "Bash(gh pr merge)",
    "Bash(gh pr merge *)",
    "Bash(gh workflow run)",
    "Bash(gh workflow run *)",
    "Bash(kamal)",
    "Bash(kamal *)",
    "Bash(bin/kamal*)",
    "Bash(./bin/kamal*)",
]


def main() -> int:
    path = Path(sys.argv[1] if len(sys.argv) > 1 else ".claude/settings.json")
    try:
        settings = json.loads(path.read_text(encoding="utf-8"))
        deny = settings.get("permissions", {}).get("deny", [])
    except (OSError, ValueError, AttributeError) as err:
        print(f"{path}: can't read permissions.deny: {err}", file=sys.stderr)
        return 1
    if not isinstance(deny, list):
        print(f"{path}: permissions.deny is not a list", file=sys.stderr)
        return 1
    missing = [rule for rule in REQUIRED_DENY if rule not in deny]
    for rule in missing:
        print(f"{path}: permissions.deny is missing {rule}", file=sys.stderr)
    if not missing:
        print(f"{len(REQUIRED_DENY)} deny rules OK")
    return 1 if missing else 0


if __name__ == "__main__":
    sys.exit(main())
