"""Take the committed work on main to a published GitHub release, one step at a time.

  python scripts/release.py status            what would be released, and the next version
  python scripts/release.py check [TEST ...]  the release gate; with names, only those browser tests
  python scripts/release.py prepare VERSION   date the changelogs and commit "docs: release VERSION"
  python scripts/release.py build             package, sign and check the archives of HEAD
  python scripts/release.py publish --yes VERSION
                                              push main and the tag, publish the release, compare it
  python scripts/release.py verify            download the published release and compare it again

Every step checks what it needs first and can be repeated: publish continues where it stopped.
Only publish changes anything outside this machine. The signing key is named by
OWOHOST_SIGN_KEY_FILE or `git config owohost.signKeyFile`. Needs Python 3.12+, Go, npm, gh, openssl.
"""
import argparse
import base64
from concurrent.futures import ThreadPoolExecutor
import datetime
import hashlib
import json
import os
from pathlib import Path
import re
import shutil
import socket
import subprocess
import sys
import tempfile
import threading
import time

import package_release

ROOT = Path(__file__).resolve().parents[1]
RELEASES = ROOT / "bin" / "releases"
# Each language's changelog with the heading of what is not released yet.
CHANGELOGS = {"docs/CHANGELOG.md": "Unreleased", "docs/CHANGELOG.zh-CN.md": "未发布"}
VERSION = re.compile(r"v(\d+)\.(\d+)\.(\d+)$")
GOVULNCHECK = "golang.org/x/vuln/cmd/govulncheck@v1.11.0"
SHARED = {"devpanel", "fixture", "oneline", "session", "signin"}  # helpers in web/tests, no tests
TYPESCRIPT = {"markdown"}  # tests that import .ts files, which not every build of Node can
ATTRIBUTION = re.compile(r"co-authored-by:.*(claude|anthropic|copilot|codex|openai)|generated (with|by) .*(claude|codex|copilot)", re.I)


class Stop(Exception):
    """A reason not to go on, written for whoever runs the release."""


def out(*args, ok=False, cwd=ROOT):
    """A command's output. A failure stops the release unless ok is set; then it gives ''."""
    done = subprocess.run(args, cwd=cwd, text=True, capture_output=True, encoding="utf-8")
    if done.returncode and not ok:
        raise Stop(f"{' '.join(map(str, args[:4]))} failed:\n{(done.stderr or done.stdout).strip()[-2000:]}")
    return "" if done.returncode else done.stdout.strip()


# --- Changelog and versions -----------------------------------------------------------------------

def section(text, heading):
    """The body under "## heading", or None. A version's heading carries its date."""
    found = re.search(rf"^## {re.escape(heading)}(?: —[^\n]*)?\n(.*?)(?=^## |\Z)", text, re.M | re.S)
    return found and found[1].strip()


def sections(heading_of):
    return {name: section((ROOT / name).read_text(encoding="utf-8"), heading_of(name)) for name in CHANGELOGS}


def shape(body):
    """Entries under each "###" heading: both languages must have the same."""
    return [len(re.findall(r"^- ", part, re.M)) for part in re.split(r"^### .*$", body, flags=re.M)[1:]]


def number(version):
    found = VERSION.match(version)
    if not found:
        raise Stop(f"{version} is not a version such as v1.2.3")
    return tuple(map(int, found.groups()))


def next_version(last, body, breaking=False):
    """New functions raise the middle number, everything else the last one; so does a breaking
    change before v1, and after it the first number."""
    major, minor, patch = number(last)
    if breaking and major:
        return f"v{major + 1}.0.0"
    if breaking or re.search(r"^### Added$", body, re.M):
        return f"v{major}.{minor + 1}.0"
    return f"v{major}.{minor}.{patch + 1}"


# --- The repository -------------------------------------------------------------------------------

def last_tag():
    tags = [t for t in out("git", "tag").splitlines() if VERSION.match(t)]
    return max(tags, key=number, default="v0.0.0")


def fetch():
    out("git", "fetch", "--quiet", "--tags", "origin")


