# Platform status

See [supported sources](../README.md#mix-your-collection-with-new-wallpapers)
for formats and providers. The CLI and desktop app share the same service.

## Platform coverage

| Platform | Available | Coverage limits |
| --- | --- | --- |
| [Omarchy on Arch x86-64](arch.md) | Native Wayland window, graphical user service, static rotation, centered Fit on one unrotated monitor, and optional bar controls. Installed first use passed on a physical desktop. A KVM guest passed global crop rotation and virtual output reconnect on a mixed layout. | Physical sleep with the packaged service, physical dock reconnect, broader display and GPU coverage, and [Orca announcements](verification.md#linux-keyboard-and-screen-reader-checks). |
| [Ubuntu 26.04 LTS amd64](ubuntu.md) | Native .deb with GNOME Wayland static rotation, AppIndicator panel controls, optional login startup, and a shared wallpaper across light and dark appearance. Crop rotation and logical output re-enable passed on landscape and portrait virtual outputs. The optional GNOME Shell 50 extension plays a single video across active Wayland displays with two quality profiles. | Automatic uses GNOME placement. Fit, enlargement, and Match monitor require one unrotated output. Physical multi-display playback, physical sleep, [Orca announcements](verification.md#linux-keyboard-and-screen-reader-checks), and Ubuntu 24.04 remain outside the verified scope. |
| [macOS on Apple silicon](macos.md) | Build from source for the build host's macOS version. Installed playback, native window and menu bar, login startup, Fit at 2× and restoration on two ordinary Desktops passed in a macOS 27.2 guest. Physical recovery checks used a foreground service on macOS 27.2.1. | External display reconnect, full-screen Spaces, broader display coverage and [Orca announcements](verification.md#linux-keyboard-and-screen-reader-checks). A public signed and notarized binary is not yet available. |
| Niri with Noctalia | Experimental global static-wallpaper adapter. One wallpaper change was observed. | Installed rotation, service lifecycle, presentation and restoration. |

On Ubuntu, the optional [Panora Panel](ubuntu.md#use-the-top-panel) adds
Cover Flow and image actions to the top panel.

See [desktop integration](desktop.md) for adapter behavior and
[verification](verification.md) for the scope of the trials.
See [#191](https://github.com/vadim82/panora/issues/191) for installed Apple
silicon multi-display and physical Omarchy and macOS wake and reconnect checks.
