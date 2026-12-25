"""The parts of release.py that decide something: `python -m unittest scripts/release_test.py`."""
from pathlib import Path
import subprocess
import sys
import unittest

sys.path.insert(0, str(Path(__file__).resolve().parent))
import release

LOG = """# Changelog

## Unreleased

### Added

- One
- Two

### Fixed

- Three

## v0.14.0 — 2026-12-22

### Fixed

- Old
"""


class Release(unittest.TestCase):
    def test_section_ends_at_the_next_version(self):
        body = release.section(LOG, "Unreleased")
        self.assertTrue(body.startswith("### Added") and body.endswith("- Three"))
        self.assertEqual(release.section(LOG, "v0.14.0"), "### Fixed\n\n- Old")
        self.assertIsNone(release.section(LOG, "v0.14"))

    def test_both_languages_need_the_same_entries(self):
        self.assertEqual(release.shape(release.section(LOG, "Unreleased")), [2, 1])

    def test_next_version(self):
        self.assertEqual(release.next_version("v0.14.0", "### Added\n\n- x"), "v0.15.0")
        self.assertEqual(release.next_version("v0.14.2", "### Fixed\n\n- x"), "v0.14.3")
        self.assertEqual(release.next_version("v0.14.2", "### Fixed\n\n- x", breaking=True), "v0.15.0")
        self.assertEqual(release.next_version("v1.4.2", "### Added\n\n- x", breaking=True), "v2.0.0")
        self.assertGreater(release.number("v0.10.0"), release.number("v0.9.9"))
        with self.assertRaises(release.Stop):
            release.number("0.15.0")

    def test_ai_attribution_is_found(self):
        self.assertTrue(release.ATTRIBUTION.search("fix: x\n\nCo-Authored-By: Claude <a@b>"))
        self.assertTrue(release.ATTRIBUTION.search("Generated with [Claude Code](x)"))
        self.assertFalse(release.ATTRIBUTION.search("Co-Authored-By: Someone <a@b>\ndocs: how Claude works here"))

    def test_tests_with_a_common_port_share_a_lane(self):
        lanes = release.lanes(["settings", "console", "firewall", "usb", "dns"], 2)
        for pair in ({"settings", "console"}, {"firewall", "usb"}):
            self.assertTrue(any(pair <= set(lane) for lane in lanes), lanes)

    def test_private_files_stay_out_of_commits(self):
        def ignored(name):
            return subprocess.run(["git", "check-ignore", "--quiet", "--no-index", name], cwd=release.ROOT).returncode == 0
        for name in ("release.key", "deploy/panel.pem", ".env", "web/.env.local"):
            self.assertTrue(ignored(name), name)
        self.assertFalse(ignored("web/src/keys.ts"))
        tracked = subprocess.run(["git", "ls-files", "--cached", "--ignored", "--exclude-standard"],
                                 cwd=release.ROOT, capture_output=True, text=True, check=True).stdout
        self.assertEqual(tracked, "")


if __name__ == "__main__":
    unittest.main()
