# Performance comparisons

Run these synthetic workloads from a clean checkout on each side of a
change. Record the commit (and harness commit if backported), OS, kernel,
CPU, memory, Go and Node versions and any competing work. Keep the hardware,
power policy, toolchain and fixture sizes fixed. For small differences,
alternate builds across trials, repeat on an idle machine and retain the
individual observations. A narrow gap in overlapping ranges is inconclusive.

## Isolated operations

After [development setup](../CONTRIBUTING.md#local-development), run from
the repository root with Python 3.11 or newer.

```sh
git rev-parse HEAD
git status --short
mise exec -- go version
mise exec -- node --version
mise exec -- python3 tools/benchmarks.py
```

The [runner](../tools/benchmarks.py) prints one JSON line per trial followed
by summaries. Go samples are milliseconds, bytes allocated and allocations
per operation. React samples are milliseconds only. Keep the JSON with the
trial record. A failed assertion or incomplete sample invalidates the run.

Five trials run serially, each with fresh processes and temporary data.
For traversal, selection and History, each Go command selects one leaf
benchmark with `-p 1 -cpu 1 -benchmem -benchtime=1x -count=6`. The parent
benchmark prepares one fixture. The first operation on it is cold and the
next five are warm. Setup already touches the filesystem and database.
No kernel caches are flushed. Go collects garbage between benchmark invocations.
The 25 warm samples share five fixtures.

| Workload | Fixture, scope and deterministic checks |
| --- | --- |
| [Traversal](../internal/sources/local/local_test.go) | Create 10,000 empty numbered JPEG paths in a single temporary directory. Each scan uses a new local provider scan and pages of 100. Check every ID in order. Excludes image decoding, child transport and catalog writes. |
| [Selection](../internal/catalog/selection_benchmark_test.go) | Insert 10,000 synthetic remote image memberships with dimensions and opaque references in SQLite. Project the selection pool and check row count. Excludes random choice and materialization. |
| [History](../internal/playback/history_test.go) | Accept ten entries from three generated 2×2 PNGs with a fake setter in a paused service. Read one full page. Check current ID, newest-first order, cached availability and unchanged dispatch count. Excludes thumbnails and socket transport. |
| [Preview](../internal/cache/preview_test.go) | Generate a patterned 5120×1440 quality-90 JPEG. Measure materialization and one preview from an empty cache once. In a separate process, stage the same synthetic image outside the timer and request five verified previews. Both operations must succeed. |
| [UI](../ui/frontend/src/test/performance.test.tsx) | Mount Now with 40 synthetic folders, a current image and a mock bridge in jsdom. Sum React Profiler render durations through initial settlement. Advance the interval clock five times, measuring wall time around each async act including the timer harness. Check enabled Next, six status reads, one configuration read and zero additional commits. |

Order, counts and state are assertions. Timing and allocation samples are
diagnostics without CI thresholds. Allocations measure cumulative Go work,
not retained memory. jsdom provides neither native painting nor Go-style
allocation counts. The UI columns cover different phases and clocks.

## Reference run

[Harness 2d84bf2](https://github.com/vadim82/panora/commit/2d84bf256dda4ef43255d7b5e60c4f1d01944ee5)
on application revision `1ad4eb3`, Omarchy x86-64, Linux 7.3.10-6-omarchy,
AMD Ryzen 7 5800X, 31.2 GiB reported RAM, Go 1.27.4, Node 26.13.1.
Other development work could run on the same machine. These are isolated
operation baselines only.

| Operation | n | Min / median / max (ms) | Median B/op | Median allocs/op |
| --- | ---: | ---: | ---: | ---: |
| Traversal first | 5 | 17.556 / 18.072 / 19.389 | 8,288,096 | 104,253 |
| Traversal warm | 25 | 17.210 / 18.345 / 22.587 | 8,274,216 | 104,127 |
| Selection first | 5 | 27.507 / 29.728 / 30.279 | 4,835,696 | 79,918 |
| Selection warm | 25 | 26.354 / 28.213 / 33.060 | 4,805,880 | 79,814 |
| History first | 5 | 1.541 / 1.634 / 1.949 | 78,936 | 1,317 |
| History warm | 25 | 1.427 / 1.573 / 2.018 | 78,936 | 1,317 |
| Stage + preview | 5 | 61.359 / 64.763 / 69.652 | 14,179,704 | 147,585 |
| Cached preview | 25 | 0.374 / 0.410 / 0.517 | 141,216 | 22 |
| Mount render sum | 5 | 20.457 / 20.911 / 25.021 | — | — |
| Unchanged poll | 25 | 0.070 / 0.113 / 0.905 | — | — |
