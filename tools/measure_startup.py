"""Time a single instrumented Panora launch in the disposable Linux guest."""

import argparse
import json
from pathlib import Path
import subprocess
import time


def measure(profile):
    binary = Path("/usr/bin/panora-ui")
    if b"window.go.main.Client.StartupProbe(name)" not in binary.read_bytes():
        raise SystemExit("Refusing to launch an uninstrumented Panora client")
    start = time.monotonic_ns()
    result = subprocess.run(
        [binary], check=True, stdout=subprocess.PIPE,
        text=True, timeout=25,
    )
    phases = {}
    for line in result.stdout.splitlines():
        if line.startswith("PANORA "):
            _, event, stamp = line.split()
            phases.setdefault(event, []).append(round((int(stamp) - start) / 1e6, 2))
    print(json.dumps(phases), flush=True)
    required = {"startup", "module", "service", "status", "config"}
    required |= {"empty"} if profile == "empty" else {"controls", "preview"}
    if required - phases.keys():
        raise RuntimeError(f"missing events: {sorted(required - phases.keys())}")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("profile", choices=["empty", "populated"])
    measure(parser.parse_args().profile)
