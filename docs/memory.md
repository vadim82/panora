# Playback memory measurements

The [memory probe](../tools/memory_probe.py) compares resident memory over
time with the playback cache's own usage counters. Use synthetic data, keep
the machine and toolchain fixed, record any competing work and repeat with
fresh state. Leave filesystem caches alone. Treat timing and memory as
observations, without CI thresholds.

## Service only

On Linux, after [development setup](../CONTRIBUTING.md#local-development),
run from the repository root. The command starts a paused service with a
fake setter and a private socket, temporary cache and empty catalog. Closing
the service removes that state.

```sh
git rev-parse HEAD
mkdir -p build
mise exec -- go -C ui build -o ../build/dev-service ./cmd/dev-service
python3 tools/memory_probe.py > build/memory.csv
```

The probe generates 40 solid RGB PNGs, 1280 × 800, with red 40, green 100
and blue varying from 150 to 189.
One step accepts Next, checks the newest History entry, reads the next
page when available and requests the current thumbnail three times.
The service chooses the order, so repeated runs can have different hit
rates. A busy reply permits bounded retries. Require available previews,
more distinct accepted images than the 20-image budget, and within-budget
usage at each sample.

Run 5,000 steps, sampling every ten, then pause traffic for 60 seconds
except for ten-second samples. Each CSV row reports elapsed seconds,
accepted steps, distinct images, managed files and bytes, and each PID's
Linux VmRSS and VmHWM in KiB. Sampled RSS is approximate and includes shared
pages. Compare each process separately.
Keep the maximum sampled RSS separate from the reported high-water mark.
For example, one sample of 42,480 KiB exceeded that run’s final VmHWM
of 41,756 KiB. The cache excludes originals, the catalog and renderer
storage.

## Installed desktop

Use a [disposable Omarchy guest](installed-release-checklist.md#headless-omarchy-guest)
with the checked package and no existing profile. Copy the probe into the
guest, create an empty folder there and call `fixtures(Path("still"))` from
the module to populate it. Make it the only enabled local source, set
Crop, a three-second interval and default cache budgets. Wait eight seconds
after service startup, verify timed changes, pause and use Next. Open the
native window and select History.

In that guest only, pass the private socket path as a string and a mapping of
process names to the observed numeric PIDs to `workload`. This changes
the guest wallpaper. Keep the same PIDs for the whole run and discard the
trial on restart. Use `rounds=24, steps=5, period=1` for 120 steps at
least one second apart, sampling every five changes, then 60 seconds
without actions while the UI remains open. History deliberately
preserves the current page when the wallpaper changes. Around step 20
and every ten steps thereafter through 100, switch to Now for one second
and back to History to load the latest page. Check UI updates in the guest
framebuffer separately from API results. Stop the guest and discard its
writable overlay after retaining the measurements.

## Reference measurements

Application revision `1ad4eb34f1943234669b05d90fb0ea3bb646bbfb`, Ryzen 7
5800X, 31.2 GiB RAM, Linux 7.3.10-6-omarchy, Go 1.27.4. Other development
work ran on the same host. Values are MiB.

### Service results

Two fresh runs with 15,000 preview reads each. The first used unguarded
Next in the disposable service. The second used [probe
2e823aa](https://github.com/vadim82/panora/commit/2e823aa871f3b478b6ace459bb8fa6e979662a98)
with the service instance guard. Each cell of three values is minimum /
median / maximum sampled RSS.

| Run | Active + idle seconds | Start | Steps 1–500 | 501–2,500 | 2,501–5,000 | Idle | Final VmHWM |
| --- | --- | ---: | ---: | ---: | ---: | ---: | ---: |
| 1 | 87.4 + 60 | 18.8 | 27.6 / 34.2 / 37.9 | 27.7 / 36.4 / 41.5 | 27.4 / 36.6 / 41.3 | 29.0 / 29.0 / 36.2 | 40.8 |
| 2 | 90.3 + 60 | 19.0 | 27.6 / 34.2 / 41.0 | 27.3 / 36.4 / 40.9 | 28.0 / 37.6 / 41.2 | 38.6 / 38.7 / 38.7 | 42.0 |

Both runs accepted all 40 images. After warm-up the cache stayed at
20 files (95,780–96,377 bytes). Active medians rose by 0.2 and 1.2 MiB
between the two later windows, with overlapping ranges. The idle results
differed by nearly 10 MiB. There was no consistent return to the initial
footprint or evidence of growth proportional to accepted entries.

### Guest results

The installed package from the same source passed SHA-256 verification
(`8226db36fdb27077535f31c748b9b2c3129cd651b20487bd77945c96e733ab13`)
and `pacman -Qkk` (66 files, zero altered). A four-vCPU KVM guest with
6 GiB RAM ran Omarchy 4.6.3, Hyprland 0.57.2 and WebKitGTK 2.54.3 on a
1600 × 900 VirtIO VGA output with software rendering. Three automatic
changes and one manual change preceded sampling.

At the start the cache held nine files (43,101 bytes). It reached 20
files by step 15 and held 95,780–96,377 bytes thereafter. During 120.1 s
of manual changes the service accepted 39 distinct images. The guest
framebuffer showed the stale-page notice and fresh thumbnails when
returning to History. The service instance and all six PIDs survived the
run and the following 60 seconds of idle sampling.

| Process | Start | Steps 1–30 | 31–75 | 76–120 | Idle | Final VmHWM |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| Service | 29.8 | 27.4 / 31.1 / 34.3 | 24.1 / 29.8 / 33.1 | 26.4 / 30.3 / 32.6 | 26.4 / 26.4 / 26.5 | 37.1 |
| Native UI | 171.7 | 171.8 / 172.1 / 172.5 | 173.1 / 173.5 / 174.0 | 173.6 / 173.7 / 174.3 | 174.2 / 174.3 / 174.5 | 174.5 |
| WebKit content | 153.0 | 152.6 / 159.2 / 164.2 | 169.4 / 179.0 / 184.1 | 183.3 / 184.6 / 188.4 | 173.6 / 178.5 / 186.4 | 206.7 |
| WebKit network | 49.1 | 49.1 / 49.1 / 49.1 | 49.1 / 49.1 / 49.1 | 49.1 / 49.1 / 49.1 | 49.1 / 49.1 / 49.1 | 49.1 |
| Quickshell | 452.5 | 450.8 / 458.4 / 482.5 | 434.5 / 451.1 / 477.3 | 445.6 / 454.8 / 473.8 | 445.3 / 445.3 / 445.5 | 496.3 |
| Hyprland | 277.0 | 277.0 / 277.0 / 277.0 | 277.0 / 277.0 / 277.0 | 277.0 / 277.0 / 277.0 | 277.0 / 277.0 / 277.0 | 281.8 |

The largest increase was in WebKit's content process. RSS rose from
153.0 to 188.4 MiB by the last change and fell to 173.6 MiB after idle.
Its anonymous memory fell from 65,252 KiB just after the last change to
52,208 KiB at the end (guest `smaps_rollup`). The native UI ended 2.8 MiB
above its starting RSS. The service and the Quickshell process that hosts
the still renderer ended below their starting samples. Quickshell includes
other desktop components.

This short run isolates the largest change to a process, without
establishing a leak or a long-term plateau. It covers small compressed
stills, one software-rendered desktop and one UI session. A final attempt
to switch workspaces returned an error, so the framebuffer evidence
covers the UI only. The guest was shut down and the snapshot discarded.
