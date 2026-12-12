# Panora on macOS

## Install with Homebrew on Apple silicon

Install Xcode Command Line Tools and [Homebrew](https://brew.sh/). The tap and
trust commands are a one-time setup. Homebrew builds and signs Panora locally,
including the desktop app and the `panora` CLI.

```sh
brew tap vadim82/panora https://github.com/vadim82/panora.git
brew trust --formula vadim82/panora/panora
brew install panora
open "$(brew --prefix panora)/libexec/Panora.app"
```

If you used the previous private cask, first [prepare Panora for
removal](#data-replacement-and-removal) and quit the app. Run
`brew uninstall --cask panora` and `brew untap vadim82/panora`, then follow
the new tap commands above.

Run `brew upgrade panora` to upgrade the public formula. A running managed
service switches to the new version automatically and keeps your **Start Panora
at login** setting. If the window was already open, it shows the new version the
next time you open it.

When upgrading from Panora 0.8.1 or earlier, quit the window if it was open and
open the new app once after upgrading. This updates its background service
registration and preserves the login setting.

## Download an Apple silicon build

When a [GitHub release](https://github.com/vadim82/panora/releases) includes
an Apple silicon ZIP, download it with `SHA256SUMS.macos-arm64`. Run this command
beside both files before extracting the ZIP and moving `Panora.app` into
`~/Applications` with Finder.

```sh
shasum -a 256 -c SHA256SUMS.macos-arm64
```

The build receipt lists the minimum macOS version. These ZIPs are ad-hoc signed
and unnotarized. Gatekeeper may block the downloaded app. The
[macOS development guide](macos-development.md) also covers local builds.

## Set up wallpapers

Follow the [native interface guide](ui.md#sources-manager) to start rotation from
a folder or a saved Wallhaven search. When you visit another ordinary Desktop
in Spaces, Panora reapplies its current wallpaper there. See
[desktop integration](desktop.md#macos) for the verified Spaces scope.

Local folders can include silent H.264 MP4s. The video loops on your desktop.
Set the **Pause video at screen coverage (%)** threshold under
**Settings → Desktop integration**. The default is 85, and 0 disables coverage
pausing. Cover Flow and History show still previews.

## Menu bar and Settings

The installed service shows one Panora icon in the menu bar, including when
it starts at login. Closing the main window or pressing **⌘Q** quits the window
app and removes it from **⌘Tab**. The menu bar popover and rotation stay
available. Click the Panora icon to open Cover Flow. The last accepted
wallpaper appears in the center with its name, source, resolution and aspect
ratio when available. Angled cards show cached Previous and Next previews.
Previous comes from History. Next shows the prepared wallpaper or, when no
choice is prepared, the next entry in History. Panora reads thumbnails only
while the popover is open. It retries busy or timed-out reads for up to
12 seconds for the center and three seconds for each neighbor. Closing
the popover cancels these reads. A missing thumbnail leaves the corresponding button
available whenever the service can navigate in that direction.

Click a side card to close the popover and select the previous or next
wallpaper. To browse with the popover open, press **Left Arrow** or
**Right Arrow** while it has focus. The center preview and details follow the
wallpaper the service accepts, including changes made from the app or CLI.
Accepted changes slide into place from their navigation direction. macOS
**Reduce Motion** keeps the transition still. Use **Pause rotation** or
**Resume rotation** to control automatic playback. **Open Panora** reopens
the main window. Press **Escape**, click the Panora icon again, or click the
desktop or another app to dismiss the popover.

Open **⋮** on the center card to **Save** a full-resolution copy of the wallpaper. The
popover confirms the save or tells you when a copy already exists. Choose or
change the destination in **Settings → Save folder**. **Exclude** keeps the
wallpaper on the desktop and skips it in future rotation. To restore it, open
**History → Excluded** in the main window. If the service cannot confirm an
action, check the Save folder or **History → Excluded** before trying again.

The **⋮** menu and the menu bar icon’s context menu offer **About Panora**
and **Stop Service & Quit…**. Stop removes the menu bar icon.
Stopping the service from Settings or the CLI also removes the icon.
The last wallpaper and the login preference stay in place.

Open Settings from **Panora → Settings…**, press **⌘,**, or select the gear at the
top right of the window. To launch the service on future logins, turn on
**Start Panora at login** under **Startup**. It’s off by default.

## Background service controls

Open **Settings → Startup → Background service** to start or stop the service. Reopen
the app or select **Start service** if it has stopped. If switching Desktops
stops updating the wallpaper, Panora retries its Spaces connection in the
background and updates the active Desktop when it reconnects.
If you started a separate service, stop it where you started it before starting
the managed service from Panora.

Choose **Open logs folder** in the same settings section to find
`~/Library/Logs/Panora/service.log`.

## Data, replacement and removal

Before moving, manually replacing or uninstalling Panora, select
**Prepare to move or remove app…** in **Settings → Startup → Background service**.
Confirm to stop the managed service and remove its login registration. A separately
started service keeps running. Then quit
Panora and move or replace the complete app in Finder.

Your settings, history, exclusions and original images stay in place. Opening
a moved app registers its new location. If you already deleted the app and its
login entry remains, reinstall and reopen Panora to run the same preparation.
[Panora file locations](configuration.md#default-file-locations)
