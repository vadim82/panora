# Panora on Ubuntu

The Ubuntu package targets **Ubuntu Desktop 26.04 LTS, amd64, GNOME Wayland**.
Panora applies still images through GNOME and uses the same wallpaper in light
and dark appearance. In **Settings → Picture fit**, choose Crop to fill each
output or Fit to show the whole image on one unrotated output. Small images
keep their native size until you enable enlargement. [GNOME placement](fit.md#ubuntu-gnome)

Installed checks on Ubuntu 26.04.1 covered manual and timed rotation with
the window closed, graphical login startup, virtual suspend and wake, and
package upgrades and removal. See the [verification record](verification.md#ubuntu)
for the tested revision and the Wallhaven timeout follow-up.

## Install with APT

Add Panora’s signed repository once. Run these commands on Ubuntu 26.04
amd64. The fingerprint check verifies the archive key before APT uses it.

```sh
sudo apt install curl gpg
curl -fsSLo panora-archive-key.asc \
  https://vadim82.github.io/panora/apt/panora-archive-key.asc &&
  test "$(gpg --batch --show-keys --with-colons panora-archive-key.asc |
    awk -F: '$1 == "pub" { primary = 1; next } primary && $1 == "fpr" { print $10; primary = 0 }')" = \
    DAAA1124E0C613DDFB38C16793A39D4A2887AA92 &&
  sudo install -d -m0755 /etc/apt/keyrings &&
  sudo install -m0644 panora-archive-key.asc /etc/apt/keyrings/panora-archive.asc &&
  sudo tee /etc/apt/sources.list.d/panora.sources >/dev/null <<'EOF'
Types: deb
URIs: https://vadim82.github.io/panora/apt/
Suites: resolute
Components: main
Architectures: amd64
Signed-By: /etc/apt/keyrings/panora-archive.asc DAAA1124E0C613DDFB38C16793A39D4A2887AA92
EOF
```

```sh
sudo apt update && sudo apt install panora
```

### Install a downloaded package

You can also download the .deb and `SHA256SUMS.ubuntu-amd64` into an empty
directory. Run these commands there. [GitHub Releases](https://github.com/vadim82/panora/releases)

```sh
sha256sum --check SHA256SUMS.ubuntu-amd64 &&
  sudo apt install ./panora_*_amd64.deb
```

## Start rotation

Open **Panora** from **Show Apps**. Choose a local image folder or add a saved
online search. Panora keeps rotating after you close the window. Turn on
**Settings → Startup → Start Panora at login** to start rotation after future
logins. This option is off on a fresh install.

## Animated wallpapers

The Ubuntu package includes **Panora Video Wallpapers**, an optional GNOME
Shell 50 extension for Wayland. Install the decoder:

```sh
sudo apt install ffmpeg
```

Sign out and back in after installing the package so GNOME discovers the
extension. Enable it in **Extensions**, or run this in your GNOME session:

```sh
gnome-extensions enable video@panora.vadim82.github.io
```

Add a local folder containing silent H.264 MP4s, then use **Next** or **History**.
For a higher resolution and frame rate, open the extension's preferences and
enable **Higher quality**. The same clip plays on each active output.
Under **Settings → Desktop integration**, **Pause video at screen coverage (%)**
sets how much of each output ordinary windows must cover before the video
holds its frame. The default is 85%. Set it to 0 to disable coverage pausing.
When the extension or decoder is unavailable, rotation skips videos. Disabling
the extension or stopping the service reveals the last GNOME still wallpaper.
[Playback and display limits](desktop.md#gnome-on-ubuntu)

## Use the top panel

Open the Panora icon in the GNOME top panel to control playback while the
packaged service runs. **Open Panora** raises the app, including when its
window is minimized or on another workspace. The controls stay available with
the window closed and return when the service restarts. If Panora reports
invalid settings, you can still pause rotation while you repair them.

For Cover Flow and image actions, enable **Panora Panel** in **Extensions**.
After installing the package for the first time, sign out and back in so GNOME
discovers the extension. You can also enable it from your GNOME session:

```sh
gnome-extensions enable panel@panora.vadim82.github.io
```

The center card shows the accepted wallpaper. Select an angled side card to go
back or forward, or press **Left** or **Right** with focus in the preview strip.
The panel gives just-changed previews a short retry while the next wallpaper
is prepared. A busy or timed-out read keeps the matching thumbnail while
the panel retries. Each card handles missing content independently.
A side card with only an arrow can still navigate. **Tab** moves
between controls and reveals the focused icon's action. **Space** or **Enter**
activates a button, and **Esc** closes the popup. **Save** copies the displayed
wallpaper to the Save folder in Settings. **Exclude** skips it in future
rotations. If the service restarts or
the accepted image changes before an image action runs, reopen or refresh the
popup and review the wallpaper before trying again.

With **Panora Panel** disabled, **Ubuntu AppIndicators** provides a menu with
Previous, Next, Pause or Resume, and Open Panora. If both extensions are off,
the app and CLI still control playback. The optional video extension has its
own switch.

## Upgrade and remove

Panora updates with your regular APT upgrades. A running stock service
restarts with the updated executable, including when its old process finishes
starting during the upgrade. The helper waits up to 20 seconds for startup,
with each manager inspection bounded to five seconds, and rechecks the stock
unit and old executable before restarting. Stopped, customized and already
updated services stay untouched. Restart runs when the administrator's `policy-rc.d`
allows it or no policy is installed. If policy denies the restart or cannot
give an allow decision, the upgrade completes and the current service keeps
running until it stops or restarts. Panora keeps your sources, preferences,
history, and login setting. For direct downloads, verify and install each new
.deb the same way.

Close and reopen Panora to load the updated window. If you use Panora Panel or
Panora Video Wallpapers, sign out of GNOME and back in to load the updated
extensions.

The APT feed lists the current and previous release. For recovery, run
`apt list --all-versions panora` and pick a previous version.
Install it with `sudo apt install --allow-downgrades panora=VERSION`, using
the full package version shown by APT. A verified .deb from GitHub Releases
also works with `--allow-downgrades`.

To uninstall, run `sudo apt remove panora`. To remove the update source
as well, delete its source file and keyring, then refresh APT.

```sh
sudo rm /etc/apt/sources.list.d/panora.sources /etc/apt/keyrings/panora-archive.asc
sudo apt update
```

Package removal stops packaged playback and keeps your
[Panora data](configuration.md#default-file-locations).

For startup failures, run `journalctl --user -u panora.service -b` from your
desktop session. The installed service requires the graphical session and
writable light and dark wallpaper settings.

## Build an Ubuntu package

Use an Ubuntu 26.04 amd64 build environment with the Go, Node, and Corepack
versions pinned by the repository. Install `build-essential`, `git`,
`pkg-config`, `libgtk-3-dev`, `libwebkit2gtk-4.1-dev`,
`libglycin-2-dev`, `desktop-file-utils`, `dpkg-dev`, and `libglib2.0-bin`.

```sh
packaging/ubuntu/build-release 0.0.0 "$PWD/build/ubuntu-release"
```

The build produces a .deb, SHA-256 file, and source revision receipt.
Use the [installed validation guide](installed-release-checklist.md#headless-ubuntu-guest)
to verify a package in a guest before publishing.

For a direct CLI build, compile the GNOME Fit helper and put it on PATH:

```sh
mkdir -p build
cc -O2 integrations/gnome/still/image-size.c -o build/panora-gnome-image-size \
    $(pkg-config --cflags --libs glycin-2 gio-unix-2.0)
export PATH="$PWD/build:$PATH"
mise exec -- go test ./internal/desktop -run TestGNOMEGlycinOrientation -count=1
```

The installed package supplies this helper under `/usr/lib/panora/`. A direct
build without it offers Automatic and Crop.
