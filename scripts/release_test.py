"""The parts of release.py that decide something: `python -m unittest scripts/release_test.py`."""
import contextlib
import io
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest
from unittest import mock

sys.path.insert(0, str(Path(__file__).resolve().parent))
import package_release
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


class SigningKey(unittest.TestCase):
    """No program that a release starts learns where the key is, except the one that signs."""

    KEY = "/nowhere/made-up.key"

    def setUp(self):
        folder = tempfile.TemporaryDirectory()
        self.addCleanup(folder.cleanup)
        self.root = Path(folder.name)
        packages = ("react", "react-dom", "scheduler", "@xterm/xterm", "@xterm/addon-fit", "@novnc/novnc", "@novnc/novnc/vendor/pako")
        files = {"LICENSE": "x", "docs/CHANGELOG.md": "## v9.9.9 — 2026-01-01\n", "deploy/linux/install.sh": "x",
                 "web/node_modules/@novnc/novnc/docs/LICENSE.MPL-2.0": "x", "web/tests/dns.mjs": "", "web/tests/overview.mjs": "session.mjs"}
        files |= {f"docs/PACKAGE-{system}{language}.md": "x" for system in ("linux", "windows") for language in ("", ".zh-CN")}
        files |= {f"web/node_modules/{name}/LICENSE": "x" for name in packages}
        for name, text in files.items():
            (self.root / name).parent.mkdir(parents=True, exist_ok=True)
            (self.root / name).write_text(text, encoding="utf-8")
        self.started = []  # (command line, environment) of every program

    def program(self, args, env=None, **_):
        args = [str(a) for a in args]
        self.started.append((args, dict(os.environ if env is None else env)))
        if "sign" in args:
            Path(args[-1] + ".sig").write_text("x")
        answers = {"GOROOT": str(self.root), "--show-current": "main", "--format=%s": "docs: release v9.9.9"}
        done = subprocess.CompletedProcess(args, 0, answers.get(args[-1], ""), "")
        done.terminate = done.wait = lambda *_: None  # the test panel is started with Popen
        return done

    def release(self, *command):
        with (mock.patch.dict(os.environ, {package_release.KEY_VARIABLE: self.KEY}),
              mock.patch.object(sys, "argv", ["release.py", *command]),
              mock.patch.multiple(subprocess, run=self.program, Popen=self.program),
              mock.patch.multiple(package_release, ROOT=self.root, OUT=self.root / "bin/releases"),
              mock.patch.multiple(release, ROOT=self.root, RELEASES=self.root / "bin/releases", intact=mock.DEFAULT,
                                  signing_key=lambda: Path(release.key_variable), key_variable=None),
              mock.patch("shutil.which", lambda name: name), mock.patch("time.sleep"),
              contextlib.redirect_stdout(io.StringIO())):
            release.main()

    def check(self, *expected):
        lines = [" ".join(args) for args, _ in self.started]
        for part in expected:
            self.assertTrue(any(part in line for line in lines), f"{part} did not run: {lines}")
        for args, env in self.started:
            self.assertFalse(self.KEY in env.values(), args)  # assertNotIn would print the environment
            if "sign" not in args:
                self.assertNotIn(self.KEY, args)

    def test_build(self):
        self.release("build")
        self.check("web ci", "run build", "go list", "go build", "check_release.py")
        signing = [args for args, _ in self.started if self.KEY in args]
        self.assertEqual([args[:4] for args in signing], [["go", "run", "./cmd/release-sign", "sign"]])

    def test_check(self):
        self.release("check")
        self.check("run build", "go test", "govulncheck", "npm.cmd" if os.name == "nt" else "npm", "devpanel.mjs", "dns.mjs")


if __name__ == "__main__":
    unittest.main()
