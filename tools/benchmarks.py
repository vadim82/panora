"""Run from the checkout root under mise. See docs/benchmarks.md."""

import json
import os
from statistics import median
import subprocess


def measure(package, pattern, count=6):
    output = subprocess.check_output(
        ["go", "test", "-p", "1", "-cpu", "1", "-run", "^$", "-bench", pattern,
         "-benchmem", "-benchtime=1x", f"-count={count}", "./internal/" + package],
        text=True, timeout=180,
    )
    samples = []
    for line in output.splitlines():
        if line.startswith("Benchmark"):
            _name, iterations, ns, unit, size, b, allocs, a = line.split()
            if (iterations, unit, b, a) != ("1", "ns/op", "B/op", "allocs/op"):
                raise ValueError(line)
            samples.append([float(ns) / 1e6, int(size), int(allocs)])
    if len(samples) != count:
        raise ValueError(output)
    return samples


def trial():
    rows = {}
    for name, package, pattern in [
        ("Traversal", "sources/local", "^BenchmarkLocalPages$/^10000$/^scan$"),
        ("Selection", "catalog", "^BenchmarkSelectionPool$/^10000$/^selection$"),
        ("History", "playback", "^BenchmarkHistory$/^page$"),
    ]:
        first, *warm = measure(package, pattern)
        rows[name + " first"] = [first]
        rows[name + " warm"] = warm
    rows["Stage + preview"] = measure("cache", "^BenchmarkWideWallpaperPreview$/^stage-and-read$", 1)
    rows["Cached preview"] = measure("cache", "^BenchmarkWideWallpaperPreview$/^repeated$", 5)
    output = subprocess.check_output(
        ["corepack", "pnpm", "exec", "vitest", "run", "performance.test.tsx",
         "--reporter", "verbose", "--silent=false"],
        cwd="ui", env={**os.environ, "PANORA_BENCH": "1", "NO_COLOR": "1"},
        text=True, timeout=120,
    )
    [sample] = [json.loads(line.removeprefix("PANORA_BENCH "))
                for line in output.splitlines() if line.startswith("PANORA_BENCH ")]
    rows["Mount"] = [[sum(sample["commits"])]]
    rows["Poll"] = [[ms] for ms in sample["polls"]]
    return rows


if __name__ == "__main__":
    samples = []
    for _ in range(5):
        samples.append(trial())
        print(json.dumps(samples[-1]), flush=True)
    for name in samples[0]:
        columns = list(zip(*(row for sample in samples for row in sample[name]), strict=True))
        times = columns[0]
        print(name, len(times), f"{min(times):.3f}/{median(times):.3f}/{max(times):.3f}",
              *(median(c) for c in columns[1:]))
