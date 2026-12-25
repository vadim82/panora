# Desktop integration

Panora sends validated wallpapers to the desktop adapter and records accepted
requests in History. Check the display to verify placement. The current
still wallpaper stays visible when playback or the service stops. External changes
and `debug set` bypass History. An uncertain apply pauses rotation until you
recover it.

## Omarchy

Omarchy's shell owns wallpaper presentation. Panora uses the native background
setter and leaves the selected theme palette intact. Centered Fit supports
one unrotated monitor at a time, with black padding and optional enlargement.
Automatic uses the shell's global crop on detected multi-monitor and rotated
layouts when enlargement is off. See [Fit](fit.md) for geometry
and cache behavior.

Silent local MP4s use Omarchy's native video placement and loop policy. The
still-image Fit and upscale settings do not apply to videos.
When switching between two videos, Panora asks a ready OWE renderer to
switch directly and updates the shell's selected background under the
Omarchy theme lock. This avoids leaving a frozen frame over the new video.
The normal setter handles stills, theme intros and direct CLI debug sets.
After dispatch, a missing acknowledgement from either OWE or the shell
leaves the change unconfirmed without retrying it.

Panora pauses its active video when visible window rectangles cover at least
85% of each powered display. Overlapping windows count once. Panora resumes
below the configured threshold with a margin of three percentage points
(at least 1%) so minor layout changes do not repeatedly start and stop the
video. The wallpaper holds its current frame. Panora leaves OWE's native
pause rules and its own rotation schedule in effect. Use **Settings →
Desktop integration** to change the percentage or set it to 0 to disable
coverage pausing. This policy applies to videos selected by Panora.

With the **Omarchy theme** source included, each native theme activation starts
a new rotation interval after the shell reports that its opening intro and
reveal have finished. This also gives a native still or video an interval in
mixed rotation. The service checks the theme generation under Omarchy's native
theme-switch lock before dispatching a wallpaper. Obsolete choices are dropped,
including choices made before a quick return to the same theme.

A theme switch preserves pause. A stopped service stays stopped. When the
installed service creates its first settings file, it can display a still
as soon as the native intro and discovery finish. On subsequent starts the
service gives the current theme a full interval. Manual native background
changes within the active theme keep their ordinary Omarchy behavior and do
not restart Panora's interval. An explicit **Next** can resume selecting from
enabled sources. History records Panora's accepted requests.

Use the [Arch package guide](arch.md) for local builds and installation. The
[optional bar integration](../integrations/omarchy/README.md) uses the same
running service as the native window and CLI. Review shortcuts for conflicts
before enabling them.

Ordinary-session checks cover native keyboard folder selection, physical
shortcuts, bar restart/reconnect, theme retints and handoff, and attended
suspend/resume. See [verification](verification.md) for fixture and hardware
boundaries and [status](status.md) for installed coverage.

The shell keeps the globally cropped still when an output reconnects. That
reconnect leaves Panora's History and rotation schedule in place. When moving
from one monitor using centered Fit to multiple monitors, the next
Automatic wallpaper change uses the native crop for the new layout.

## GNOME on Ubuntu

