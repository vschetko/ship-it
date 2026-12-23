"""Tests for guard_edits.py. Run: python3 .claude/hooks/test_guard_edits.py"""

import os
import sys
import unittest

sys.path.insert(0, os.path.dirname(__file__))
from guard_edits import decide  # noqa: E402

ROOT = "/repo"


def ev(path, agent=None, tool="Edit"):
    e = {"tool_name": tool, "tool_input": {"file_path": path}}
    if agent:
        e["agent_type"] = agent
    return e


class Protected(unittest.TestCase):
    def test_blocks_everyone(self):
        for path in [
            "/repo/levels/payments.enc.yaml",
            "/repo/.env",
            "/repo/web/.env.local",
            "/repo/.kamal/secrets",
            "/repo/.claude/hooks/guard_edits.py",
            "/repo/.claude/agents/test-writer.md",
            "/repo/.claude/settings.json",
        ]:
            for agent in [None, "test-writer", "doc-keeper"]:
                with self.subTest(path=path, agent=agent):
                    self.assertIsNotNone(decide(ev(path, agent), ROOT))

    def test_env_example_allowed_for_main_session(self):
        self.assertIsNone(decide(ev("/repo/.env.example"), ROOT))


class MainSession(unittest.TestCase):
    def test_free_outside_protected(self):
        self.assertIsNone(decide(ev("/repo/server/internal/sim/engine.go"), ROOT))

    def test_outside_project_allowed(self):
        self.assertIsNone(decide(ev("/tmp/scratch.txt"), ROOT))


class TestWriter(unittest.TestCase):
    def test_allowed(self):
        for path in [
            "/repo/server/internal/sim/engine_test.go",
            "/repo/server/internal/sim/testdata/payments.golden",
            "/repo/web/src/editor/Graph.test.tsx",
            "/repo/web/e2e/tutorial.spec.ts",
        ]:
            with self.subTest(path=path):
                self.assertIsNone(decide(ev(path, "test-writer"), ROOT))

    def test_blocked(self):
        for path in [
            "/repo/server/internal/sim/engine.go",
            "/repo/web/src/editor/Graph.tsx",
            "/repo/docs/specs/sim.md",
            "/tmp/x_test.go",
        ]:
            with self.subTest(path=path):
                self.assertIsNotNone(decide(ev(path, "test-writer"), ROOT))


class DocKeeper(unittest.TestCase):
    def test_two_log_files_only(self):
        self.assertIsNone(decide(ev("/repo/docs/pr-log.md", "doc-keeper"), ROOT))
        self.assertIsNone(decide(ev("/repo/docs/decisions-log.md", "doc-keeper"), ROOT))
        self.assertIsNotNone(decide(ev("/repo/docs/adr/0001-x.md", "doc-keeper"), ROOT))
        self.assertIsNotNone(decide(ev("/repo/AGENTS.md", "doc-keeper"), ROOT))
        self.assertIsNotNone(decide(ev("/repo/server/main.go", "doc-keeper"), ROOT))


class ReadOnly(unittest.TestCase):
    def test_auditor_cannot_edit(self):
        self.assertIsNotNone(decide(ev("/repo/docs/x.md", "sim-auditor", "Write"), ROOT))


