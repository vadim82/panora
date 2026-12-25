"""Linux playback stress test. The command runs only the disposable dev-service."""

import http.client
import json
import os
from pathlib import Path
import socket
import struct
import subprocess
import tempfile
import time
import zlib


def chunk(kind, data):
    return struct.pack(">I", len(data)) + kind + data + struct.pack(">I", zlib.crc32(kind + data))


def fixtures(folder):
    header = struct.pack(">IIBBBBB", 1280, 800, 8, 2, 0, 0, 0)
    for i in range(40):
        row = b"\0" + bytes((40, 100, 150 + i)) * 1280
        image = chunk(b"IHDR", header) + chunk(b"IDAT", zlib.compress(row * 800))
        (folder / f"{i:02}.png").write_bytes(b"\x89PNG\r\n\x1a\n" + image + chunk(b"IEND", b""))


def request(path, endpoint, method="GET"):
    # History and lookahead can briefly contend. Never retry a lost response.
    for delay in (0, .01, .03, .1, .3):
        if delay:
            time.sleep(delay)
        status, body = exchange(path, endpoint, method)
        if status == 200:
            return body
        if status != 409 or body.get("error", {}).get("code") != "busy":
            raise RuntimeError(f"{endpoint}: HTTP {status}")
    raise RuntimeError(f"{endpoint}: busy after retries")


def exchange(path, endpoint, method):
    client = http.client.HTTPConnection("localhost", timeout=15)
    try:
        client.sock = socket.socket(socket.AF_UNIX)
        client.sock.settimeout(15)
        client.sock.connect(path)
        client.request(method, "/v1/" + endpoint)
        response = client.getresponse()
        return response.status, json.loads(response.read(3 << 20))
    finally:
        client.close()


def memory(pid):
    values = {}
    for line in Path(f"/proc/{pid}/status").read_text().splitlines():
        field, _, value = line.partition(":")
        if field in ("VmRSS", "VmHWM"):
            values[field] = int(value.split()[0])
    return values["VmRSS"], values["VmHWM"]


def workload(path, pids, rounds=10, steps=500, period=0):
    """Use a dedicated, paused fixture service. Every iteration changes playback."""
    initial = request(path, "status")
    if not initial["paused"] or request(path, "cache")["effective"]["max_images"] != 20:
        raise RuntimeError("Expected paused service with the default 20-image budget")
    action = "actions/next/for-instance?instance=" + initial["instance_id"]
    start = time.monotonic()
    seen = set()
    print("seconds,phase,next,distinct,images,bytes," +
          ",".join(f"{name}_rss_kib,{name}_peak_kib" for name in pids))

    def sample(phase, count):
        cache = request(path, "cache")["usage"]
        if cache["state"] != "within_budget":
            raise RuntimeError(cache["state"])
        print(round(time.monotonic() - start, 2), phase, count, len(seen),
              cache["images"], cache["bytes"],
              *(v for pid in pids.values() for v in memory(pid)), sep=",", flush=True)

    sample("start", 0)
    for n in range(1, rounds * steps + 1):
        before = time.monotonic()
        status = request(path, action, "POST")
        page = request(path, "history?limit=10")
        image = status["current"]["image_id"]
        if page["current_id"] != status["current"]["id"] or page["entries"][0]["image_id"] != image:
            raise RuntimeError("History and Next disagree")
        if page.get("next_before"):
            older = request(path, "history?limit=10&before=" + page["next_before"])
            if not older["entries"]:
                raise RuntimeError("Missing second History page")
        seen.add(image)
        for _ in range(3):
            if not request(path, f"images/{image}/preview")["available"]:
                raise RuntimeError("Current preview unavailable")
        remaining = period - (time.monotonic() - before)
        if remaining > 0:
            time.sleep(remaining)
        if n % min(steps, 10) == 0:
            sample(f"block{1 + (n - 1) // steps}", n)
    for _ in range(6):
        time.sleep(10)
        sample("idle", n)
    if len(seen) <= 20:
        raise RuntimeError("Too few distinct images to exercise eviction")


def main():
    with tempfile.TemporaryDirectory(prefix="panora-fixture-") as folder:
        fixtures(Path(folder))
        with tempfile.TemporaryFile() as log, subprocess.Popen(
            ["build/dev-service", "--images", folder], stdout=log
        ) as service:
            try:
                for _ in range(150):
                    if service.poll() is not None:
                        raise RuntimeError("dev-service exited during startup")
                    banner = os.pread(log.fileno(), 4096, 0).decode()
                    paths = [s[8:] for s in banner.splitlines() if s.startswith("Socket: ")]
                    if paths and Path(paths[0]).is_socket():
                        break
                    time.sleep(0.1)
                else:
                    raise RuntimeError("dev-service did not start")
                workload(paths[0], {"service": service.pid})
            finally:
                service.terminate()
                try:
                    service.wait(timeout=10)
                except subprocess.TimeoutExpired:
                    service.kill()
                    raise


if __name__ == "__main__":
    main()
