"""Run a built Linux dashboard against a private USB device tree."""
import json
from pathlib import Path
import socket
import subprocess
import sys
import tempfile
import time
from urllib.request import urlopen


def wait_group(stream, predicate):
    deadline = time.monotonic() + 15
    for line in stream:
        if line.startswith(b"data: "):
            group = json.loads(line[6:])["usb"]
            if predicate(group):
                return group
        if time.monotonic() >= deadline:
            break
    raise AssertionError("USB update did not arrive")


def check(binary, root):
    bus = root / "usb" / "devices"
    bus.mkdir(parents=True)
    (root / "pci" / "devices").mkdir(parents=True)
    with socket.socket() as sock:
        sock.bind(("127.0.0.1", 0))
        port = sock.getsockname()[1]
    # Only the child sees the replacement /sys/bus. The dashboard reads it without capabilities.
    child = subprocess.Popen([
        "unshare", "--user", "--map-root-user", "--mount", "--propagation", "private",
        "sh", "-ec", 'mount --bind "$1" /sys/bus && exec setpriv --bounding-set=-all "$2" -port "$3"',
        "check-devices", str(root), str(binary), str(port),
    ])
    try:
        for _ in range(50):
            assert child.poll() is None, "private mount namespace could not start"
            try:
                stream = urlopen(f"http://127.0.0.1:{port}/api/v1/devices/events", timeout=10)
                break
            except OSError:
                time.sleep(0.1)
        else:
            raise RuntimeError("dashboard did not start")
        with stream:
            wait_group(stream, lambda g: g["status"] == "ready" and not g["rows"])
            staged = root / "staged"
            staged.mkdir()
            (staged / "idVendor").write_text("ffff")
            (staged / "idProduct").write_text("fffe")
            device = bus / "1-1"
            staged.rename(device)
            added = wait_group(stream, lambda g: len(g["rows"]) == 1)
            assert added["rows"][0]["id"] == "1-1" and added["rows"][0]["productId"] == "FFFE"
            (device / "product").write_text("fixture")
            (device / "product").chmod(0)
            wait_group(stream, lambda g: g["status"] == "partial" and g["rows"][0]["permission"])
            bus.chmod(0)
            try:
                stale = wait_group(stream, lambda g: g["status"] == "denied")
                assert len(stale["rows"]) == 1
            finally:
                bus.chmod(0o755)
            device.rename(staged)
            wait_group(stream, lambda g: g["status"] == "ready" and not g["rows"])
            print("Private sysfs -> Linux collector -> SSE: add, partial access, denial, recovery and removal passed.")
    finally:
        child.terminate()
        child.wait(timeout=10)


if __name__ == "__main__":
    with tempfile.TemporaryDirectory() as temp:
        check(Path(sys.argv[1]).resolve(), Path(temp))
