"""Tests for scripts/check_golden_bump.py (spec 0004 item 24).

The check fails a change that rewrites golden files without bumping sim.EngineVersion while
also changing non-test core code in server/internal/sim: a level retune may not carry an
engine change. Each test builds a throwaway git repository with a base commit and a change
on top, then runs the script there.

Run: python3 scripts/test_check_golden_bump.py
"""

import subprocess
import sys
import tempfile
import unittest
from pathlib import Path

SCRIPT = Path(__file__).resolve().parent / "check_golden_bump.py"

SIM = "server/internal/sim"
TYPES = f"{SIM}/types.go"
CORE = f"{SIM}/game.go"
CORE_TEST = f"{SIM}/game_test.go"
GOLDEN = f"{SIM}/testdata/sample-linear-none.golden"
LEVEL = "levels/samples/sample-linear.tuning.yaml"


def types_go(version):
    return f"package sim\n\n// EngineVersion is bumped whenever behaviour changes.\nconst EngineVersion = {version}\n"


class Repo:
    def __init__(self, path):
        self.path = Path(path)
        self.git("init", "-q", "-b", "main")
        self.git("config", "user.email", "test@example.invalid")
        self.git("config", "user.name", "test")
        self.git("config", "commit.gpgsign", "false")

    def git(self, *args):
        return subprocess.run(["git", *args], cwd=self.path, check=True, capture_output=True, text=True).stdout.strip()

    def write(self, rel, text):
        p = self.path / rel
        p.parent.mkdir(parents=True, exist_ok=True)
        p.write_text(text)

    def remove(self, rel):
        (self.path / rel).unlink()

    def commit(self, msg="change"):
        self.git("add", "-A")
        self.git("commit", "-q", "-m", msg)
        return self.git("rev-parse", "HEAD")

    def check(self, *args):
        return subprocess.run([sys.executable, str(SCRIPT), *args], cwd=self.path, capture_output=True, text=True)