def on_main(clean=True):
    if out("git", "branch", "--show-current") != "main":
        raise Stop("Releases are made from the branch main.")
    if clean and (dirty := out("git", "status", "--short")):
        raise Stop("There is uncommitted work. Commit it, or find out whose it is:\n" + dirty)


def slug():
    found = re.search(r"github\.com[:/]([^/]+/[^/]+?)(?:\.git)?$", out("git", "config", "remote.origin.url"))
    if not found:
        raise Stop("origin is not a GitHub repository.")
    return found[1]


def outgoing():
    return out("git", "log", "--reverse", "--format=%h %an  %s", "origin/main..HEAD").splitlines()


def refuse_attribution():
    for commit in out("git", "log", "--format=%h", "origin/main..HEAD").splitlines():
        if ATTRIBUTION.search(out("git", "log", "-1", "--format=%B", commit)):
            raise Stop(f"{commit} names an AI as its author; this repository does not. Reword it first.")


def remote_commit(version):
    """The commit the tag on GitHub points to, or ''."""
    refs = dict(reversed(line.split("\t")) for line in out("git", "ls-remote", "origin", f"refs/tags/{version}*").splitlines())
    return refs.get(f"refs/tags/{version}^{{}}") or refs.get(f"refs/tags/{version}", "")


def released(version):
    """What GitHub has for the version: None, or its draft state and address."""
    text = out("gh", "release", "view", version, "--repo", slug(), "--json", "isDraft,url", ok=True)
    return json.loads(text) if text else None


def head_version():
    """The version HEAD releases, from the subject "docs: release vX.Y.Z"."""
    found = re.fullmatch(r"docs: release (v\S+)", out("git", "log", "-1", "--format=%s"))
    if not found:
        raise Stop("HEAD is not a release commit. Run `prepare VERSION` first.")
    number(found[1])
    return found[1]


# --- Signing --------------------------------------------------------------------------------------

key_variable = None  # OWOHOST_SIGN_KEY_FILE, which main takes out of the environment


def signing_key():
    name = key_variable or out("git", "config", "owohost.signKeyFile", ok=True)
    if not name:
        raise Stop("No signing key is set; installed panels refuse an unsigned release. Tell this checkout where it is:\n"
                   "  git config owohost.signKeyFile /path/to/release.key")
    key = Path(name).expanduser()
    if not key.is_file():
        raise Stop(f"The signing key {key} does not exist.")
    if ROOT in key.resolve().parents:
        raise Stop("The signing key is inside the repository. Move it out.")
    return key


def signed(folder):
    """Whether the checksum list carries the signature of a key that panels trust."""
    source = (ROOT / "internal/update/verify.go").read_text(encoding="utf-8")
    keys = re.findall(r'"([A-Za-z0-9+/]{43}=)"', source)
    with tempfile.TemporaryDirectory() as tmp:
        signature, public = Path(tmp) / "sig", Path(tmp) / "key.der"
        signature.write_bytes(base64.b64decode((folder / "SHA256SUMS.txt.sig").read_text()))
        for key in keys:
            public.write_bytes(bytes.fromhex("302a300506032b6570032100") + base64.b64decode(key))
            if subprocess.run(["openssl", "pkeyutl", "-verify", "-pubin", "-keyform", "DER", "-inkey", public, "-rawin",
                               "-in", folder / "SHA256SUMS.txt", "-sigfile", signature], capture_output=True).returncode == 0:
                return True
    return False


def names(version):
    return [f"owo-host-{version}-linux-x64.tar.gz", f"owo-host-{version}-windows-x64.zip", "SHA256SUMS.txt", "SHA256SUMS.txt.sig"]


def intact(folder, version):
    """Stops unless the folder holds the complete, signed release."""
    if absent := [n for n in names(version) if not (folder / n).is_file()]:
        raise Stop(f"{folder} lacks {', '.join(absent)}. Run `build` first.")
    sums = {n: digest for digest, n in (line.split() for line in (folder / "SHA256SUMS.txt").read_text().splitlines())}
    for archive in names(version)[:2]:
        if hashlib.sha256((folder / archive).read_bytes()).hexdigest() != sums.get(archive):
            raise Stop(f"{archive} does not match SHA256SUMS.txt.")
    if not signed(folder):
        raise Stop("SHA256SUMS.txt is not signed with a key that installed panels trust.")


