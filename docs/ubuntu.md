# Panora on Ubuntu

The Ubuntu package targets **Ubuntu Desktop 26.04 LTS, amd64, GNOME Wayland**.
Panora applies still images through GNOME and uses the same wallpaper in light
and dark appearance.

## Install and start rotation

Download the `panora_<version>-1_amd64.deb` file and
`SHA256SUMS.ubuntu-amd64` from a [GitHub release](https://github.com/vadim82/panora/releases)
that includes the Ubuntu package. Save both files in an empty directory.

```sh
sha256sum --check SHA256SUMS.ubuntu-amd64 &&
  sudo apt install ./panora_*_amd64.deb
```

Open **Panora** from **Show Apps**. Choose a local image folder or add a saved
online search. Panora keeps rotating after you close the window. Turn on
**Settings → Startup → Start Panora at login** to start rotation after future
logins. This option is off on a fresh install.

## Upgrade and remove

Download and verify the next Ubuntu package, then install it with the same
command. A running stock service restarts with the updated executable.
User sources, preferences, history, and login enablement are preserved.

To uninstall, optionally clear **Start Panora at login** first, then run
`sudo apt remove panora`. Removal stops packaged playback and keeps the user's
Panora data. See [configuration paths](configuration.md#default-file-locations).

For startup failures, run `journalctl --user -u panora.service -b` from your
desktop session. The installed service requires the graphical session and
writable light and dark wallpaper settings.

## Build an Ubuntu package

Use an Ubuntu 26.04 amd64 build environment with the Go, Node, and Corepack
versions pinned by the repository. Install `build-essential`, `git`,
`pkg-config`, `libgtk-3-dev`, `libwebkit2gtk-4.1-dev`,
`desktop-file-utils`, and `dpkg-dev`.

```sh
packaging/ubuntu/build-release 0.0.0 "$PWD/build/ubuntu-release"
```

The build produces a .deb, SHA-256 file, and source revision receipt.
Use the [installed validation guide](installed-release-checklist.md#choose-an-isolated-test-environment)
to verify a package in a guest before publishing.
