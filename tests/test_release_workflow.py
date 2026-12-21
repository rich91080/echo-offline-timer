"""Host-only checks for the public add-on release workflow."""
import json
from pathlib import Path
import re
import subprocess
import sys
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

    def test_release_tag_matches_manifest_before_publish(self):
        root = WORKFLOW.parents[2]
        validator = root / "tests" / "check_release_tag.py"
        manifest = json.loads((root / "src" / "echoaddon" / "addon.json").read_text(encoding="utf-8"))
        version = manifest["version"]
        major, minor, patch = map(int, version.split("."))
        ok = subprocess.run([sys.executable, str(validator), f"v{version}"], cwd=root, capture_output=True)
        bad = subprocess.run([sys.executable, str(validator), f"v{major}.{minor}.{patch + 1}"], cwd=root, capture_output=True)
        self.assertEqual(ok.returncode, 0, ok.stderr)
        self.assertNotEqual(bad.returncode, 0)
        text = WORKFLOW.read_text(encoding="utf-8")
        self.assertIn('python3 tests/check_release_tag.py "$GITHUB_REF_NAME"', text)
        self.assertLess(text.index('python3 tests/check_release_tag.py "$GITHUB_REF_NAME"'), text.index('gh release create'))



if __name__ == "__main__":
    unittest.main()
