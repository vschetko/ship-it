"""Tests for check_agent_frontmatter.py (spec 0002 item 2).

Run: python3 scripts/test_check_agent_frontmatter.py
"""

import subprocess
import sys
import tempfile
import unittest
from pathlib import Path

SCRIPT = Path(__file__).resolve().parent / "check_agent_frontmatter.py"

AGENT = """---
name: {name}
description: A test agent.
{skills}---

Body.
"""

README = """# Skills

| Skill | Source | Commit | Licence |
|---|---|---|---|
{rows}
"""


class Repo:
    """A throwaway .claude/ with agents and skills."""

    def __init__(self, root: Path):
        self.agents = root / "agents"
        self.skills = root / "skills"
        self.agents.mkdir()
        self.skills.mkdir()

    def agent(self, name: str, skills: list[str] | None = None, inline: bool = False):
        if skills is None:
            block = ""
        elif inline:
            block = f"skills: [{', '.join(skills)}]\n"
        else:
            block = "skills:\n" + "".join(f"  - {s}\n" for s in skills)
        (self.agents / f"{name}.md").write_text(AGENT.format(name=name, skills=block))

    def skill(self, name: str, with_skill_md: bool = True):
        folder = self.skills / name
        folder.mkdir()
        if with_skill_md:
            (folder / "SKILL.md").write_text(f"---\nname: {name}\n---\n")

    def readme(self, names: list[str]):
        rows = "".join(f"| `{n}` | example/skills | abc1234 | MIT |\n" for n in names)
        (self.skills / "README.md").write_text(README.format(rows=rows))

    def run(self) -> subprocess.CompletedProcess:
        return subprocess.run(
            [sys.executable, str(SCRIPT), str(self.agents), str(self.skills)],
            capture_output=True,
            text=True,
            check=False,
        )


class SkillsAreLocal(unittest.TestCase):
    def setUp(self):
        self._tmp = tempfile.TemporaryDirectory()
        self.repo = Repo(Path(self._tmp.name))

    def tearDown(self):
        self._tmp.cleanup()

    def test_agent_with_local_skill_passes(self):
        self.repo.agent("test-writer", ["tdd"])
        self.repo.skill("tdd")
        self.repo.readme(["tdd"])
        r = self.repo.run()
        self.assertEqual(r.returncode, 0, r.stderr)

    def test_inline_skills_list_is_checked(self):
        self.repo.agent("test-writer", ["tdd", "grilling"], inline=True)
        self.repo.skill("tdd")
        self.repo.readme(["tdd"])
        r = self.repo.run()
        self.assertNotEqual(r.returncode, 0)
        self.assertIn("grilling", r.stderr)

    def test_unindented_block_list_is_checked(self):
        """`skills:` then `- tdd` at column 0 is valid YAML (code-review on PR #18)."""
        (self.repo.agents / "test-writer.md").write_text(
            "---\nname: test-writer\ndescription: x\nskills:\n- tdd\ncolor: green\n---\n"
        )
        r = self.repo.run()
        self.assertNotEqual(r.returncode, 0)
        self.assertIn("tdd", r.stderr)

    def test_plugin_skill_reference_fails(self):
        """The day-1 setup: `mattpocock-skills:tdd` resolves to no folder in the repo."""
        self.repo.agent("test-writer", ["mattpocock-skills:tdd"])
        self.repo.skill("tdd")
        self.repo.readme(["tdd"])
        r = self.repo.run()
        self.assertNotEqual(r.returncode, 0)
        self.assertIn("mattpocock-skills:tdd", r.stderr)

    def test_skill_folder_missing_fails(self):
        self.repo.agent("test-writer", ["tdd"])
        self.repo.readme([])
        r = self.repo.run()
        self.assertNotEqual(r.returncode, 0)
        self.assertIn("tdd", r.stderr)

    def test_skill_folder_without_skill_md_fails(self):
        self.repo.agent("test-writer", ["tdd"])
        self.repo.skill("tdd", with_skill_md=False)
        self.repo.readme(["tdd"])
        r = self.repo.run()
        self.assertNotEqual(r.returncode, 0)
        self.assertIn("SKILL.md", r.stderr)

    def test_skill_folder_missing_from_readme_fails(self):
        """Every copied skill, used by an agent or not (e.g. grilling), is recorded."""
        self.repo.agent("test-writer", ["tdd"])
        self.repo.skill("tdd")
        self.repo.skill("grilling")
        self.repo.readme(["tdd"])
        r = self.repo.run()
        self.assertNotEqual(r.returncode, 0)
        self.assertIn("grilling", r.stderr)
        self.assertIn("README.md", r.stderr)

    def test_readme_missing_fails_when_skills_exist(self):
        self.repo.agent("doc-keeper")
        self.repo.skill("tdd")
        r = self.repo.run()
        self.assertNotEqual(r.returncode, 0)
        self.assertIn("README.md", r.stderr)

    def test_agent_without_skills_passes(self):
        self.repo.agent("doc-keeper")
        r = self.repo.run()
        self.assertEqual(r.returncode, 0, r.stderr)

    def test_existing_field_checks_still_run(self):
        self.repo.agent("doc-keeper")
        (self.repo.agents / "doc-keeper.md").write_text(
            "---\nname: doc-keeper\ndescription: x\ndisallowedtools: Bash\n---\n"
        )
        r = self.repo.run()
        self.assertNotEqual(r.returncode, 0)
        self.assertIn("disallowedtools", r.stderr)


class RealRepo(unittest.TestCase):
    def test_repo_agents_and_skills_pass(self):
        root = SCRIPT.parent.parent
        r = subprocess.run(
            [sys.executable, str(SCRIPT)], cwd=root, capture_output=True, text=True, check=False
        )
        self.assertEqual(r.returncode, 0, r.stderr)


if __name__ == "__main__":
    unittest.main()
