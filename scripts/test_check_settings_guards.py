"""Tests for check_settings_guards.py (spec 0002 item 9).

Run: python3 scripts/test_check_settings_guards.py
"""

import json
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path

HERE = Path(__file__).resolve().parent
SCRIPT = HERE / "check_settings_guards.py"
sys.path.insert(0, str(HERE))


def run(settings: object) -> subprocess.CompletedProcess:
    with tempfile.TemporaryDirectory() as tmp:
        path = Path(tmp) / "settings.json"
        path.write_text(settings if isinstance(settings, str) else json.dumps(settings))
        return subprocess.run(
            [sys.executable, str(SCRIPT), str(path)], capture_output=True, text=True, check=False
        )


class DenyRules(unittest.TestCase):
    def setUp(self):
        from check_settings_guards import REQUIRED_DENY  # noqa: PLC0415 - red until it exists

        self.required = list(REQUIRED_DENY)

    def test_rules_cover_every_item_8_category(self):
        """Spec 0002 item 8: secrets (Read) and owner-only actions (Bash)."""
        joined = "\n".join(self.required)
        for needle in [
            "Read(", ".env", ".kamal/secrets", ".enc.yaml", "age",
            "git push", "main", "--force", "gh pr merge", "gh workflow run", "kamal",
        ]:
            with self.subTest(needle=needle):
                self.assertIn(needle, joined)

    def test_env_example_is_not_denied(self):
        """Item 8: `.env*` except `.env.example`."""
        self.assertFalse(any(".env.example" in r for r in self.required))

    def test_all_rules_present_passes(self):
        r = run({"permissions": {"deny": self.required}, "hooks": {}})
        self.assertEqual(r.returncode, 0, r.stderr)

    def test_extra_rules_are_fine(self):
        r = run({"permissions": {"deny": self.required + ["Bash(rm -rf /)"]}})
        self.assertEqual(r.returncode, 0, r.stderr)

    def test_each_missing_rule_fails_and_is_named(self):
        for missing in self.required:
            with self.subTest(missing=missing):
                rest = [x for x in self.required if x != missing]
                r = run({"permissions": {"deny": rest}})
                self.assertNotEqual(r.returncode, 0)
                self.assertIn(missing, r.stderr)

    def test_no_permissions_block_fails(self):
        r = run({"hooks": {}})
        self.assertNotEqual(r.returncode, 0)

    def test_rule_under_allow_does_not_count(self):
        r = run({"permissions": {"allow": self.required, "deny": []}})
        self.assertNotEqual(r.returncode, 0)

    def test_invalid_json_fails(self):
        r = run("{not json")
        self.assertNotEqual(r.returncode, 0)


class RealSettings(unittest.TestCase):
    def test_repo_settings_have_every_rule(self):
        r = subprocess.run(
            [sys.executable, str(SCRIPT)], cwd=HERE.parent, capture_output=True, text=True,
            check=False,
        )
        self.assertEqual(r.returncode, 0, r.stderr)


if __name__ == "__main__":
    unittest.main()
