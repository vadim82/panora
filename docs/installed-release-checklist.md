# Installed release checks

## Choose an isolated test environment

Build from a clean checkout and run the [contribution checks](../CONTRIBUTING.md#run-checks).
Use the exact package you plan to distribute.

| Check | Environment |
| --- | --- |
| Package build, contents, dependency notices and package-manager transactions | Disposable container or signed-dependency build root for the target distribution |
| Launcher, daily playback, graphical login and service lifecycle | Headless KVM guest with the target desktop, user manager and synthetic wallpapers |
| Physical monitor output, hardware scaling or suspend | Owner-coordinated physical trial after guest checks |

Give each guest its own disk, account and sockets. Keep host home, desktop
configuration, credentials, display sockets and input devices outside the guest.
Send input and capture frames through guest-only controls. Enable only the
network access the trial needs.

Record the source revision, package SHA-256, environment, result and cleanup.
Capture visible wallpaper changes separately from setter acknowledgements.
For physical trials, record the original wallpaper, theme, focus, workspace and
service state. Use one owner-coordinated idle window per trial and verify
restoration afterward. [Desktop verification rules](../CONTRIBUTING.md#desktop-verification)

## Omarchy

### Headless Omarchy guest

Build the [Arch package from a recorded revision](arch.md#build-from-a-recorded-revision).
Use a signature-verified Arch bootstrap and signed packages to provision a
disposable guest disk. Install Omarchy with Hyprland, UWSM and Quickshell,
GTK3, WebKitGTK 4.1, `xdg-utils`, `socat`, `grim` and `imagemagick` in the
guest. Omarchy uses `magick identify` before decoding wallpaper images, so
check that command against a synthetic PNG as the guest desktop user.
For Arch QEMU packages with modular devices, include `qemu-system-x86`,
`qemu-hw-display-virtio-vga` and `qemu-hw-display-virtio-gpu` in the QEMU
environment. QEMU can run from a private package root with `/dev/kvm` exposed.

With a raw ext4 test disk and a matching kernel and modules, the validated
boot layout used the following command from the private VM directory. The
disk contains the disposable guest account and graphical login setup. `share/`
contains only synthetic images, artifacts and their checksums. Before testing, check the
stock launcher, systemd user manager and native background handler.

```sh
qemu-system-x86_64 -no-user-config -nodefaults \
  -machine q35,accel=kvm -cpu host -m 3072 -smp 2 -no-reboot \
  -kernel ./vmlinuz -append 'root=/dev/vda rw console=tty0 console=ttyS0,115200n8' \
  -drive file=./system.ext4,format=raw,if=virtio \
  -device virtio-vga,xres=1600,yres=900 -display none -nic none \
  -qmp unix:./qmp.sock,server=on,wait=off -vnc unix:./vnc.sock \
  -chardev socket,id=serial,path=./serial.sock,server=on,wait=off,logfile=./serial.log \
  -serial chardev:serial \
  -virtfs local,path=./share,mount_tag=qa-share,security_model=none,readonly=on
```

Use the serial socket for guest package commands and `loginctl` receipts.
Use QMP `send-key`, `input-send-event` and `screendump` for guest-only keyboard,
pointer and framebuffer evidence. Mount the artifact share read-only in the
guest, verify SHA-256 before `pacman -U`, and record `pacman -Qkk panora`.
For a login test check the new session ID, unit invocation, PID and closed UI
before launching the client. For a wallpaper test compare the virtual output
with the expected synthetic pixels. Shut down the VM and remove the owned
disk and sockets once the selected receipts are retained.

### Installed workflow checks

- Open Panora from the stock launcher in a fresh profile with synthetic theme
  stills. Confirm that the Omarchy source is enabled and Panora displays its
  first wallpaper after native theme readiness. Add a folder from **Sources**
  using the keyboard and check the folder picker's Cancel action at normal and
  narrow window sizes.
- Exercise automatic rotation with the window closed, manual playback when
  paused, bar reconnect, History, exclusions, and recovery after temporarily
  removing a source folder or interrupting discovery.
- Check login with startup enabled and disabled. Verify window-closed
  playback, service Stop and Start, and the visible result after an overdue
  deadline. Record actual sleep and wake separately from process pause.
- Verify that an upgrade restarts the stock service if it was running and
  leaves it stopped otherwise. Check saved preferences, history and
  exclusions after upgrade, removal and reinstall.
- Open the old Omarchy wallpaper popup before upgrading. In the same shell
  process, reopen it and verify that the new controls appear. Check widget
  placement, settings, and enablement, including a deliberately hidden widget.
  Repeat with the service stopped, then start it and verify the new popup.
- Compare **Settings → About Panora** with the installed package and release
  identifiers. Verify keyboard copy and opening About while the service is
  stopped.

### Inputs for playback and Fit

Use two eligible images at the display’s pixel size, a third with a
deliberately mismatched aspect ratio, and a smaller asymmetric image to
check centering and the enlargement setting. For a 5120 × 1440 display,
use a 5120 × 1439 mismatch and a 1280 × 720 smaller fixture. Use an
explicitly enabled Wallhaven search to check mixed rotation.

## Ubuntu

### Headless Ubuntu guest

Start from a [verified Ubuntu Desktop 26.04 LTS amd64 installer](https://documentation.ubuntu.com/security/software-integrity/image-verification/)
and sign in to GNOME Wayland. Build the package using the
[Ubuntu build guide](ubuntu.md#build-an-ubuntu-package). Check its SHA-256
and install the .deb with APT in the guest.

- Open Panora from **Show Apps**, add synthetic stills with distinct colors and
  capture guest frames across Next, timed rotation with the window closed,
  and light/dark changes. Read both `org.gnome.desktop.background` URI settings
  to confirm acceptance.
- Check that login startup is off on a fresh install. Enable it, start a new
  graphical login, and verify the service instance and retained playback state
  before opening the window.
- With the app window closed, use the Ubuntu AppIndicators menu to go forward
  and back, pause and resume rotation, and reopen the window. Check state and
  one panel icon after a service restart and after login with startup enabled.
  Disable the extension and check that the window and rotation still work, then
  re-enable it and check that the icon returns.
- Verify that upgrading restarts a running stock service and leaves a stopped
  one stopped. Repeat with `policy-rc.d` denying `panora.service restart` and
  confirm APT succeeds while the active service retains its PID and playback
  state. Remove and reinstall the package and check the saved settings,
  history and source folder. Record whether the virtual hardware supports
  suspend before reporting a wake result.
- Verify still-only rotation before enabling the video extension. With FFmpeg
  installed, enable the extension in a GNOME Shell 50 Wayland login, then
  alternate a still and a short silent H.264 clip. Capture enough guest frames
  to show the clip looping and the still returning after service stop or
  extension disablement. Restart with a video accepted and compare History.
- Pause rotation on an accepted clip. Terminate just its FFmpeg process and
  check the warning in `panora status` while the desktop is idle. Compare
  selection, History and pause. Retry from History, verify the warning clears,
  then repeat the failure. Switching to a still or stopping the service should
  remove the decoder cleanly.
- On one unrotated output, compare Match monitor with a matching still and one
  with a different aspect ratio. With two active displays, check that monitor
  rules report ambiguous geometry and an unrestricted video fills both outputs.
  Use different display shapes to check centered cropping. Toggle **Higher
  quality** in extension preferences and verify the active clip and History are
  preserved.
- Sample decoder and GNOME Shell CPU and memory on a static background, while
  playing a moving clip, and with full-screen windows covering every output.
  Record the quality profile, monitor sizes, codec, source dimensions,
  sampling period and virtual graphics driver. Check wake in the guest
  separately from physical power behavior.
