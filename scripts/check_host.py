"""Check a running OwO! Host on the same host, with VMware unconfigured."""
import ctypes
import json
import os
import platform
import shutil
import socket
import sys
import time
from contextlib import ExitStack
from urllib.request import urlopen


def event(stream):
    for line in stream:
        if line.startswith(b"data: "):
            return json.loads(line[6:])
    raise RuntimeError("event stream ended")


def memory_total():
    if os.name == "nt":
        class MemoryStatus(ctypes.Structure):
            _fields_ = [("length", ctypes.c_uint32), ("load", ctypes.c_uint32)] + [
                (key, ctypes.c_uint64) for key in ("total", "available", "page", "free_page", "virt", "free_virt", "extended")
            ]
        info = MemoryStatus()
        info.length = ctypes.sizeof(info)
        assert ctypes.windll.kernel32.GlobalMemoryStatusEx(ctypes.byref(info))
        return info.total
    with open("/proc/meminfo") as source:
        return int(next(line.split()[1] for line in source if line.startswith("MemTotal:"))) * 1024


base = sys.argv[1]
with urlopen(base + "/api/v1/inventory", timeout=5) as response:
    assert json.load(response)["status"] == "unconfigured"

with ExitStack() as stack:
    def subscribe():
        response = stack.enter_context(urlopen(base + "/api/v1/host/events", timeout=8))
        assert response.headers.get_content_type() == "text/event-stream"
        return response

    a, b = subscribe(), subscribe()
    first = event(a)
    boot = first["host"]
    assert boot["name"].lower() == socket.gethostname().lower()
    assert boot["os"] == platform.system().lower()
    assert boot["cores"] == os.cpu_count()
    disk_time = first["storage"]["at"]
    found_shared = False
    deadline = time.monotonic() + 24
    while time.monotonic() < deadline:
        view = event(a)
        other = event(b)
        point = view["history"][-1]
        if other["history"] and other["history"][-1] in view["history"]:
            found_shared = True
        if found_shared and view["storage"]["at"] != disk_time:
            break
    assert found_shared and view["storage"]["at"] != disk_time
    assert 0 <= point["cpu"] <= 100
    assert point["memory"]["total"] == memory_total()
    assert 0 < point["memory"]["available"] <= memory_total()
    target = os.environ.get("SystemDrive", "/") if os.name == "nt" else "/"
    volume = next(v for v in view["storage"]["volumes"] if v["path"].rstrip("\\/") == target.rstrip("\\/"))
    usage = shutil.disk_usage(target + ("/" if os.name == "nt" else ""))
    assert volume["capacity"]["total"] == usage.total
    assert abs(volume["capacity"]["free"] - usage.free) < 256 * 1024**2
    assert set(point["rates"]) <= {link["name"] for link in view["interfaces"]}
    assert point["rates"] and all(min(rate.values()) >= 0 for rate in point["rates"].values())
    names = {name for _, name in socket.if_nameindex()}
    if os.name != "nt":
        assert {link["name"] for link in view["interfaces"]} == names
    a.close()
    stamp = point["at"]
    time.sleep(2.2)
    restored = event(subscribe())["history"]
    assert restored[-1]["at"] > stamp and any(p["at"] == stamp for p in restored)
    print(boot["os"], "source=none, native memory/disk, CPU, interfaces, shared streams, disk refresh and reconnect OK")

