"""Check the published web export, screenshots, and documentation together."""

import subprocess
import sys
import unittest
from pathlib import Path


class ScreenshotEvidence(unittest.TestCase):
    def test_published_screenshots_match_reviewed_sources(self):
        root = Path(__file__).resolve().parents[1]
        subprocess.run([sys.executable, "-B", root / "tools/screens.py"], cwd=root, check=True)