# --- Steps ----------------------------------------------------------------------------------------

def status(_):
    fetch()
    on_main(clean=False)
    last = last_tag()
    print("Last release:", last)
    print("Behind GitHub:", out("git", "rev-list", "--count", "HEAD..origin/main"), "commits")
    print("Commits to push:", *(outgoing() or ["none"]), sep="\n  ")
    print("Uncommitted:", *(out("git", "status", "--short").splitlines() or ["nothing"]), sep="\n  ")
    bodies = sections(CHANGELOGS.get)
    for name, body in bodies.items():
        print(f"\n{name}, {CHANGELOGS[name]}:\n{body or '(empty)'}")
    if body := bodies["docs/CHANGELOG.md"]:
        subjects = out("git", "log", "--format=%s%n%b", f"{last}..HEAD", ok=True)
        breaking = bool(re.search(r"^\w+(\([^)]*\))?!:|^BREAKING CHANGE:", subjects, re.M))
        print("\nNext version:", next_version(last, body, breaking))
    try:
        print("Signing key:", signing_key())
    except Stop as reason:
        print("Signing key:", reason)
    print("GitHub login:", "ok" if out("gh", "auth", "status", ok=True) else "missing, run `gh auth login`")


def free_ports():
    """Two neighbouring free ports: the panel and its mock vmrest."""
    for port in range(8940, 8990, 2):
        try:
            for p in (port, port + 1):
                with socket.socket() as s:
                    s.bind(("127.0.0.1", p))
            return port
        except OSError:
            continue
    raise Stop("No free port for the test panel between 8940 and 8990.")


def browser_env():
    env = dict(os.environ)
    if not env.get("CHROMIUM_PATH"):
        for name in ("google-chrome", "chromium", "chromium-browser"):
            if path := shutil.which(name):
                env["CHROMIUM_PATH"] = path
                break
    return env


class Gate:
    """Runs the checks and keeps each one's log. Results are printed as they come."""

    def __init__(self, logs):
        self.logs, self.failed, self.lock = logs, [], threading.Lock()

    def run(self, name, *args, env=None, limit=600, quiet=False):
        start, log = time.monotonic(), self.logs / f"{name}.log"
        with log.open("w", encoding="utf-8") as f:
            try:
                code = subprocess.run(args, cwd=ROOT, env=env, stdout=f, stderr=subprocess.STDOUT, timeout=limit).returncode
            except subprocess.TimeoutExpired:
                code = f"over {limit} s"
        text = log.read_text(encoding="utf-8", errors="replace")
        bad = code or (quiet and text.strip())
        with self.lock:
            print(f"{'FAIL' if bad else 'ok  '} {name} ({time.monotonic() - start:.0f} s)", flush=True)
            if bad:
                self.failed.append(name)
                print("     " + "\n     ".join(text.strip().splitlines()[-12:]), flush=True)
        return not bad


