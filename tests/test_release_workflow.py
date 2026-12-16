"""Host-only checks for the public add-on release workflow."""
from pathlib import Path
import re
import unittest

WORKFLOW = Path(__file__).resolve().parents[1] / ".github" / "workflows" / "build.yml"


class ReleaseWorkflowTest(unittest.TestCase):
    def test_tag_build_publishes_exact_assets(self):
        text = WORKFLOW.read_text(encoding="utf-8")
        self.assertRegex(text, r"(?m)^  push:\s*$")
        self.assertRegex(text, r"(?m)^    tags:\s*$")
        self.assertIn("contents: write", text)
        self.assertIn("gh release create", text)
        self.assertIn('github.ref_type == \'tag\'', text)
        for name in ("echo-offline-timer-arm", "addon.json", "SHA256SUMS"):
            self.assertIn("dist/" + name, text)
        self.assertIn("--verify-tag", text)
        self.assertIn("python3 -m unittest discover -s tests -p 'test_release_workflow.py'", text)

    def test_manual_build_cannot_publish(self):
        text = WORKFLOW.read_text(encoding="utf-8")
        self.assertRegex(text, r"(?m)^  workflow_dispatch:\s*$")
        self.assertEqual(len(re.findall(r"gh release create", text)), 1)
        self.assertIn("github.ref_type == 'tag'", text)


if __name__ == "__main__":
    unittest.main()
