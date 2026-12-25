# Centered Fit

Fit preserves the whole image. On Omarchy, Panora centers it on a black
background without enlarging it by default. The native shell displays it.

## Commands

Create a [valid configuration](configuration.md#user-configuration) before using
these direct-apply diagnostics:

```sh
go run ./cmd/panora debug set /absolute/path/image.jpg
go run ./cmd/panora debug set /absolute/path/image.jpg --fit contain
go run ./cmd/panora debug set /absolute/path/image.jpg --fit contain --upscale
go run ./cmd/panora debug set /absolute/path/image.jpg --fit crop
```

Saved `desktop.fit` defaults to `auto`; `desktop.upscale` defaults to false.
Flags override those settings for one invocation. On Omarchy and macOS,
contain preserves the whole image. Automatic uses the same behavior except
when playing a still from the Omarchy theme source with enlargement off.
In that case Omarchy fills the display using its native crop. Automatic also
uses native crop when more than one output is active or an output is rotated,
with enlargement off.
On Ubuntu, [GNOME](#ubuntu-gnome) retains its current native placement in Automatic.
[Noctalia](#noctalia) controls placement through its desktop settings.

Containment keeps the entire image within the monitor and preserves its aspect
ratio, with integer rounding of at most one pixel. Unused space is opaque black.
Transparent PNG pixels are composited onto black as well. Smaller images retain
their original pixel dimensions unless `--upscale` explicitly permits enlargement.
This can produce padding on all four sides. Larger images are reduced to fit.
Native `--fit crop` sends the original path directly to Omarchy and lets it crop
and scale globally. Combining crop with `--upscale` fails rather than ignoring
the flag. Unknown modes, including stretching, fail before backend resolution.

`debug set` bypasses playback filters and history. See
[runtime desktop settings](configuration.md#runtime-desktop-settings) and
[startup overrides](configuration.md#startup-flags-and-persisted-settings)
for service preferences.

## Ubuntu GNOME

**Automatic** sets the light and dark wallpaper to the selected still and leaves
GNOME’s current placement and background colors in effect. **Crop** selects
GNOME’s native zoom and fills each active output proportionally, including in
mixed layouts. Both choices work without a Mutter geometry query.

**Fit** requires one unrotated output. Panora reads its backing-pixel size from
Mutter, including at fractional scale. It centers a small image at native size,
fits a larger one proportionally, and sets the padding to solid black. **Enlarge
smaller images** selects GNOME’s native proportional scaling for every size.
Before dispatch, Panora checks the output, size, scale and transform again.
After an output change, the next wallpaper action uses the new layout.

GNOME receives the original image for all three modes. For downscale-only Fit,
Panora checks its pixel dimensions. If a 90° turn would change whether the
image fits, the Ubuntu package’s helper reads its oriented dimensions with
Glycin, the image loader Mutter uses. This selects native centering or native
proportional scaling without creating another image. The metadata query has a
three-second timeout and accepts files up to 128 MiB.

Crop requires writable `picture-options`. Fit also requires writable
`color-shading-type` and `primary-color` for black padding. Both wallpaper URI
slots must be writable for every mode. Panora confirms each setting it writes
before acknowledging the wallpaper to History. Videos always use the extension’s
own per-output crop.

## Noctalia

The desktop controls placement. Use `desktop.fit = "auto"` and
`desktop.upscale = false`. Noctalia assigns one image globally and does not
expose display geometry to Panora.

## macOS

macOS uses AppKit's native placement modes. With enlargement off, the helper
reads the image's oriented pixel dimensions and compares them with each screen's
backing dimensions. An image that fits is centered at its original size. An
image larger than either display dimension is scaled proportionally to fit.
Turning enlargement on uses proportional Fit for any image size. Both Fit modes
request black padding. Crop uses AppKit's proportional fill and allows clipping.
AppKit's wallpaper API does not support a single downscale-only mode.
[AppKit image scaling options](https://developer.apple.com/documentation/appkit/nsworkspace/desktopimageoptionkey/imagescaling).

Panora sends the original cached image to AppKit. macOS Fit requires no
additional rendered-image cache. See [helper setup and scope](macos-development.md#cli-only-development)
and [desktop integration](desktop.md#macos) for current Spaces coverage.

## Monitor support and preparation

Omarchy queries `hyprctl monitors -j` with a three-second timeout. Fit requires
exactly one enabled, unrotated monitor with valid dimensions and scale.
Disabled outputs are ignored. Explicit Fit rejects multiple outputs and
rotated or flipped outputs before wallpaper application. Automatic and Fit
both require a valid monitor query. Explicit Crop uses Omarchy's native global
scope without querying monitor geometry.

The canvas uses the monitor's native pixel dimensions.
JPEG, PNG, and static WebP headers and full decoding are checked; both the source and canvas are
limited to 64 million pixels before allocation. `golang.org/x/image/draw` supplies
[ApproxBiLinear scaling](https://pkg.go.dev/golang.org/x/image/draw#ApproxBiLinear).
Decoded images are not automatically oriented from EXIF metadata.

When a validated playback JPEG already matches the monitor's pixel dimensions,
Panora can send the cached file directly. It rechecks the file hash and requires
YCbCr color with no APP1 through APP15 markers, which could carry orientation
or color information. This works with enlargement on or off. Native JPEG
decoding can produce small color differences. Other inputs, including PNGs
with transparency and images passed to `debug set`, keep the PNG render path.

After preparation, a second monitor query must match name, dimensions, and scale.
A changed monitor configuration fails with a retry message. Application then uses
the existing native setter's five-second timeout and one-second `WaitDelay`.
Cancellation is checked between synchronous image-processing stages. After a
display change, request another wallpaper: Panora does not reapply automatically.

## Capability inspection

Clients can read [desktop capabilities](socket-api.md#desktop-capabilities) through the
running service before offering presentation controls. On Omarchy, centered Fit
and enlargement are available for one valid unrotated monitor. Automatic is
available with valid geometry and uses native crop on other layouts. Explicit
Crop remains available when geometry is unavailable. The snapshot reports detected dimensions,
scale and transform, but topology may change after inspection; application still
rechecks the actual target before using a prepared image.

macOS reports oriented backing pixels for
[Match monitor](configuration.md#match-monitor), with scale reported separately.
AppKit placement covers connected screens in their current Spaces.
The API reports global assignment for all adapters.

## Generated files

Fit results live in the [rendered-image cache](configuration.md#default-file-locations).
The root must be absolute. Fit writes uncompressed PNGs for faster preparation
and display, with the same decoded pixels as compressed PNGs. Larger files
can reach the byte limit sooner. See the
[Fit encoding comparison](verification.md#fit-encoding-comparison).

For repeat Fit requests, Panora hashes the input bytes and looks up the render by
source hash, output dimensions, enlargement setting, and renderer version. A
verified hit refreshes the file's age without opening an image decoder or
rewriting the PNG. Missing or corrupt renders are regenerated. Diagnostic inputs
larger than 128 MiB use the direct render path.

Panora publishes complete PNGs atomically. The filename records the lookup key
and the SHA-256 digest of the rendered bytes. Original files keep their contents
and paths. Failed encoding or publication removes temporary files. A later
monitor or setter failure can leave a complete unused result.

Omarchy's background link points to the rendered PNG or the matching
playback JPEG. Keep the target after Panora exits and across shell restarts.
Playback protects current and pending files in its own cache.

Fit cleanup runs before preparation and application under a process
lock held through the native setter. It keeps at most **20 generated files and
512 MiB**, evicting the least recently modified first. Reusing a rendering refreshes
its age. These limits are separate from the playback cache budget.
The current native background, requested input, and prepared next image are
protected. If protected artifacts alone exceed the budget, application fails
instead of removing them. Preparation can temporarily exceed the budget by one
image; a crash or cancellation is cleaned up on a later Fit application.

Panora manages regular PNGs named with a lowercase SHA-256 lookup key and
digest separated by a hyphen, older single-digest PNGs, and its
`.fit-<digits>.png` temporary files. Cleanup removes stale temporary files.
Unknown files, directories, and symlinks stay outside the quota. Crop and other
backends skip Fit generation and cleanup.

To protect the displayed image, cleanup resolves the native setter's
`~/.local/state/omarchy/current/background` link, independently of `XDG_STATE_HOME`.
Cleanup fails before application if an existing link is dangling or unreadable.
The link is refreshed before each removal. Concurrent native theme changes do
not honor Panora's lock, so cleanup cannot make a native change and deletion
atomic; lifecycle behavior still requires desktop validation. All Panora Fit
applications serialize through the same cache lock, even with different state files.

History retains the original image identity, so Panora can regenerate an
evicted Fit PNG. See [Omarchy verification](verification.md#omarchy-and-linux) for physical
Fit checks on the supported single-display setup.