class Misc(unittest.TestCase):
    def test_relative_path_resolved_against_project(self):
        self.assertIsNotNone(decide(ev("server/main.go", "doc-keeper"), ROOT))

    def test_traversal_out_of_project(self):
        self.assertIsNotNone(decide(ev("/repo/docs/../../etc/passwd", "doc-keeper"), ROOT))

    def test_notebook_path(self):
        e = {"tool_name": "NotebookEdit", "tool_input": {"notebook_path": "/repo/a.ipynb"},
             "agent_type": "doc-keeper"}
        self.assertIsNotNone(decide(e, ROOT))

    def test_malformed_input_is_blocked(self):
        for event in [
            ["not", "an", "object"],
            {"tool_input": "nope"},
            {"tool_input": {"file_path": [".env"]}, "agent_type": "doc-keeper"},
            {"tool_input": {"file_path": "/repo/a.go"}, "agent_type": 7},
        ]:
            with self.subTest(event=event):
                self.assertIsNotNone(decide(event, ROOT))

    def test_main_fails_closed(self):
        import io
        import guard_edits
        for raw in ["{not json", "[1, 2]", '{"tool_input": {"file_path": 5}}']:
            with self.subTest(raw=raw):
                old_in, old_err = sys.stdin, sys.stderr
                sys.stdin, sys.stderr = io.StringIO(raw), io.StringIO()
                try:
                    self.assertEqual(guard_edits.main(), 2)
                finally:
                    sys.stdin, sys.stderr = old_in, old_err

    def test_case_variants_of_protected_files(self):
        for path in ["/repo/.ENV", "/repo/levels/Payments.ENC.yaml", "/repo/.Kamal/Secrets"]:
            with self.subTest(path=path):
                self.assertIsNotNone(decide(ev(path), ROOT))

    def test_missing_project_dir_blocks(self):
        self.assertIsNotNone(decide(ev("/repo/server/main.go"), ""))

    def test_symlink_to_protected_file_is_blocked(self):
        import tempfile
        with tempfile.TemporaryDirectory() as root:
            root = os.path.realpath(root)
            os.makedirs(os.path.join(root, ".kamal"))
            os.makedirs(os.path.join(root, "server"))
            secret = os.path.join(root, ".kamal", "secrets")
            open(secret, "w").close()
            link = os.path.join(root, "server", "x_test.go")
            os.symlink(secret, link)
            self.assertIsNotNone(decide(ev(link, "test-writer"), root))
            self.assertIsNotNone(decide(ev(link), root))

    def test_protected_name_that_is_a_symlink_is_blocked(self):
        import tempfile
        with tempfile.TemporaryDirectory() as root, tempfile.TemporaryDirectory() as other:
            root, other = os.path.realpath(root), os.path.realpath(other)
            outside = os.path.join(other, "ship-it.env")
            open(outside, "w").close()
            os.symlink(outside, os.path.join(root, ".env"))
            os.makedirs(os.path.join(root, "config"))
            inside = os.path.join(root, "config", "dev.env")
            open(inside, "w").close()
            os.symlink(inside, os.path.join(root, ".env.local"))
            for name in [".env", ".env.local"]:
                for agent in [None, "test-writer"]:
                    with self.subTest(name=name, agent=agent):
                        self.assertIsNotNone(decide(ev(os.path.join(root, name), agent), root))

    def test_dotdot_after_symlinked_folder_is_resolved(self):
        import tempfile
        with tempfile.TemporaryDirectory() as root:
            root = os.path.realpath(root)
            deep = os.path.join(root, ".kamal", "secrets-dir", "deep")
            os.makedirs(deep)
            os.symlink(deep, os.path.join(root, "sub"))
            path = os.path.join(root, "sub", "..", "x_test.go")
            self.assertIsNotNone(decide(ev(path, "test-writer"), root))
            self.assertIsNotNone(decide(ev("sub/../x_test.go", "test-writer"), root))

    def test_project_reached_through_an_alias(self):
        import tempfile
        with tempfile.TemporaryDirectory() as base, tempfile.TemporaryDirectory() as other:
            base, other = os.path.realpath(base), os.path.realpath(other)
            root = os.path.join(base, "ship-it")
            os.makedirs(root)
            outside = os.path.join(other, "ship-it.env")
            open(outside, "w").close()
            os.symlink(outside, os.path.join(root, ".env"))
            alias = os.path.join(base, "alias")
            os.symlink(root, alias)
            self.assertIsNotNone(decide(ev(os.path.join(alias, ".env")), root))
            # A normal file through the alias is still fine for the main session.
            open(os.path.join(root, "main.go"), "w").close()
            self.assertIsNone(decide(ev(os.path.join(alias, "main.go")), root))

    def test_trailing_slash_or_dot_on_symlinked_protected_name(self):
        import tempfile
        with tempfile.TemporaryDirectory() as root, tempfile.TemporaryDirectory() as other:
            root, other = os.path.realpath(root), os.path.realpath(other)
            outside = os.path.join(other, "ship-it.env")
            open(outside, "w").close()
            os.symlink(outside, os.path.join(root, ".env"))
            for suffix in ["/", "/.", "//", "/./"]:
                with self.subTest(suffix=suffix):
                    self.assertIsNotNone(decide(ev(os.path.join(root, ".env") + suffix), root))

    def test_lexical_dotdot_through_outside_link(self):
        import tempfile
        with tempfile.TemporaryDirectory() as root, tempfile.TemporaryDirectory() as other:
            root, other = os.path.realpath(root), os.path.realpath(other)
            os.symlink(other, os.path.join(root, "link"))
            self.assertIsNotNone(decide(ev(os.path.join(root, "link", "..", ".env")), root))
            os.makedirs(os.path.join(root, "testdata", "a"))
            os.symlink(os.path.join(root, "testdata", "a"), os.path.join(root, "l"))
            path = os.path.join(root, "l", "..", ".claude", "hooks", "foo_test.go")
            self.assertIsNotNone(decide(ev(path, "test-writer"), root))

    def test_project_matching_only_ignoring_case_is_blocked(self):
        # Same folder on case-insensitive filesystems, a sibling on Linux: ambiguous either way.
        for agent in [None, "test-writer"]:
            for path in ["/REPO/.env", "/Repo/server/x_test.go"]:
                with self.subTest(agent=agent, path=path):
                    self.assertIsNotNone(decide(ev(path, agent), ROOT))

    def test_case_variant_in_any_single_reading_is_blocked(self):
        import tempfile
        with tempfile.TemporaryDirectory() as base:
            base = os.path.realpath(base)
            root = os.path.join(base, "ship-it")
            os.makedirs(os.path.join(root, "a", "b"))
            os.symlink(os.path.join(root, "a", "b"), os.path.join(root, "x"))
            # Lexically ../../SHIP-IT/... (outside, case-variant); the kernel reading is inside.
            path = os.path.join(root, "x", "..", "..", "SHIP-IT", ".claude", "hooks", "g.py")
            self.assertIsNotNone(decide(ev(path), root))

    def test_relative_case_variant_is_blocked(self):
        self.assertIsNotNone(decide(ev("../REPO/.env"), ROOT))

    def test_agent_allowed_through_project_alias(self):
        import tempfile
        with tempfile.TemporaryDirectory() as base:
            base = os.path.realpath(base)
            root = os.path.join(base, "ship-it")
            os.makedirs(os.path.join(root, "server"))
            alias = os.path.join(base, "alias")
            os.symlink(root, alias)
            target = os.path.join(alias, "server", "x_test.go")
            # Claude Code spells the project through the alias.
            self.assertIsNone(decide(ev(target, "test-writer"), alias))
            # Mixed spellings (root given resolved, file through the alias) block: fail safe.
            self.assertIsNotNone(decide(ev(os.path.join(alias, "server", "x.go"), "test-writer"), alias))

    def test_symlink_out_of_project_is_blocked_for_agents(self):
        import tempfile
        with tempfile.TemporaryDirectory() as root, tempfile.TemporaryDirectory() as other:
            root, other = os.path.realpath(root), os.path.realpath(other)
            target = os.path.join(other, "x_test.go")
            open(target, "w").close()
            link = os.path.join(root, "x_test.go")
            os.symlink(target, link)
            self.assertIsNotNone(decide(ev(link, "test-writer"), root))

    def test_unknown_agent_only_protected_rules(self):
        self.assertIsNone(decide(ev("/repo/server/main.go", "Explore"), ROOT))


if __name__ == "__main__":
    unittest.main()
