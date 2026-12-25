# Verification

See [platform status](status.md), [development checks](../CONTRIBUTING.md#run-checks),
[performance comparisons](benchmarks.md) and [installed release checks](installed-release-checklist.md).

## Reusing pull request checks

Every push to `main` still checks the diff. For a single two-parent merge,
the first run can reuse the full Go workflow from a same-repository PR.
The workflow records the temporary merge SHA in the PR run name because
the Actions API reports the branch tip as the run's head. Both parents and
the Git tree of the tested merge must match the pushed merge. The PR must
have merged into `main` at that commit.

The scope job checks the latest PR run for that head. It requires a successful
first attempt with every expected job present and successful. Keep the job
names in `tools/ci_reuse.py` aligned with `.github/workflows/go.yml`. Missing
evidence, a changed base, skipped jobs or API errors leave the normal app
checks enabled. A main rerun bypasses reuse. The job summary links to the
original run. Release packaging still builds from the actual main commit and
requires its successful workflow before staging.

## Ubuntu

An amd64 Ubuntu Desktop 26.04.1 guest ran GNOME Shell 50.1 on Wayland
with one virtual display and kernel 7.0.0-44-generic. The trial used the Ubuntu
.deb, with the reviewed package built from
[`e5864b68b07f`](https://github.com/vadim82/panora/commit/e5864b68b07fb73ee9b6f29c6a9ca53b866d5a11).

| Area | Verified scope |
| --- | --- |
| Static wallpaper | The desktop launcher opened Panora and started its packaged user service. Guest frame captures confirmed manual and timed changes after the window closed and the same wallpaper in both GNOME appearance modes. GSettings readback confirmed both URI slots for the selected still. |
| Login and wake | Startup was disabled on a fresh install. After enabling it, a new GNOME Wayland login started a new Panora instance and retained its pause, selection, and history. A virtual deep suspend and QEMU wake preserved the running service, pause, selection, and history. |
| Package lifecycle | APT upgraded the running stock unit to a new process with the same configuration and login preference. Removal stopped the packaged process and preserved preferences, history, and source files. |

A Wallhaven retry persistence timeout under concurrent disk load stopped
playback on one guest trial. Local rotation on that guest passed with the
test search disabled. [Follow-up](https://github.com/vadim82/panora/issues/141)

A follow-up used the same Ubuntu guest base with an NVMe-backed writable
overlay. A guest-local Wallhaven endpoint withheld its TLS handshake while a
separate SQLite connection held a write lock for 5.3 seconds, about 2.3 seconds
past discovery's deadline. The reviewed package stopped on `SQLITE_BUSY`.
The package built from
[`b4c2761d147e`](https://github.com/vadim82/panora/commit/b4c2761d147e1e565eb4d48526590ba802ae87a0)
stayed active, accepted a local Next after the lock cleared, and retained the
same future retry deadline across a stock service restart. Timed local rotation
then advanced history and displayed the new synthetic wallpaper in the guest
framebuffer. Both GNOME appearance slots reported its URI.

A separate Ubuntu 26.04.1 KVM guest with GNOME Shell 50.1 on Wayland installed
`0.14.0-1` from a signed APT rehearsal repository. An upgrade to a private
`0.14.1-1` build from the same [source revision](https://github.com/vadim82/panora/commit/00ff41307f2195dc5e67f1c00f8e66e88795dbdf)
restarted the running stock service. A downgrade and second upgrade left the
stopped service inactive. Both paths preserved login enablement, source files,
saved settings and accepted history.

### GNOME top panel

A fresh APT install of `0.14.99+indicator.qa3-1` from
[`def33e64561f`](https://github.com/vadim82/panora/commit/def33e64561f52cdeba4204b30964815a36e30be)
ran in an Ubuntu Desktop 26.04.1 amd64 KVM guest with GNOME Shell 50.1 on
Wayland, Ubuntu AppIndicators from `gnome-shell-ubuntu-extensions`
`50.26.04.7ubuntu`, and one 1280×800 virtual display. Login startup was off
at install. After launching Panora and closing the window, menu clicks
resumed and paused rotation, applied two distinct wallpapers with Next,
and restored the first with Previous. Guest frames and both GNOME wallpaper
URI settings confirmed the changes. Open Panora brought up the window, and
two consecutive service restarts each restored one indicator while keeping
that window open.

With Ubuntu AppIndicators disabled, timed rotation changed the guest wallpaper
with the window closed, and the ordinary launcher still opened Panora.
Re-enabling the extension restored one indicator in the same service instance.
After enabling login startup, a logout stopped the service and its indicator.
The next Wayland login restored one indicator with the window closed and kept
the pause setting and history. APT removal drained the service and indicator
while keeping the saved settings and catalog.
[Guest frame after login](../assets/screenshots/panora-ubuntu-panel.png)

### GNOME video playback

An Ubuntu Desktop 26.04.1 amd64 KVM guest installed the package built from
[`970b09247f86`](https://github.com/vadim82/panora/commit/970b09247f86573aee6427e62f461fb9e6ae8ddf).
Its SHA-256 was `e21ffc45610dc2dbedb6932a179573b7dc38d9ab2a252524e8d6974e6478f07f`.
GNOME Shell 50.1 ran on Wayland with one 1280 × 800 VirtIO display, software
rendering (`kms_swrast`), four vCPUs, and FFmpeg 8.0.1.

With the video extension disabled, rotation selected the green still. With
it enabled, framebuffer captures showed a silent 1.6-second clip repeating
red, blue and red. Eight additional still/video transitions passed. Stopping
or killing the service removed the decoder and revealed the still. Restarting
the service or re-enabling the extension restored the accepted clip. See the
[guest framebuffer during motion playback](experiments/gnome-video-frame.png).

The moving test pattern was a 1280 × 720, 30 fps H.264 MP4 rendered at
864 × 540 and 20 fps. Guest process CPU is the percentage of one vCPU.
RSS is the largest sample in each interval, in MiB.

| Guest desktop | Sample | Shell CPU | FFmpeg CPU | Panora service CPU | Shell RSS | FFmpeg RSS |
| --- | --- | ---: | ---: | ---: | ---: | ---: |
| Still | 10 s | 0.6% | — | 0.1% | 350 | — |
| Video visible | 20 s | 46.4% | 14.0% | 0.0% | 423 | 76 |
| Full-screen window over video | 10 s | 0.1% | 0.0% | 0.0% | 426 | 109 |
| Video visible again | 10 s | 47.9% | 14.4% | 0.0% | 423 | 109 |

After virtual deep suspend, QEMU wake and session unlock, GNOME’s own
screenshots showed the moving pattern again. The same accepted entry, History
length and rotation pause survived. QEMU’s emulated display capture remained
black after wake. Physical display output and hardware decoding were untested.

APT removal during playback drained the packaged service, indicator, renderer
observer and decoder. The private socket and package lifetime file disappeared.
The saved configuration retained its SHA-256.

A follow-up on Ubuntu 26.04.1 with GNOME Shell 50.1 Wayland used separate QEMU
VirtIO graphics devices for 1280 × 800 and 768 × 1280 outputs. The installed
package from `0ec61fa3f28a` rendered visibly changing frames on both outputs
before deep suspend. On wake, the same service instance, accepted video,
History length and cursor, and running rotation deadline were preserved.
After unlocking, GNOME screenshots showed changing frames on both outputs.
Both QEMU framebuffers stayed black after wake, including in a control trial
with a GNOME still wallpaper, the Panora service stopped and its extensions
disabled. Physical monitor output after wake still needs verification.
Package SHA-256 `3b1569bd09faac41b071c27ffbd332f23ab283f99e075b9988a1a3fe3cba06a2`.

An installed package from `5657c0f9c906` passed still Crop rotation on the
same guest base with 1280 × 800 and 768 × 1280 VirtIO outputs. Framebuffer
samples confirmed the center marker and expected wallpaper color on both
outputs after manual Next and an eight-second timed change. Disabling and
re-enabling the portrait output through Mutter restored the expected pixels
and preserved the accepted image, History cursor and length, and active
rotation deadline.

On the same package, setting Mutter's display power to off in an unlocked
session stopped consumption of video frames. FFmpeg used 50 CPU ticks during
three seconds with the displays on, zero while off, and 44 after they turned
back on. The decoder process, accepted clip, History, and rotation deadline
survived the cycle.

### Black virtual display after S3

[Issue #273](https://github.com/vadim82/panora/issues/273) reproduced with
Panora purged. The failure lies between the compositor capture and QEMU’s
virtual display. These trials do not identify a particular driver fault.

Two fresh writable overlays of the same Ubuntu 26.04.1 base ran GNOME Shell
50.1 on Wayland, kernel 7.0.0-44-generic, QEMU 10.2.1 with KVM, q35, four
vCPUs, 6 GiB RAM and one 1280 × 800 VirtIO VGA output without VirGL. Both
purged the old package, set both wallpaper URIs to a synthetic PNG and left
the same Welcome window open. Only the second installed the SHA-256-checked
.deb from `1ad4eb34f1943234669b05d90fb0ea3bb646bbfb`
(`3328c16fe7b7ab6a358def6b82a1e5498050b4214c17080904ef4beb32736020`),
started the service on two local PNGs and paused rotation.

For each overlay, capture QMP `screendump` and GNOME Shift+Print before
sleep. From **inside the disposable guest** request suspend with deep sleep
selected. Confirm QMP `query-status` reports suspended before
`system_wakeup`. Verify S3 entry and exit in the guest kernel journal,
unlock the Wayland session, confirm `LockedHint=no` and repeat both captures.

| Trial | GNOME screenshot RGB at (80, 320), before → after | QEMU capture, before → after |
| --- | --- | --- |
| Package absent, no service PID | (41, 103, 209) → same | Desktop → black except 684 gray pixels |
| Installed, service PID 3983 | (41, 103, 210) → same | Desktop → identical black frame |
| Manual Next after wake | (41, 103, 210) → (41, 103, 209) | Same black frame |

In both trials the Shell PID persisted, DRM reported connected and enabled,
and Mutter PowerSaveMode reported 0. Panora retained its instance, selected
entry, pause and History (length 2, cursor 1). Next changed the saved URI
and advanced History to length 3, cursor 2. The three affected QMP files
were byte-identical. Changing Mutter power mode in the control timed out.
No in-session scanout recovery was established. A fresh boot produced visible
output. Both overlays and their sockets were discarded. This is a virtual
display coverage limit, separate from [physical wake](https://github.com/vadim82/panora/issues/191).

### GNOME display matching and video profiles

In an Ubuntu Desktop 26.04.1 KVM guest with GNOME Shell 50.1 and FFmpeg 8.0.1,
Match monitor accepted a 1280 × 800 still and skipped a 1600 × 900 source on
one 1280 × 800 virtual display. In a separate headless session with 1280 × 800
landscape and 800 × 1280 portrait virtual outputs, the capability query
reported both dimensions and ambiguous geometry for Match monitor. With an
unrestricted source, compositor screenshots showed the same moving pattern
cropped to fill each output while one decoder ran.

A headless Linux test with FFmpeg 9.1 measured decoder startup on a silent
160 × 90 H.264 slideshow with one source frame every six seconds. The previous
real-time input command produced zero bytes within five seconds under either
profile. With the presentation clock in the renderer, the complete first PPM
frame arrived in 50 ms at 960 × 540 and 141 ms at 1280 × 720. These timings
cover the subprocess and pipe read through a complete frame. The
[decoder regression test](../integrations/gnome/video/frames.test.js) uses
the extension's command and its three-second first-frame deadline.

## Omarchy and Linux

| Area | Verified scope |
| --- | --- |
| First use and daily playback | On an installed r135 package, the stock launcher, keyboard folder selection, local and Wallhaven rotation, paused manual playback, History, and recovery from a missing folder and a provider fault passed on one physical 5120 × 1440 monitor at scale 1. Centered Fit and cache protection passed on the same display. |
| Installed Wayland and shell | Guest checks covered normal and narrow folder setup, canceling the picker, stock bar controls and reconnect, theme changes and scaling at 1.25 on a single virtual output. A guest confirmed Wallhaven consent without running live discovery in that onboarding check. |
| Login and package lifecycle | Login with startup enabled passed on physical hardware and in a guest. Disabled startup was checked by actual guest login. Isolated KVM checks covered ordinary removal and reinstall and an upgrade from v0.2.0 for running, stopped and custom services, plus offline installation and restart-failure recovery. |
| Rotation recovery | The stock renderer showed one overdue change followed by ordinary rotation after the packaged r150 service was paused and resumed as a process. Physical suspend and resume were observed with a fixture setter. Physical suspend with the installed service remains unverified. |
| Fit and mixed sources | A single 5120 × 1440 virtual display was used to test mixed local and Wallhaven playback, request filtering, warm reuse and decoded image rules. |

On Omarchy 4.5.0 in KVM, a CLI built with the changes in `9677d08bbf29`
ran in the v0.14.0 packaged user service. The guest had a 1600 × 900 virtio
output at scale 1 and an additional headless output at scale 1.25 rotated by
90°. With Automatic presentation and enlargement off, frame samples on both
outputs changed on manual Next and the following 10-second scheduled change.
Removing and re-adding the headless output restored the accepted wallpaper's
pixels on both outputs while paused, with the History cursor and length
unchanged. Installed Apple silicon multi-display and physical wake and dock
checks are tracked in [#191](https://github.com/vadim82/panora/issues/191).

### Now preview angles

The [canyon preview](../assets/screenshots/panora-now.png)
defines the intended silhouette. In an isolated WebKitGTK 2.54.1 browser
fixture at 960 × 760, the original side previews rendered as rectangles.
The updated previews taper toward the center and match the reference's
outer width and height to within a few pixels. The Linux treatment clips the
card silhouette, so the image inside the clip retains its flat projection.
A 32:9 crop at 1155 × 922 kept the focused Next control visible beside the
center image and its menu. At 480 px wide the side previews stacked below
the center image. The menu opened with Next focused, and Next followed by
Previous returned to the original image. These checks used the development
fixture and a private virtual X server.

### README recording

The [full recording](../assets/screenshots/panora-demo.mp4) used the v0.6.9 Arch
package from revision `51153171a595f167700538aa6a460205c5cf9eb9`. The release
checksum matched, and `pacman -Qkk panora` reported 65 files with zero changes
in an isolated Omarchy 4.5.0 guest at 1600 × 900. The
[Cover Flow loop](../assets/screenshots/panora-cover-flow.gif) is an excerpt
cropped around the window.

The artwork comes from the same three Canyon Passage views as the preview
above, identified by `ui/frontend/src/dev/canyon-{left,center,right}.png` at
revision `62c28e40c61a909bbcb2daec63d6ca4b64461f0d`. The guest used 16:9 JPEG
copies. The side views were cropped inside their white corners before
resizing. The capture shows both side previews filled before and after Next,
with the desktop changing to match. It also shows a 16:9 Wallhaven search
draft, History replay, and Previous from the bar with the app window closed.
The guest was offline and the Wallhaven draft was canceled.

In rehearsal, the native window segfaulted during a paste attempt in the
guest. The process output showed the GTK main loop through Wails. The guest
had no core dump. The service and current wallpaper persisted. The recording
uses typed input.

### Playback memory

See the [memory measurements](memory.md) for the synthetic rotation,
History, preview, eviction and idle workload and its scope.

### Fit encoding comparison

Five fresh renders per case on virtual displays at 5120 × 1440 and 1600 × 900
compared the default and uncompressed PNG encoders at revision
`ada61fe7b61851d49d469723ae21b8d4bb0296c9`. At 5120 × 1440, median time to
visible output fell from 1,934 to 1,586 ms for the synthetic JPEG and from
1,350 to 1,123 ms for the synthetic PNG. The decoded pixels matched and an
uncompressed render at that size took about 21 MiB. These timings describe
the tested inputs and virtual display. The cache tests cover retention of
the displayed and pending renders under byte and file-count pressure.

### Wallhaven monitor ratio comparison

An installed test using synthetic responses on the 5120 × 1440 virtual
display reduced discovery from three metadata pages to one with a ratio
filter. Warm replay made zero detail or original requests in each compared
trial. The guest test measured Fit preparation separately. Its timings do
not characterize Wallhaven’s production network.

The [theme-source tests](../internal/playback/omarchy_theme_test.go) cover image
geometry, invalid and animated files, shared and custom rules, history,
exclusions and stale-generation rejection. The [native adapter tests](../internal/desktop/omarchy_test.go)
exercise stock Omarchy 4.5 and sequenced shell dispatch. The
[gallery tests](../ui/frontend/src/sources/OmarchyThemeEditor.test.tsx) cover
keyboard interaction and 10- and 100-still collections.

## macOS

Installed arm64 bundles 0.1.0 and 0.1.1 were tested on macOS 27.2 in an Apple
silicon virtual machine with one 1280 × 800 point display at 2×. Checks covered
local and Wallhaven playback, window and menu bar controls, Fit, login and
reboot, replacement and removal, and following and restoring two visited
ordinary Desktops. Full-screen Spaces and external displays remain unverified.

The [v0.11.0 arm64 release](https://github.com/vadim82/panora/releases/tag/v0.11.0)
passed an installed Wallhaven editor trial in an Apple silicon guest on
macOS 27.2 (26B123). The archive matched its published SHA-256
`62f1cd9414a078da5285a1b6049f64f30f203963e62b155b883d0b4a64665297`
and the receipt for `f7c73092c2f012def6832f04134907e579479150`.
Displays showed the single Apple Virtual display's default 1280 × 800
point mode. The bundled geometry helper reported 2560 × 1600 backing
pixels at 2×. **Match my screen** used 2560 × 1600 as the minimum and set
the rule to the screen shape.

**Check results** on a General-only `nature` draft showed live first-page
thumbnails with Wallhaven-reported dimensions of 2560 × 1600 and
2880 × 1800 among the captured samples. The settings revision, empty source
list, and empty History matched before the check, after the check, and
after Cancel. Reopening the draft and choosing **Add search to rotation**
created one enabled search with the selected rating and display rules.
History remained empty while playback was paused. This trial covered one
scaled display and one live search.

An isolated foreground service built at `dcc76a7169298de86fc745daccd45f28b95f9b1e`
was tested on physical macOS 27.2.1 with a built-in Retina display. Active
rotation resumed with one overdue change followed by the normal interval.
Paused playback retained its image and cursor across wake. Cached local
replay remained available during a Wallhaven outage, and discovery retried
after connectivity returned. This physical check covered service recovery.

An installed [v0.11.0 arm64 release](https://github.com/vadim82/panora/releases/tag/v0.11.0)
passed a separate Wallhaven outage trial in an Apple silicon guest on macOS
27.2 (26B123). The ZIP matched the published SHA-256
`62f1cd9414a078da5285a1b6049f64f30f203963e62b155b883d0b4a64665297`
for `f7c73092c2f012def6832f04134907e579479150`. The single General-only
Wallhaven search first refreshed successfully online. After a guest-only
network rule blocked Wallhaven, changing that search from `mountains` to
`forest` started discovery for the new input revision. The attempt at
16:53:44.215 UTC reported a timeout and a retry deadline of 16:53:52.219.
During the outage, Next advanced local History from the red test image to
the blue test image. Sampled virtual desktop pixels matched the corresponding
synthetic files before and after Next.

Access returned at 16:53:48 UTC. With rotation paused, the failed attempt
remained the latest through 16:53:56, past its retry deadline. One explicit
Next then applied the red local image, confirmed in History and on the
virtual display. Status on the same service instance and input revision
recorded a new Wallhaven attempt at 16:53:56.446 and successful discovery
at 16:53:56.770 with 24 results inspected on one page. The network rule and
test data were removed. This trial covered manual playback and demand-driven
discovery in a guest. Physical sleep and wake remain a separate observation.

### Local video feasibility experiment

A scratch AppKit helper ran in an isolated Apple silicon guest on macOS 27.2
(26B123), with one 1280 × 800 point virtual display at 2× and one ordinary
Desktop. It used `AVQueuePlayer`, `AVPlayerLooper`, and `AVPlayerLayer` in a
borderless mouse-transparent window one level above the Core Graphics desktop
window. The [scratch source](experiments/macos-video-helper.md) is an
experiment, not a Panora backend. Build and generate its silent fixture in a
private directory:

```sh
ffmpeg -nostdin -v error -f lavfi -i testsrc2=size=640x360:rate=24 -t 2 -an -threads 1 -c:v libx264 loop.mp4
ffprobe -v error -show_entries stream=codec_name,codec_type,width,height:format=duration -of json loop.mp4
awk '/^```swift$/{copy=1; next} /^```$/{if (copy) exit} copy' /path/to/panora/docs/experiments/macos-video-helper.md > macos-video-helper.swift
xcrun swiftc macos-video-helper.swift -o video-helper
./video-helper "$PWD/loop.mp4"
```

The probe reported one H.264 video stream at 640 × 360, two seconds, and no
audio stream. The visible synthetic test pattern played behind the Finder
window and, after clicking the desktop, a Finder desktop icon. Clicking the
icon selected it; clicking Finder in the Dock restored its window. In a second
guest run, clicking Documents in the Finder sidebar changed the active window
from Utilities to Documents while the video remained visible behind it. A guest
capture sampled over nine seconds spans multiple loops in both views. The helper
reported 39 loops with no player error. After SIGTERM the helper exited,
the original still was visible, and the test desktop file was removed. The
retest helper also exited on SIGTERM and revealed the original still.

**Decision: no go for a supported application route based on this experiment.**
The candidate used the public `CGWindowLevelForKey` function, but Apple says
it is [not recommended for applications](https://developer.apple.com/documentation/coregraphics/cgwindowlevelforkey%28_%3A%29).
The observed stacking does not establish a supported wallpaper API. No claim
is made about other routes. Spaces, sleep and wake, energy use, additional
displays, and window-coverage detection were not tested. This experiment does
not change playback, History, or the independent rotation and manual pause
ownership.

Automated menu agent checks use private sockets and a fake wallpaper setter.
They cover duplicate menu ownership, window close and reconnect, service
replacement, Stop acknowledgement during a playback request, and agent exit
after external shutdown. The bundle preflight verifies the signed accessory
agent.

The service-owned menu at `1b7e976c29aba594df1d9f7ccc4ff316641495e7`
passed an installed arm64 trial on macOS 27.2 (26B123), with one
1280 × 800 point display at 2×. Guest observations covered unavailable
setup controls, Previous/Next and Pause/Resume, About and Open, window Quit
and reopen, repeated app launches and rejected duplicate helper ownership.
Actual logout/login with window restoration disabled started one service and
menu before any window client. Menu Stop and external CLI Stop removed the
icon and service while retaining the login preference and settings.

This guest used a separately recorded compatibility copy: only the three
bundle minimum-version declarations changed from the build host's 27.2.1 to
27.2, followed by ad-hoc re-signing. Executable code and embedded frontend
remained from the recorded revision; the executable deployment minimum was
already 27.2. A separate guest-only delayed setter trial kept Stop available
during playback. Stop preserved uncertain intent without committing history;
the original helper and valid bundle signature were restored afterward.
Cold guest startup included helper restarts and a Space-observer readiness
timeout; once settled, five status reads took 9–19 ms with a stable menu
process. These checks do not establish a cold-start latency guarantee.

The service regression tests cover retry after an observer readiness timeout,
automatic catch-up after reconnect, the maximum retry delay, and cancellation
on shutdown. The child protocol test checks that readiness is published only
after the expected handshake.

An Apple M2 Pro benchmark with a synthetic 5120 × 2880 JPEG measured five
verification passes per path. The prior full decode and cache reuse averaged
308 ms per pass. The accepted-file hash check averaged 6 ms. This compares
cache work only. The macOS setter and renderer still run on the active Space.
Space refresh logs include service-side elapsed time through acknowledgement.

The macOS Close behavior uses the window app's native Quit path. A headless
AppKit check exercised the pinned Wails window delegate on an unshown window
and confirmed that Close requests Quit. The menu remains owned by the separate
service, whose lifecycle checks cover keeping playback running when the window
client exits.

## Window and accessibility checks

Review Light and Dark at 960 × 760 and 480 × 570 in the
[browser preview](frontend.md#browser-preview). Check keyboard navigation,
focus restoration and dismissal, overflow, and readable controls. Use an
isolated native session to check the native picker, menus and shortcuts.
Broader assistive-technology coverage remains unverified.

Browser hit testing at 960 × 760 and 480 × 570 covered the open Image actions
menu with both angled neighbors available. At normal width, all nine action
sample points were reachable, including six that overlapped the Next card.
Escape dismissed the menu and returned focus to the three-dot button.
Headless WebKit 27.2 reproduced both dead clicks before the focus fix. With
the fix, View on website invoked the origin bridge and Picture settings opened
the settings page at normal and narrow widths. The current-image menu exposes
only actions for the displayed image.

### Wallhaven draft preview

The browser fixture checks a 5120 × 1440 draft at 960 and 480 pixels wide.
The sample grid, empty page and rate-limit message were reviewed with keyboard
activation. The editor tests cover stale responses, missing display geometry
and the explicit save. The provider test checks provider filtering and one-page
sampling without original downloads.

### Navigation during a configuration read

Controlled bridge responses hold `Status` and `Configuration` independently. Next and Previous
wait for status, then dispatch while configuration is still pending. A changed
service instance, accepted entry or unavailable previous cursor prevents
dispatch. Late configuration updates the live settings projection and keeps
the reviewed settings and accepted navigation result. The coordinator and
window suites also exercise reconnect, draft preservation and preview
invalidation. This verifies dispatch ordering at the window bridge.

### Warm playback cache reuse

A benchmark compared the complete warm cache reuse operation on an Apple M2 Pro (Darwin arm64) with baseline
`b07a8ef5ff25e38516c051c8c512ff30507e83e7`. Both runs used the
7680 × 2160 generated JPEG from the large wallpaper preview benchmark
(1,772,972 bytes), with setup outside the timed loop. Median of five runs:

| Cache reuse | Time per operation | Allocated bytes per operation | Allocations per operation |
| --- | ---: | ---: | ---: |
| Full decode | 107.10 ms | 24,960,150 | 52 |
| Verified bytes and matching recorded dimensions | 0.81 ms | 54,744 | 44 |

Both runs included full SHA-256 verification, cache enumeration, capacity
accounting and refreshing recency. Preview generation, catalog I/O and desktop
acknowledgement were outside the timed operation.

### Cover Flow and upcoming previews

Compared installed arm64 clients built from `1b7e976c29aba594df1d9f7ccc4ff316641495e7`
and `31942d91f1da242c5432eb163b48311a8849e2b5` in a macOS 27.2 virtual
display at 1280 × 800 points and 2× scale. For the guest test, the copies'
bundle minimum-version metadata was changed from 27.2.1 to 27.2 and they were
re-signed. Both clients used the same private service with synthetic images
and a fake setter that waited 2.3 seconds before acknowledging a switch.

The previous client first showed center movement in a video sample about
2.5 seconds after dispatch. The updated client showed movement by the first
sample at 179 ms after input, while status still reported the previous
accepted image and cursor. A delayed rejection restored that accepted image,
kept its History entry, and displayed unconfirmed-state recovery. Browser
tests also cover reduced motion, repeated keyboard input and focus.

The private socket returned the first usable prepared thumbnail 76 ms after
the first Next response in this fixture. A separate delayed-setter test
verified that the second thumbnail was warm before dispatch and was
promoted after acceptance. A blocked-provider test verified that a source
rule change discarded in-flight preparation.

### Repeated Cover Flow navigation

Compared `4ab3b7e` and `3685356` at 960 × 760 using the same populated
frontend fixture in headless WebKit on macOS 27.2.1 and WebKitGTK 2.54.3 on
Arch x86-64 under emulation. A fixture setter acknowledged after 750 ms.
The cold fixture held the target preview for 160 ms. The contended fixture
returned busy during that period and let the window retry.

The table gives medians of three runs per case. First frame is the first
animation-frame callback with the new image ready and visible in the DOM.
Animation end and acknowledgement are measured from the same click. These
samples describe renderer behavior under a simulated bridge.

| Renderer | Target | First frame (ms) | Animation end (ms) | Acknowledgement (ms) | Target reads |
| --- | --- | ---: | ---: | ---: | ---: |
| macOS WebKit | Warm | 19 → 23 | 315 → 188 | 751 → 752 | 4 → 1 |
| macOS WebKit | Cold | 183 → 177 | 482 → 346 | 751 → 751 | 4 → 1 |
| macOS WebKit | Contended | 316 → 312 | 617 → 484 | 751 → 751 | 8 → 3 |
| Arch WebKitGTK | Warm | 102 → 104 | 365 → 286 | 755 → 755 | 4 → 1 |
| Arch WebKitGTK | Cold | 304 → 289 | 637 → 448 | 754 → 757 | 4 → 1 |
| Arch WebKitGTK | Contended | 370 → 409 | 694 → 573 | 759 → 756 | 7 → 3 |

The 170 ms animation finished sooner in all six cases. The first visible
contended frame arrived later in the Arch fixture. Installed compositor
timing remains unverified.

For a 7680 × 2160 JPEG, a repeated server preview took about 0.8 ms on the
Apple M2 Pro and 4.1 ms in the Arch container. Both repeated reads include a
full SHA-256 check. Cold reads, including decode and thumbnail generation,
took about 116 ms and 153 ms, respectively. A blocked download test returned
busy for a visible preview on the baseline. With staging separated from the
publication lock, both cold and warm reads finished while the download was
still blocked. A separate lookahead test held the second choice in its
provider and verified that the first preview was already readable.

### Rotated Linux video fixture

The [portrait MP4 fixture](../testdata/video/portrait.mp4) contains four
320 × 180 H.264 frames, with red on the left and blue on the right. Its
sample aspect ratio is 3:4 and its track display matrix rotates the frames
90° counterclockwise. In square pixels the video is 180 × 240, blue above
red. The playback regression checks Match monitor against portrait and
landscape displays and inspects the PNG served to Cover Flow and History.
The GNOME decoder regression checks the upright colors in its RGB output
at 180 × 240 under both quality profiles.

A [second rotated fixture](../testdata/video/fractional-wide.mp4) uses the same
coded pixels with an 81:256 sample aspect ratio. Its exact display shape is
16:9 and its rounded resolution is 180 × 101. The playback test exercises
strict Match monitor and restarts against a version 6 catalog to check
read-only neighbor eligibility before replay upgrades the retained dimensions.
The GNOME decoder rounds the fractional height to 102 pixels in both profiles.
Generated square-pixel fixtures exercise sizes below, at and above each cap,
including a portrait source that exceeds only the profile height.

## Linux keyboard and screen reader checks

The [installed walkthrough](frontend.md#installed-keyboard-and-screen-reader-walkthrough)
ran on Omarchy and Ubuntu GNOME at `55cf45c`. At 200% zoom, both guests
showed the focused folder input at `3cd9ada`. On Ubuntu, the first Wallhaven
search input still scrolled out of view. Two fresh launches at `9da9b1b`
kept it fully visible and Escape returned focus to Add source.
[PR #283](https://github.com/vadim82/panora/pull/283) records the tested
controls and limits. Orca omitted passive announcements in both guests,
including in a standalone control. See [#285](https://github.com/vadim82/panora/issues/285).