Panora checks for GNOME Shell on the session bus and checks whether both
wallpaper URI slots are writable. Automatic keeps GNOME’s native placement.
Crop fills each output, and Fit centers the whole still on black on one
unrotated output. Panora checks explicit placement settings and Fit geometry
before recording an intent. It confirms the placement settings it writes and
both light and dark URIs before accepting History. A failed or unconfirmed
write uses uncertain-apply recovery. See [GNOME picture fit](fit.md#ubuntu-gnome).

With the optional GNOME Shell 50 extension enabled, Wayland outputs share a
looping silent H.264 MP4. The renderer decodes one stream and crops the frame
independently to each output. The default caps decoding at 960 × 540 and
20 frames per second. **Higher quality** in the extension preferences caps
the stream at 1280 × 720 and 30 frames per second. For example, a 320 × 180
square-pixel clip produces 320 × 180 RGB frames in either profile. The
decoder accounts for rotation and pixel aspect ratio. If the shorter side
would be under two pixels, both sides grow proportionally up to the profile
limit. The decoder rounds each side to the nearest even dimension, at least
two pixels. Rounding can change the shape of very small frames. GNOME scales
each copy to fill its output.

The renderer holds the current frame when ordinary application windows cover
at least 85% of every active output. It clips each window frame to the output
and counts overlaps once. It samples the current workspace twice per second
while a video is active, including windows visible across workspaces. If any
output drops below the threshold minus three percentage points (at least 1%),
animation resumes. Above 256 visible windows the renderer leaves animation
running to bound work on the Shell thread.

Change **Pause video at screen coverage (%)** under **Settings → Desktop
integration**. The change takes effect on the current clip. Use 0 to keep
animating even behind fullscreen windows. Overview, lock and system sleep
still suspend decoding. Mutter's display power-saving modes also hold the
frame, including while the session is unlocked. Older service or extension
versions retain fullscreen-only window detection. History and the rotation
interval stay with the service. Switching to a still, disabling the extension
or stopping the service removes the video layer. The service restores the accepted
clip from cache when the renderer returns after startup, unlock or re-enabling
the extension. If a replacement cannot present its first frame and explicitly
reports failure, the previous selection, pause setting and history stay in
place. A later quality change can retry the accepted clip. A missing reply
pauses rotation for uncertain-apply recovery.

If the decoder stops unexpectedly after accepting a clip, **Now** and
`panora status` report that GNOME stopped playing the current video. History,
pause and the next rotation time stay in place. Choose **Display again** in
History to retry the clip or **Next** to select another wallpaper.

GNOME keeps its saved still underneath the video layer. Cache cleanup preserves
the files named in the light and dark wallpaper settings, including after a
service restart. Accepting a new still replaces both settings and makes the
previous backing file eligible for eviction.

See [Ubuntu installation and startup](ubuntu.md#animated-wallpapers).

The packaged service also supplies a [top-panel menu](ubuntu.md#use-the-top-panel)
with Cover Flow and accepted-image actions through the optional Panora Panel
extension. Ubuntu AppIndicators provides the playback menu when Panora Panel
is disabled. Both use the same playback service as the window and CLI.

## Noctalia

On Niri with Noctalia, Panora requests a global image through Noctalia IPC.
See [placement options](fit.md#noctalia). An initial trial confirmed
one wallpaper change. Broader
rotation, lifecycle and restoration still need an installed trial.

## macOS

Panora's video helper plays silent local MP4s in click-through windows below
the desktop icons. Videos use centered crop-to-fill. Cover Flow and History
show still frames. The previous system wallpaper is visible when Panora
stops or the video helper exits. When the service starts with a video accepted
in History, it restores that clip after the desktop session reports ready.

Panora freezes the video at its current frame when ordinary app windows cover
at least 85% of each powered display. Overlapping windows count once, and
animation resumes below the threshold with a margin of three percentage points
(at least 1%). Set the percentage or turn coverage pausing off with 0 under
**Settings → Desktop integration**. This pause does not change the rotation
interval. Videos also pause while the display sleeps. Playback occurs in the
user's desktop session.

The Swift companion submits the image to AppKit for each connected screen in
its current Space. After a Space switch, wake, or display reconfiguration, the
service reapplies the latest accepted cached image without advancing History
or rotation.
Panora checks the accepted cached file against its recorded hash before
handing the same bytes to AppKit.
This also works while paused. The helper groups switch notifications within
a 25 ms window. The service coalesces queued switch events and allows a
follow-up when another switch arrives during an apply. Stop joins the
observer before releasing ownership. If the observer times out or exits, the
service retries after one second, doubling the delay up to 30 seconds. Once
it reconnects, the service reapplies the accepted wallpaper to the active
Space to catch a missed switch. If a later screen fails, earlier screens
may already have changed.

AppKit's wallpaper getter and setter take a screen and expose no Space
selector. The verified scope is two visited ordinary Desktops on one display.
Full-screen Spaces, multiple displays and all inactive Desktops still need
separate visual evidence. [AppKit wallpaper API](https://developer.apple.com/documentation/appkit/nsworkspace/setdesktopimageurl%28_%3Afor%3Aoptions%3A%29).

Use the [macOS app guide](macos.md) for the bundle, background service and
startup controls and [CLI-only helper builds](macos-development.md#cli-only-development).
See [status](status.md) for remaining installed verification.
