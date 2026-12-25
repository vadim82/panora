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

## Native Linux launch

Use one disposable [desktop guest](installed-release-checklist.md#choose-an-isolated-test-environment)
at a time. Capture the guest OS and kernel, compositor, display, vCPU and RAM
assignments, package revision and checksum, plus the instrumented build revision
and checksum. Keep display, graphics stack and machine resources fixed between
revisions. Run the same workload on Omarchy and Ubuntu GNOME separately.

Build on Linux after `task ui:install` with GTK3 and WebKitGTK 4.1 development
libraries. The [builder](../tools/build_startup_probe.py) overlays a temporary
Go method, phase markers and a webview observer onto the production-tag build.
The checkout and the production bundle remain unchanged.

```sh
mise exec -- task ui:build
mise exec -- python3 tools/build_startup_probe.py
sha256sum build/panora-ui-probe
```

Install the matching package in the guest. Transfer the probe and
[launcher](../tools/measure_startup.py), verify the checksum and use the
probe temporarily at `/usr/bin/panora-ui` **inside the guest only**. Keep
the original packaged binary for restoration. That installed path enables
normal service management. Use the desktop account and session environment.
Keep other Panora windows closed.

1. Start with an empty guest profile, no catalog and just `version = 1` in
   the default TOML. This suppresses Omarchy's automatic theme enrollment.
2. For the populated profile, enable one local folder with three synthetic
   stills. Restart the user service, pause and accept a wallpaper with
   `panora next`. Keep its history and cache through the measurements.
3. For each profile run five cycles. Restart `panora.service` with
   `systemctl --user restart panora.service` and wait for readiness.
   Run `python3 measure_startup.py empty` or `python3 measure_startup.py populated`.
   Immediately repeat with the same service. Then stop the unit and repeat
   with the service initially stopped. Confirm the unit is active again.
   All three launches are new UI processes. The first launch excludes service
   restart, the warm launch reuses that service and the stopped case includes
   managed startup. Keep failures, offline events and timeouts in the record.
4. Restore the packaged UI, stop the trial and discard the guest overlay.

The launcher samples the guest monotonic clock immediately before spawning
the UI. The probe records elapsed milliseconds at Wails startup, the end of
the managed start request, entry to the bundled JavaScript, and returns from
status and configuration reads. An animation-frame observer reports the
first laid-out, enabled **Choose folder and start** or **Next wallpaper**
control. For a populated profile it also waits for the visible current
preview image to decode. Empty profiles have no preview. An offline marker
means an alert with an enabled reconnect or refresh control. The probe closes
the window half a second after readiness. Bridge and observer overhead are
included. These events do not establish compositor presentation or measure
launcher-menu delay. Compare paired distributions, including the phase
breakdown, before attributing a change to the application.

### Linux baseline and UI comparison

The first run compared the application at `1ad4eb34f194` (probe build
`dcb98e6b6ecc`) with the accessibility changes at `f29abe3a8d2b` using
the same probe source. The packaged service stayed at `1ad4eb34f194`.
Each of five rounds ran both builds, reversing their order every round,
starting with the baseline. Each cell gives minimum / median / maximum in
milliseconds across five launches. The empty profile reports the setup
control only. A separate empty-profile pilot for each guest checked the
observer and was excluded from both builds' measurements.

Both KVM guests ran on the same Ryzen host as the operation benchmarks
with four virtual CPUs, 6 GiB RAM and one VirtIO display each. The user
manager ran the launcher in the Wayland session. The populated profile
used three 1280×800 stills generated with ImageMagick.

```sh
for i in 1 2 3; do
  magick -size 1280x800 "xc:#2967d$i" -fill '#bb22dd' \
    -draw "rectangle 400,200 $((i*100+500)),600" -strip "png24:$i.png"
done
```

| Artifact | SHA-256 |
| --- | --- |
| Baseline probe | `4f15c7acbc5576dfe1bdad79a4f66bfa2080d335e1fcb0fd40a0cb3a4ff82ddf` |
| Accessibility probe | `8f304d6086215df43d15d1b9b3f62eb601a5c28e181affe99e0baf29d1c063dd` |
| Arch package | `8226db36fdb27077535f31c748b9b2c3129cd651b20487bd77945c96e733ab13` |
| Ubuntu package | `3328c16fe7b7ab6a358def6b82a1e5498050b4214c17080904ef4beb32736020` |

Omarchy ran Linux 7.3.10-6-omarchy, Hyprland 0.57.2 and WebKitGTK 2.54.3
at 1600×900 with software rendering. Moving the old profile temporarily
broke the previous theme's wallpaper symlink during fixture preparation.
Restoring the referenced cache files allowed Next to succeed before
populated measurements began.

| Omarchy | Controls before | Controls after | Preview before | Preview after |
| --- | ---: | ---: | ---: | ---: |
| Empty first | 329/341/433 | 331/373/488 | — | — |
| Empty warm | 323/332/594 | 349/386/439 | — | — |
| Empty stopped | 362/392/468 | 359/380/540 | — | — |
| Populated first | 299/365/445 | 316/356/403 | 391/473/570 | 423/473/529 |
| Populated warm | 306/354/460 | 334/360/372 | 412/440/584 | 411/445/476 |
| Populated stopped | 342/387/389 | 346/385/392 | 453/505/527 | 455/487/510 |

Ubuntu 26.04.1 ran Linux 7.0.0-44-generic, GNOME Shell 50.1 and WebKitGTK
2.52.6 at 1280×800. Mesa reported failed EGL/DRI2 initialization attempts.
The first two populated baseline launches took over a second. Other host
development work was active. The table retains these outliers.

| Ubuntu | Controls before | Controls after | Preview before | Preview after |
| --- | ---: | ---: | ---: | ---: |
| Empty first | 496/527/549 | 495/503/581 | — | — |
| Empty warm | 486/493/544 | 492/510/607 | — | — |
| Empty stopped | 501/508/541 | 503/554/578 | — | — |
| Populated first | 600/675/1329 | 642/652/661 | 652/732/1394 | 688/699/722 |
| Populated warm | 622/686/1191 | 606/637/653 | 684/739/1268 | 660/700/707 |
| Populated stopped | 641/656/1006 | 647/675/714 | 689/709/1074 | 695/740/777 |

The Omarchy launcher used `dcb98e6`. Ubuntu used the guard in `d6320bd`
which reads the probe before starting the clock and primes executable
pages. Each guest used its own launcher consistently for both builds.
Compare builds within a guest. No run measures cold disk I/O.

Most elapsed time preceded the first JavaScript marker, including native
startup, WebKit initialization, asset loads and bridge delivery. Median
baseline time to Wails startup / JavaScript / first status / first settings
return across 30 launches was 116 / 267 / 330 / 337 ms on Omarchy and
166 / 367 / 535 / 538 ms on Ubuntu. The corresponding candidate values were
119 / 283 / 351 / 355 and 168 / 380 / 549 / 552 ms. These markers cannot
isolate the cost of WebKit from that of parsing the bundle. Managed startup
overlapped webview initialization. With a stopped service the median end of
the start request was 295 → 286 ms and 333 → 337 ms respectively.

All 120 measured launches reached usable controls without an offline marker,
including 40 with the service stopped. All 60 populated launches reached
decoded previews. Both packages' client checksums matched after restoring
the original executables. Both guests shut down and their writable trial
disks were discarded.

No consistent speedup emerged across profiles or desktops. The accessibility
changes were the comparison workload. The spread and the small contribution
of settings reads do not justify changing service startup or deferring
controls. No production startup behavior changed.
