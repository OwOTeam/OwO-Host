"""Check an archive on its target OS. Optional trailing command tests the live mock UI.

The panel hides behind its login entry and asks for an account of this host. On Linux a stand-in for
the root helper answers the sign-in on a Unix socket (user check, any password given here), so the
data can be read; on Windows signing in needs a real account, so only the entry and the refusals are
checked there."""
import hashlib
from http.cookiejar import CookieJar
from http.server import BaseHTTPRequestHandler
import json
import os
from pathlib import Path
import platform
import re
import socket
import socketserver
import subprocess
import sys
import tarfile
import tempfile
import threading
import time
from contextlib import contextmanager
from urllib.error import HTTPError
from urllib.request import HTTPCookieProcessor, Request, build_opener
import zipfile

ENTRY = "release-check"
USER, PASSWORD = "check", "check-password"
browser = build_opener(HTTPCookieProcessor(CookieJar()))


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


def read(base, path, body=None):
    request = Request(base + path, data=body, method="POST" if body is not None else "GET")
    with browser.open(request, timeout=3) as response:
        return response.read()


def status(base, path):
    try:
        with browser.open(base + path, timeout=3) as response:
            return response.status
    except HTTPError as error:
        return error.code
    except OSError:
        return 0  # not listening yet


@contextmanager
def sign_in_helper(path):
    """Answers the panel's sign-in questions like owohost-admin does, for one account in sudo."""
    account = json.dumps({"name": USER, "uid": 1000, "groups": [USER, "sudo"], "super": True}).encode()

    class Handler(BaseHTTPRequestHandler):
        def log_message(self, *args):
            pass

        def answer(self, code, body):
            self.send_response(code)
            self.send_header("Content-Type", "application/json")
            self.end_headers()
            self.wfile.write(body)

        def do_POST(self):
            given = json.loads(self.rfile.read(int(self.headers["Content-Length"])))
            ok = self.path == "/v1/auth/verify" and given == {"user": USER, "password": PASSWORD}
            self.answer(200, account) if ok else self.answer(401, b'{"error":"wrongPassword"}')

        def do_GET(self):
            if self.path == "/v1/auth/users/" + USER:
                return self.answer(200, account)
            self.send_response(404)
            self.end_headers()

        def address_string(self):
            return "helper"

    server = socketserver.UnixStreamServer(path, Handler)
    threading.Thread(target=server.serve_forever, daemon=True).start()
    try:
        yield
    finally:
        server.shutdown()
        server.server_close()
        os.unlink(path)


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
        # A fresh data directory, so a panel already installed on this machine does not interfere,
        # with a known login entry.
        data = root / "data"
        data.mkdir()
        (data / "entry.json").write_text(json.dumps({"path": ENTRY, "key": "release-check-key"}))
        helper = str(root / "helper.sock")
        args = ["-port", http, "-listen", "127.0.0.1", "-data", str(data), "-admin-socket", helper]
        with serve(app, work, *args) as proc:
            deadline = time.monotonic() + 35
            while status(base, "/") != 404:
                if proc.poll() is not None or time.monotonic() > deadline:
                    raise RuntimeError("the panel did not start")
                time.sleep(0.25)
            assert status(base, "/api/v1/session") == 404, "without the entry everything is 404"
            assert status(base, "/" + ENTRY) == 200, "the entry leads to the login page"
            assert status(base, "/api/v1/host") == 401, "the API needs a login"
            if os.name == "nt":
                print("Cold start OK: windows; entry, login page and refusals (signing in needs a real account)", flush=True)
                return
        with sign_in_helper(helper), serve(app, work, *args) as proc:
            wait_json(base, "/api/v1/session", lambda s: True, proc)
            read(base, "/api/v1/login", json.dumps({"user": USER, "password": PASSWORD}).encode())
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
        with sign_in_helper(helper), serve(mock, work, "-scenario", "cycle", "-port", vmport), serve(
            app, work, "-source", "mock", *args, "-endpoint", "http://127.0.0.1:" + vmport
        ) as proc:
            wait_json(base, "/api/v1/session", lambda s: True, proc)
            read(base, "/api/v1/login", json.dumps({"user": USER, "password": PASSWORD}).encode())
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
