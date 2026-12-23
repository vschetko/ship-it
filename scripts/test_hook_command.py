"""Runs the edit-guard hook command exactly as written in .claude/settings.json (spec 0002 item 7).

Claude Code treats any hook exit code other than 2 as a non-blocking error, so a hook that
crashes lets the edit through. The command must turn every failure of the guard itself
(Python missing, too old, crashing while loading) into exit code 2.

Run: python3 scripts/test_hook_command.py
"""

import json
import os
import stat
import subprocess
import tempfile
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
SETTINGS = ROOT / ".claude" / "settings.json"

STUB_FAILS = """#!/bin/sh
echo "python3 stub: failing" >&2
exit 1
"""

# Behaves like Python 3.9 for any probe a wrapper might use: reports 3.9 when asked for a
# version, and otherwise dies the way 3.9 dies loading guard_edits.py (`str | None`).
STUB_PY39 = """#!/bin/sh
case "$1" in
  --version|-V) echo "Python 3.9.6"; exit 0 ;;
esac
echo "TypeError: unsupported operand type(s) for |: 'type' and 'NoneType'" >&2
exit 1
"""


def edit_hook_command() -> str:
    settings = json.loads(SETTINGS.read_text())
    for entry in settings["hooks"]["PreToolUse"]:
        if "Edit" in entry["matcher"].split("|"):
            (hook,) = entry["hooks"]
            return hook["command"]
    raise AssertionError("no PreToolUse hook for Edit in .claude/settings.json")


def run_hook(path: str, stub: str | None) -> subprocess.CompletedProcess:
    event = json.dumps({"tool_name": "Edit", "tool_input": {"file_path": path}})
    with tempfile.TemporaryDirectory() as tmp:
        env = dict(os.environ, CLAUDE_PROJECT_DIR=str(ROOT))
        if stub is not None:
            exe = Path(tmp) / "python3"
            exe.write_text(stub)
            exe.chmod(exe.stat().st_mode | stat.S_IXUSR)
            env["PATH"] = f"{tmp}{os.pathsep}{env['PATH']}"
        return subprocess.run(
            ["bash", "-c", edit_hook_command()],
            input=event, env=env, capture_output=True, text=True, timeout=30, check=False,
        )


class FailsClosed(unittest.TestCase):
    def test_python_that_exits_1_blocks(self):
        r = run_hook(str(ROOT / "README.md"), STUB_FAILS)
        self.assertEqual(r.returncode, 2, f"stdout={r.stdout!r} stderr={r.stderr!r}")
        self.assertTrue(r.stderr.strip(), "the agent must be told why")

    def test_python_39_blocks(self):
        r = run_hook(str(ROOT / "README.md"), STUB_PY39)
        self.assertEqual(r.returncode, 2, f"stdout={r.stdout!r} stderr={r.stderr!r}")
        self.assertTrue(r.stderr.strip(), "the agent must be told why")


class StillWorks(unittest.TestCase):
    """With a real Python, the wrapper must not change the guard's decisions."""

    def test_allowed_edit_passes(self):
        r = run_hook(str(ROOT / "README.md"), None)
        self.assertEqual(r.returncode, 0, r.stderr)

    def test_protected_edit_blocks(self):
        r = run_hook(str(ROOT / ".kamal" / "secrets"), None)
        self.assertEqual(r.returncode, 2, r.stderr)


if __name__ == "__main__":
    unittest.main()
