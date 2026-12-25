"""Every secret config/deploy.yml passes to the app reaches Kamal in the Deploy workflow.

Kamal resolves `env.secret` names through .kamal/secrets, which references environment
variables; the "Deploy with Kamal" step must export each one, or production refuses to
start (spec 0005 item 12; review of PR #29). Standard library only, like the other scripts.

Run: python3 -m unittest scripts/test_deploy_secrets.py
"""

import re
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
DEPLOY_CONFIG = ROOT / "config" / "deploy.yml"
WORKFLOW = ROOT / ".github" / "workflows" / "deploy.yml"


def app_secrets(text: str) -> list[str]:
    """The names under env: secret: in a Kamal config."""
    names, in_env, in_secret = [], False, False
    for line in text.splitlines():
        if re.match(r"^env:\s*$", line):
            in_env = True
            continue
        if in_env and re.match(r"^\S", line):
            in_env = in_secret = False
        if in_env and re.match(r"^  secret:\s*$", line):
            in_secret = True
            continue
        if in_secret:
            m = re.match(r"^    - (\w+)\s*$", line)
            if m:
                names.append(m.group(1))
            elif re.match(r"^  \S", line):
                in_secret = False
    return names


def kamal_step_env(text: str) -> set[str]:
    """The env names of the workflow step that runs `kamal deploy`."""
    steps = re.split(r"\n      - ", text)
    for step in steps:
        if re.search(r"run: kamal deploy\b", step):
            return set(re.findall(r"^          (\w+): \$\{\{ secrets\.\1 \}\}", step, re.M))
    raise AssertionError("no step runs `kamal deploy`")


class DeploySecretsTest(unittest.TestCase):
    def test_every_app_secret_is_exported_to_kamal(self):
        secrets = app_secrets(DEPLOY_CONFIG.read_text())
        self.assertIn("SESSION_SECRET", secrets)
        missing = set(secrets) - kamal_step_env(WORKFLOW.read_text())
        self.assertFalse(missing, f"the Deploy with Kamal step doesn't export {sorted(missing)}")

    def test_parsers(self):
        config = "env:\n  clear:\n    PORT: \"8080\"\n  secret:\n    - A\n    - B\nssh:\n  user: root\n"
        self.assertEqual(app_secrets(config), ["A", "B"])
        workflow = (
            "steps:\n      - name: x\n        run: echo\n"
            "      - name: Deploy\n        env:\n          A: ${{ secrets.A }}\n"
            "        run: kamal deploy --version 1\n"
        )
        self.assertEqual(kamal_step_env(workflow), {"A"})


if __name__ == "__main__":
    unittest.main()
