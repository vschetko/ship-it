"""Tests for bin/check (spec 0002 item 4).

bin/check runs in a throwaway copy of the repo with stub tools first on PATH: each stub logs
its call and succeeds, unless told to fail or to report another version.

Run: python3 scripts/test_bin_check.py
"""

import os
import re
import shlex
import shutil
import stat
import subprocess
import tempfile
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
CI = ROOT / ".github" / "workflows" / "ci.yml"

STUB = r"""#!/bin/sh
name=$(basename "$0")
call="$name $*"
echo "$call" >> "$STUB_LOG"
case "$call" in
  "python3 --version") echo "Python ${PY_VER:-3.13.1}" ;;
  "node --version") echo "${NODE_VER:-v24.11.0}" ;;
  "golangci-lint version") echo "golangci-lint has version ${GCL_VER:-2.16.0} built with go1.27.5" ;;
  "go version -m "*) printf '%s: go1.27.5\n\tpath\tgithub.com/gzuidhof/tygo\n\tmod\tgithub.com/gzuidhof/tygo\t%s\th1:x=\n' "$3" "${TYGO_VER:-v0.2.21}" ;;
esac
case "$call" in
  "$FAIL_ON"*) [ -n "$FAIL_ON" ] && exit 1 ;;
esac
exit 0
"""

TOOLS = ["go", "golangci-lint", "tygo", "npm", "node", "python3", "git"]

# Probes bin/check makes to read versions; not checks.
PROBES = re.compile(r"^(python3 --version|node --version|golangci-lint version|go version -m )")


# CI jobs bin/check mirrors. The image job (Docker build and smoke test) is not in spec 0002
# item 4's list.
JOBS = ("server", "web", "browser", "agents")


def ci_single_line_runs() -> list[str]:
    """Every one-line `run:` in the mirrored ci.yml jobs except installs, in file order."""
    runs, job = [], None
    for line in CI.read_text().splitlines():
        header = re.match(r"^  ([\w-]+):\s*$", line)
        if header:
            job = header.group(1)
            continue
        m = re.match(r"^\s+(?:- )?run: (?![|>])(.+)$", line)
        if m and job in JOBS and not m.group(1).startswith("npm ci"):
            runs.append(" ".join(shlex.split(m.group(1))))  # as the stub logs it, unquoted
    return runs