def with_panel(gate, tests, env, *mode):
    """Runs the tests that expect a panel, one after another, against one of their own."""
    if not tests:
        return
    port = free_ports()
    panel = subprocess.Popen(["node", "web/tests/devpanel.mjs", str(port), *mode], cwd=ROOT, stdin=subprocess.DEVNULL,
                             stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
    try:
        for _ in range(40):
            with socket.socket() as s:
                if s.connect_ex(("127.0.0.1", port)) == 0:
                    break
            time.sleep(0.25)
        for test in tests:
            gate.run(test, "node", f"web/tests/{test}.mjs", env=env | {"OWOHOST_TEST_URL": f"http://127.0.0.1:{port}"}, limit=180)
    finally:
        panel.terminate()
        panel.wait(10)


def lanes(tests, count):
    """Splits tests that start their own panel over lanes; tests with a port in common share one."""
    groups = []
    for test in tests:
        ports = set(re.findall(r"\b8[789]\d\d\b", (ROOT / f"web/tests/{test}.mjs").read_text(encoding="utf-8")))
        shared = [g for g in groups if g[1] & ports]
        groups = [g for g in groups if g not in shared]
        groups.append((sum((g[0] for g in shared), []) + [test], ports.union(*(g[1] for g in shared))))
    result = [[] for _ in range(count)]
    for group, _ in sorted(groups, key=lambda g: -len(g[0])):
        min(result, key=len).extend(group)
    return result


def check(args):
    """The gate from CLAUDE.md plus the vulnerability checks a release needs."""
    known = sorted(p.stem for p in (ROOT / "web/tests").glob("*.mjs") if p.stem not in SHARED)
    if unknown := set(args.tests) - set(known):
        raise Stop("No such browser test: " + ", ".join(sorted(unknown)))
    tests = args.tests or known
    if out("node", "-p", "!!process.features.typescript") != "true":
        for test in TYPESCRIPT & set(tests):
            print("skip", test, "(this Node cannot read TypeScript)")
        tests = [t for t in tests if t not in TYPESCRIPT]
    logs = Path(tempfile.mkdtemp(prefix="owohost-gate-"))
    gate, suffix = Gate(logs), ".exe" if os.name == "nt" else ""
    npm = shutil.which("npm.cmd" if os.name == "nt" else "npm")
    # The programs contain the page, so it is built before anything compiles them.
    if not (gate.run("web build", npm, "--prefix", "web", "run", "build")
            and gate.run("build owohost", "go", "build", "-o", f"bin/owohost{suffix}", "./cmd/owohost")
            and gate.run("build mock-vmrest", "go", "build", "-o", f"bin/mock-vmrest{suffix}", "./cmd/mock-vmrest")):
        raise Stop(f"The build failed; the browser tests did not run. Logs: {logs}")

    def go():
        gate.run("gofmt", "gofmt", "-l", "cmd", "internal", "deploy", quiet=True)
        gate.run("go vet", "go", "vet", "./...")
        gate.run("go vet windows", "go", "vet", "./...", env=dict(os.environ, GOOS="windows"))
        gate.run("go test", "go", "test", "./...")
        gate.run("govulncheck", "go", "run", GOVULNCHECK, "./...")
        gate.run("npm audit", npm, "--prefix", "web", "audit")
        gate.run("release script", sys.executable, "-m", "unittest", "scripts/release_test.py")

    env = browser_env()
    session = [t for t in tests if "session.mjs" in (ROOT / f"web/tests/{t}.mjs").read_text(encoding="utf-8")]
    own = [t for t in tests if t not in session]

    def panels():  # overview expects a panel without VMware
        with_panel(gate, [t for t in session if t == "overview"], env, "none")
        with_panel(gate, [t for t in session if t != "overview"], env)

    jobs = [go, panels]
    jobs += [lambda lane=lane: [gate.run(t, "node", f"web/tests/{t}.mjs", env=env, limit=180) for t in lane] for lane in lanes(own, 2)]
    with ThreadPoolExecutor(4) as pool:
        for job in [pool.submit(j) for j in jobs]:
            job.result()
    if gate.failed:
        raise Stop(f"Failed: {', '.join(gate.failed)}. Logs: {logs}")
    shutil.rmtree(logs)
    print("The gate passed.")


def prepare(args):
    version = args.version
    fetch()
    on_main()
    if number(version) <= number(last_tag()):
        raise Stop(f"{version} is not newer than {last_tag()}.")
    if out("git", "rev-list", "--count", "HEAD..origin/main") != "0":
        raise Stop("GitHub has commits this checkout lacks. Pull them first.")
    bodies = sections(CHANGELOGS.get)
    if empty := [n for n, body in bodies.items() if not body]:
        raise Stop("Nothing is listed as unreleased in " + " and ".join(empty) + ".")
    english, chinese = bodies.values()
    if shape(english) != shape(chinese):
        raise Stop("The two changelogs do not list the same number of entries under each heading.")
    today = datetime.date.today().isoformat()
    for name, heading in CHANGELOGS.items():
        file = ROOT / name
        text = file.read_text(encoding="utf-8")
        file.write_text(text.replace(f"## {heading}\n", f"## {version} — {today}\n", 1), encoding="utf-8", newline="\n")
    out("git", "commit", "--quiet", "-m", f"docs: release {version}", "--", *CHANGELOGS)
    print("Committed", out("git", "log", "-1", "--format=%h %s"))


def build(_):
    on_main()
    version, key = head_version(), signing_key()
    folder = RELEASES / version
    (folder / "COMMIT").unlink(missing_ok=True)
    package_release.main(key)
    intact(folder, version)
    archive = folder / names(version)[os.name == "nt"]
    done = subprocess.run([sys.executable, "scripts/check_release.py", archive], cwd=ROOT, text=True, capture_output=True, encoding="utf-8")
    if done.returncode:
        raise Stop("The archive does not work:\n" + (done.stdout + done.stderr)[-3000:])
    on_main()  # building must not have changed the sources
    (folder / "COMMIT").write_text(out("git", "rev-parse", "HEAD") + "\n")
    print(f"{version} is packaged, signed and checked: {folder}")


def publish(args):
    on_main()
    version, head = head_version(), out("git", "rev-parse", "HEAD")
    folder = RELEASES / version
    if args.yes != version:
        raise Stop(f"This publishes {version}. Confirm it with: publish --yes {version}")
    intact(folder, version)
    if not (folder / "COMMIT").is_file() or (folder / "COMMIT").read_text().strip() != head:
        raise Stop("The archives were not built from HEAD. Run `build` again.")
    fetch()
    if out("git", "rev-list", "--count", "HEAD..origin/main") != "0":
        raise Stop("GitHub has commits this checkout lacks. Nothing was pushed.")
    refuse_attribution()
    local = out("git", "rev-parse", "--verify", "--quiet", f"{version}^{{commit}}", ok=True)
    if {local, remote_commit(version)} - {"", head}:
        raise Stop(f"The tag {version} exists and points to another commit.")
    if not local:
        out("git", "tag", "-a", version, "-m", f"OwO! Host {version}")
    out("git", "push", "--atomic", "origin", "main", f"refs/tags/{version}")
    print("Pushed main and", version)

    repo, state = ["--repo", slug()], released(version)
    if state is None:
        # A draft stays invisible to panels until every file is there.
        body = section((ROOT / "docs/CHANGELOG.md").read_text(encoding="utf-8"), version)
        with tempfile.TemporaryDirectory() as tmp:
            notes = Path(tmp) / "notes.md"
            notes.write_text(body + "\n", encoding="utf-8")
            out("gh", "release", "create", version, *repo, "--verify-tag", "--draft", "--title", f"OwO! Host {version}", "--notes-file", str(notes))
    if state is None or state["isDraft"]:
        out("gh", "release", "upload", version, *repo, "--clobber", *(str(folder / n) for n in names(version)))
        out("gh", "release", "edit", version, *repo, "--draft=false", "--latest")
    compare(version)


def verify(_):
    compare(last_tag())


def compare(version):
    state = released(version)
    if not state or state["isDraft"]:
        raise Stop(f"{version} is not published.")
    commit = out("git", "rev-parse", f"{version}^{{commit}}")
    if remote_commit(version) != commit:
        raise Stop(f"The tag {version} on GitHub points to another commit.")
    with tempfile.TemporaryDirectory() as tmp:
        out("gh", "release", "download", version, "--repo", slug(), "--dir", tmp)
        intact(Path(tmp), version)
        local = RELEASES / version / "SHA256SUMS.txt"
        if local.is_file() and local.read_bytes() != (Path(tmp) / local.name).read_bytes():
            raise Stop("The published files differ from the ones built here.")
    print(f"{version} is published, complete and signed: {state['url']}")


def main():
    global key_variable
    key_variable = package_release.take_key()  # before any step starts another program
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    steps = parser.add_subparsers(required=True, metavar="STEP")
    for step in (status, check, prepare, build, publish, verify):
        sub = steps.add_parser(step.__name__)
        sub.set_defaults(step=step)
        if step is check:
            sub.add_argument("tests", nargs="*")
        if step is prepare:
            sub.add_argument("version")
        if step is publish:
            sub.add_argument("--yes", metavar="VERSION", default="")
    args = parser.parse_args()
    try:
        args.step(args)
    except (Stop, subprocess.CalledProcessError) as reason:
        sys.exit(f"Stopped: {reason}")


if __name__ == "__main__":
    main()
