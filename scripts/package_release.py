"""Build the two portable release archives from the locked web dependencies."""
import hashlib
import os
from pathlib import Path
import re
import shutil
import subprocess
import tarfile
import tempfile
import zipfile

ROOT = Path(__file__).resolve().parents[1]
OUT = ROOT / "bin" / "releases"
TOOLCHAIN = "go1.27.5"
KEY_VARIABLE = "OWOHOST_SIGN_KEY_FILE"


def run(*args, env=None, capture=False):
    return subprocess.run(args, cwd=ROOT, env=env, check=True, text=True,
                          stdout=subprocess.PIPE if capture else None).stdout


def notices(env):
    dirs = run("go", "list", "-deps", "-f", "{{with .Module}}{{.Dir}}{{end}}",
               "./cmd/owohost", "./cmd/owohostctl", "./cmd/mock-vmrest", env=env, capture=True)
    sources = {license_in(Path(p)) for p in dirs.splitlines() if p and Path(p) != ROOT}
    sources.add(Path(run("go", "env", "GOROOT", env=env, capture=True).strip()) / "LICENSE")
    # The npm packages bundled into the page. noVNC brings pako with it, and its notice points to
    # the MPL text in its docs folder.
    for package in ("react", "react-dom", "scheduler", "@xterm/xterm", "@xterm/addon-fit",
                    "@novnc/novnc", "@novnc/novnc/vendor/pako"):
        sources.add(license_in(ROOT / "web/node_modules" / package))
    sources.add(ROOT / "web/node_modules/@novnc/novnc/docs/LICENSE.MPL-2.0")
    return "\n\n".join(f"{label(p)}\n{p.read_text(encoding='utf-8')}" for p in sorted(sources))


def license_in(folder):
    """A package's licence file, named LICENSE, LICENSE.txt or LICENSE.md."""
    return next(f for f in (folder / n for n in ("LICENSE", "LICENSE.txt", "LICENSE.md")) if f.exists())


def label(license_file):
    """The package a LICENSE belongs to; scoped npm packages keep their scope, as @xterm/xterm."""
    folder = license_file.parent
    if folder.name == "docs":  # noVNC keeps its full licence texts there
        folder = folder.parent
    return f"{folder.parent.name}/{folder.name}" if folder.parent.name.startswith("@") else folder.name


def package(target, version, stage):
    name = f"owo-host-{version}-{target}-x64"
    folder = stage / name
    folder.mkdir()
    env = dict(os.environ, GOOS=target, GOARCH="amd64", GOAMD64="v1", CGO_ENABLED="0", GOTOOLCHAIN=TOOLCHAIN)
    suffix = ".exe" if target == "windows" else ""
    for cmd in ("owohost", "owohostctl", "mock-vmrest"):
        # The version lets the panel compare itself with the latest GitHub release.
        flags = {
            "owohost": ["-ldflags", f"-X owohost/internal/update.Version={version}"],
            "owohostctl": ["-ldflags", f"-X main.version={version}"],
        }.get(cmd, [])
        run("go", "build", "-mod=readonly", "-trimpath", "-buildvcs=false", *flags, "-o",
            str(folder / (cmd + suffix)), "./cmd/" + cmd, env=env)
    shutil.copyfile(ROOT / f"docs/PACKAGE-{target}.md", folder / "README.md")
    shutil.copyfile(ROOT / f"docs/PACKAGE-{target}.zh-CN.md", folder / "README.zh-CN.md")
    shutil.copyfile(ROOT / "LICENSE", folder / "LICENSE")
    if target == "linux":
        shutil.copytree(ROOT / "deploy/linux", folder / "deploy")
    (folder / "THIRD-PARTY.txt").write_text(notices(env), encoding="utf-8")
    if target == "windows":
        archive = stage / (name + ".zip")
        with zipfile.ZipFile(archive, "w", zipfile.ZIP_DEFLATED) as out:
            for file in sorted(f for f in folder.rglob("*") if f.is_file()):
                out.write(file, name + "/" + file.relative_to(folder).as_posix())
    else:
        archive = stage / (name + ".tar.gz")
        with tarfile.open(archive, "w:gz") as out:
            for file in sorted(f for f in folder.rglob("*") if f.is_file()):
                info = out.gettarinfo(str(file), name + "/" + file.relative_to(folder).as_posix())
                info.mode = 0o755 if file.suffix in ("", ".sh") else 0o644
                with file.open("rb") as src:
                    out.addfile(info, src)
    return archive


def take_key():
    """Where the signing key is, or None. Taken out of the environment, so that npm, the compiler and
    the other programs started from here do not inherit it; only the signing step is told."""
    return os.environ.pop(KEY_VARIABLE, None)


def main(key):
    version = re.search(r"^## (v[\w.-]+) —", (ROOT / "docs/CHANGELOG.md").read_text(encoding="utf-8"), re.M)[1]
    npm = shutil.which("npm.cmd" if os.name == "nt" else "npm")
    run(npm, "--prefix", "web", "ci")
    run(npm, "--prefix", "web", "run", "build")
    OUT.mkdir(parents=True, exist_ok=True)
    with tempfile.TemporaryDirectory(dir=OUT) as tmp:
        stage = Path(tmp)
        archives = [package(target, version, stage) for target in ("windows", "linux")]
        checksums = stage / "SHA256SUMS.txt"
        checksums.write_text("".join(f"{hashlib.sha256(p.read_bytes()).hexdigest()}  {p.name}\n" for p in archives), encoding="ascii", newline="\n")
        files = [*archives, checksums]
        # A signed checksum list is what lets installed panels update themselves.
        if key:
            run("go", "run", "./cmd/release-sign", "sign", "-key", str(key), "-in", str(checksums))
            files.append(checksums.with_name(checksums.name + ".sig"))
        else:
            print(f"WARNING: {KEY_VARIABLE} is not set; this release is unsigned and panels cannot update to it.")
        dest = OUT / version
        dest.mkdir(exist_ok=True)
        for file in files:
            file.replace(dest / file.name)
        print(dest)


if __name__ == "__main__":
    main(take_key())