class BinCheck(unittest.TestCase):
    def setUp(self):
        self._tmp = tempfile.TemporaryDirectory()
        tmp = Path(self._tmp.name)
        self.repo = tmp / "repo"
        for rel in ["bin/check", ".github/workflows/ci.yml", ".node-version"]:
            (self.repo / rel).parent.mkdir(parents=True, exist_ok=True)
            shutil.copy2(ROOT / rel, self.repo / rel)
        for rel in ["server", "web/node_modules", "scripts", ".claude/hooks"]:
            (self.repo / rel).mkdir(parents=True, exist_ok=True)
        stubs = tmp / "stubs"
        stubs.mkdir()
        for tool in TOOLS:
            exe = stubs / tool
            exe.write_text(STUB)
            exe.chmod(exe.stat().st_mode | stat.S_IXUSR)
        self.log = tmp / "calls.log"
        self.env = {
            "PATH": f"{stubs}{os.pathsep}/usr/bin{os.pathsep}/bin",
            "HOME": str(tmp),
            "STUB_LOG": str(self.log),
            "FAIL_ON": "",
        }

    def tearDown(self):
        self._tmp.cleanup()

    def run_check(self, *args: str, **env: str) -> tuple[subprocess.CompletedProcess, list[str]]:
        r = subprocess.run(
            ["bash", str(self.repo / "bin" / "check"), *args],
            env={**self.env, **env}, capture_output=True, text=True, timeout=60, check=False,
        )
        calls = self.log.read_text().splitlines() if self.log.exists() else []
        return r, [c for c in calls if not PROBES.match(c)]

    def assert_in_order(self, expected: list[str], calls: list[str]):
        i = 0
        for call in calls:
            if i < len(expected) and call == expected[i]:
                i += 1
        self.assertEqual(i, len(expected), f"missing or out of order: {expected[i:]}\nran: {calls}")

    def test_runs_every_ci_check_in_ci_order(self):
        r, calls = self.run_check()
        self.assertEqual(r.returncode, 0, r.stdout + r.stderr)
        expected = ci_single_line_runs()
        self.assertIn("go test -race ./...", expected)
        self.assertIn("npm run build", expected)
        self.assert_in_order(expected, calls)

    def test_runs_the_tygo_drift_check_after_go_tests(self):
        r, calls = self.run_check()
        self.assertEqual(r.returncode, 0, r.stdout + r.stderr)
        self.assert_in_order(["go test -race ./...", "tygo generate"], calls)
        tygo = calls.index("tygo generate")
        self.assertTrue(
            any(c.startswith("git diff --exit-code") and "generated.ts" in c for c in calls[tygo:]),
            calls,
        )

    def test_stops_at_first_failure_and_names_the_step(self):
        r, calls = self.run_check(FAIL_ON="golangci-lint run")
        self.assertNotEqual(r.returncode, 0)
        self.assertIn("golangci-lint", r.stdout + r.stderr)
        self.assertFalse(any(c.startswith("go test") for c in calls), calls)
        self.assertFalse(any(c.startswith("npm") for c in calls), calls)

    def test_stale_protocol_types_fail(self):
        r, calls = self.run_check(FAIL_ON="git diff --exit-code")
        self.assertNotEqual(r.returncode, 0)
        self.assertIn("tygo", (r.stdout + r.stderr).lower())
        self.assertFalse(any(c.startswith("npm") for c in calls), calls)

    def test_fast_skips_web_build_and_race_detector(self):
        r, calls = self.run_check("--fast")
        self.assertEqual(r.returncode, 0, r.stdout + r.stderr)
        self.assertNotIn("npm run build", calls)
        self.assertNotIn("npm run test:e2e", calls)
        self.assertNotIn("go test -race ./...", calls)
        self.assertIn("go test ./...", calls)
        self.assertIn("npm test", calls)

    def test_wrong_node_version_fails_before_any_check(self):
        r, calls = self.run_check(NODE_VER="v22.3.0")
        self.assertNotEqual(r.returncode, 0)
        self.assertIn("24", r.stdout + r.stderr)
        self.assertEqual(calls, [])

    def test_old_python_fails_before_any_check(self):
        r, calls = self.run_check(PY_VER="3.9.6")
        self.assertNotEqual(r.returncode, 0)
        self.assertIn("3.10", r.stdout + r.stderr)
        self.assertEqual(calls, [])

    def test_golangci_lint_must_match_ci_pin(self):
        r, calls = self.run_check(GCL_VER="2.1.0")
        self.assertNotEqual(r.returncode, 0)
        self.assertIn("2.16.0", r.stdout + r.stderr)
        self.assertEqual(calls, [])

    def test_tygo_must_match_ci_pin(self):
        r, calls = self.run_check(TYGO_VER="v0.2.0")
        self.assertNotEqual(r.returncode, 0)
        self.assertIn("v0.2.21", r.stdout + r.stderr)
        self.assertEqual(calls, [])

    def test_pins_come_from_ci(self):
        """A pin bumped in ci.yml is what bin/check then requires."""
        ci = self.repo / ".github" / "workflows" / "ci.yml"
        ci.write_text(ci.read_text().replace("golangci-lint@v2.16.0", "golangci-lint@v2.17.0"))
        r, _ = self.run_check()
        self.assertNotEqual(r.returncode, 0)
        self.assertIn("2.17.0", r.stdout + r.stderr)


if __name__ == "__main__":
    unittest.main()