class CheckGoldenBumpTest(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.repo = Repo(tmp.name)
        self.repo.write(TYPES, types_go(1))
        self.repo.write(CORE, "package sim\n\nfunc step() {}\n")
        self.repo.write(CORE_TEST, "package sim_test\n")
        self.repo.write(GOLDEN, '{"engine_version":1}\n{"seq":1}\n')
        self.repo.write(LEVEL, "deploy_points: 10\n")
        self.base = self.repo.commit("base")
        self.repo.git("checkout", "-q", "-b", "change")

    def assertPasses(self, r):
        self.assertEqual(r.returncode, 0, f"stdout={r.stdout!r} stderr={r.stderr!r}")

    def assertViolation(self, r, *named):
        self.assertEqual(r.returncode, 1, f"stdout={r.stdout!r} stderr={r.stderr!r}")
        out = r.stdout + r.stderr
        for path in named:
            self.assertIn(path, out)

    def test_core_change_without_golden_change_passes(self):
        self.repo.write(CORE, "package sim\n\nfunc step() { _ = 1 }\n")
        self.repo.commit()
        self.assertPasses(self.repo.check(self.base))

    def test_level_retune_with_golden_change_passes(self):
        self.repo.write(LEVEL, "deploy_points: 12\n")
        self.repo.write(GOLDEN, '{"engine_version":1}\n{"seq":2}\n')
        self.repo.commit()
        self.assertPasses(self.repo.check(self.base))

    def test_golden_change_with_core_change_and_no_bump_fails(self):
        self.repo.write(LEVEL, "deploy_points: 12\n")
        self.repo.write(CORE, "package sim\n\nfunc step() { _ = 1 }\n")
        self.repo.write(GOLDEN, '{"engine_version":1}\n{"seq":2}\n')
        self.repo.commit()
        self.assertViolation(self.repo.check(self.base), GOLDEN, CORE)

    def test_golden_change_with_core_change_and_a_bump_passes(self):
        self.repo.write(TYPES, types_go(2))
        self.repo.write(CORE, "package sim\n\nfunc step() { _ = 1 }\n")
        self.repo.write(GOLDEN, '{"engine_version":2}\n{"seq":2}\n')
        self.repo.commit()
        self.assertPasses(self.repo.check(self.base))

    def test_only_test_code_in_the_core_changed_passes(self):
        self.repo.write(CORE_TEST, "package sim_test\n\n// harness change\n")
        self.repo.write(GOLDEN, '{"engine_version":1,"level_sha256":"ab"}\n{"seq":1}\n')
        self.repo.commit()
        self.assertPasses(self.repo.check(self.base))

    def test_a_new_golden_file_counts_as_a_change(self):
        self.repo.write(f"{SIM}/testdata/fixture-strict.golden", '{"engine_version":1}\n')
        self.repo.write(CORE, "package sim\n\nfunc step() { _ = 1 }\n")
        self.repo.commit()
        self.assertViolation(self.repo.check(self.base), "fixture-strict.golden", CORE)

    def test_a_deleted_or_new_core_file_counts_as_a_core_change(self):
        self.repo.write(f"{SIM}/extra.go", "package sim\n")
        self.repo.write(GOLDEN, '{"engine_version":1}\n{"seq":2}\n')
        self.repo.commit()
        self.assertViolation(self.repo.check(self.base), f"{SIM}/extra.go")

    def test_a_core_file_in_a_subpackage_counts(self):
        self.repo.write(f"{SIM}/inner/x.go", "package inner\n")
        self.repo.write(GOLDEN, '{"engine_version":1}\n{"seq":2}\n')
        self.repo.commit()
        self.assertViolation(self.repo.check(self.base), f"{SIM}/inner/x.go")

    def test_changes_split_over_several_commits_are_seen_together(self):
        self.repo.write(GOLDEN, '{"engine_version":1}\n{"seq":2}\n')
        self.repo.commit("golden")
        self.repo.write(CORE, "package sim\n\nfunc step() { _ = 1 }\n")
        self.repo.commit("core")
        self.assertViolation(self.repo.check(self.base), GOLDEN, CORE)

    def test_core_changes_on_the_base_branch_since_the_fork_are_not_counted(self):
        # The PR is compared with its merge base, as GitHub shows it: a core change merged to
        # main after the branch was cut isn't part of this PR.
        self.repo.write(GOLDEN, '{"engine_version":1}\n{"seq":2}\n')
        self.repo.write(LEVEL, "deploy_points: 12\n")
        self.repo.commit()
        self.repo.git("checkout", "-q", "main")
        self.repo.write(CORE, "package sim\n\nfunc step() { _ = 2 }\n")
        main = self.repo.commit("core change on main")
        self.repo.git("checkout", "-q", "change")
        self.assertPasses(self.repo.check(main))

    def test_a_toolchain_change_counts_as_a_core_change(self):
        # review fix (sim-auditor): the Go version pins math/rand/v2 and sort behaviour
        self.repo.write("server/go.mod", "module x\n\ngo 1.27\n")
        self.repo.commit("toolchain")
        self.repo.write("server/go.mod", "module x\n\ngo 1.28\n")
        self.repo.write(LEVEL, "deploy_points: 12\n")
        self.repo.write(GOLDEN, '{"engine_version":1}\n{"seq":2}\n')
        self.repo.commit()
        self.assertViolation(self.repo.check(self.base), "server/go.mod")

    def test_no_argument_is_a_usage_error(self):
        self.assertEqual(self.repo.check().returncode, 2)

    def test_an_unknown_base_is_an_error(self):
        r = self.repo.check("no-such-ref")
        self.assertEqual(r.returncode, 2, f"stdout={r.stdout!r} stderr={r.stderr!r}")

    def test_a_missing_engine_version_is_an_error(self):
        self.repo.write(TYPES, "package sim\n")
        self.repo.write(GOLDEN, '{"engine_version":1}\n{"seq":2}\n')
        self.repo.commit()
        r = self.repo.check(self.base)
        self.assertEqual(r.returncode, 2, f"stdout={r.stdout!r} stderr={r.stderr!r}")


if __name__ == "__main__":
    unittest.main()
