"""Check an archive on its target OS. Optional trailing command tests the live mock UI."""
import hashlib
import json
import os
from pathlib import Path
import platform
import re
import socket
import subprocess
import sys
import tarfile
import tempfile
import time
from contextlib import contextmanager
from urllib.request import urlopen
import zipfile


def expand(archive, dest):
    sums = (archive.parent / "SHA256SUMS.txt").read_text().splitlines()
    expected = {name: digest for digest, name in (line.split() for line in sums)}
    assert hashlib.sha256(archive.read_bytes()).hexdigest() == expected[archive.name]
    if os.name == "nt":
        with zipfile.ZipFile(archive) as src:
            src.extractall(dest)
    else:
        with tarfile.open(archive) as src:
            src.extractall(dest, filter="data")
    folder, = dest.iterdir()
    return folder


def port():
    with socket.socket() as sock:
        sock.bind(("127.0.0.1", 0))
        return str(sock.getsockname()[1])


@contextmanager
def serve(binary, work, *args):
    env = {k: v for k, v in os.environ.items() if not k.startswith("OWOHOST_")}
    env["PATH"] = ""
    with subprocess.Popen([str(binary), *args], cwd=work, env=env) as proc:
        try:
            yield proc
        finally:
            proc.terminate()
            proc.wait(timeout=10)


def read(base, path):
    with urlopen(base + path, timeout=3) as response:
        return response.read()


def wait_json(base, path, predicate, proc):
    deadline = time.monotonic() + 35
    while time.monotonic() < deadline:
        if proc.poll() is not None:
            raise RuntimeError(f"server exited with {proc.returncode}")
        try:
            value = json.loads(read(base, path))
            if predicate(value):
                return value
        except OSError:
            pass
        time.sleep(0.25)
    raise RuntimeError("timeout waiting for " + path)


def verify(archive, browser_command):
    with tempfile.TemporaryDirectory() as tmp:
        root = Path(tmp)
        unpack = root / "release"
        unpack.mkdir()
        folder = expand(archive, unpack)
        work = root / "empty"
        work.mkdir()
        suffix = ".exe" if os.name == "nt" else ""
        app = folder / ("owohost" + suffix)
        mock = folder / ("mock-vmrest" + suffix)
        http = port()
        base = "http://127.0.0.1:" + http
        # A fresh data directory, so a panel already installed on this machine (with its password) does not interfere.
        data = str(root / "data")
        with serve(app, work, "-port", http, "-data", data) as proc:
            host = wait_json(base, "/api/v1/host", lambda s: s["history"] and s["history"][-1]["cpu"] is not None and s["storage"], proc)
            assert host["host"]["os"] == platform.system().lower() and host["host"]["arch"] == "amd64"
            assert host["history"][-1]["memory"]["total"] > 0
            assert host["storage"]["volumes"]
            inventory = json.loads(read(base, "/api/v1/inventory"))
            assert inventory["source"] == "none" and inventory["status"] == "unconfigured"
            wait_json(base, "/api/v1/devices", lambda s: s["pci"]["status"] != "loading", proc)
            for path in ("/", "/devices", "/vms"):
                html = read(base, path).decode()
                assets = re.findall(r'(?:src|href)="(/assets/[^"]+)"', html)
                assert any(p.endswith(".js") for p in assets) and any(p.endswith(".css") for p in assets)
                assert all(len(read(base, asset)) > 0 for asset in assets)
            print("Cold start OK:", host["host"]["os"], "source=none; host, devices, VM inventory and embedded assets", flush=True)

        vmport = port()
        with serve(mock, work, "-scenario", "cycle", "-port", vmport), serve(
            app, work, "-source", "mock", "-port", http, "-data", data, "-endpoint", "http://127.0.0.1:" + vmport
        ) as proc:
            route = "/api/v1/inventory"
            snap = wait_json(base, route, lambda s: s["status"] == "connected", proc)
            assert snap["source"] == "mock"
            states = {row["name"]: row["power"] for row in snap["vms"]}
            assert set(states) == {"Atlas Linux", "Windows Studio", "Debian Lab"}
            assert states["Windows Studio"] == "poweredOff" and states["Debian Lab"] == "suspended"
            target = {"poweredOn": "poweredOff", "poweredOff": "poweredOn"}[states["Atlas Linux"]]
            wait_json(base, route, lambda s: any(r["name"] == "Atlas Linux" and r["power"] == target for r in s["vms"]), proc)
            print("Mock OK:", states, "Atlas Linux ->", target, flush=True)
            if browser_command:
                subprocess.run(browser_command, env=dict(os.environ, OWOHOST_TEST_URL=base), check=True)


if __name__ == "__main__":
    verify(Path(sys.argv[1]).resolve(), sys.argv[2:])
