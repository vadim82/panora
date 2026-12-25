# Native interface

The native window shares playback and preferences with the CLI and shell
controls. The Linux window uses Paper for light appearance and Midnight
when the webview reports a dark appearance preference.

On macOS, Panora follows the system’s light or dark appearance and uses system
typography, a compact toolbar, neutral buttons and blue focus and selection
states.

Settings uses the same layout on Linux and macOS. Short labels and controls
share rows where space permits and stack in smaller windows. The desktop
framing preview sits alongside Picture fit controls at normal window widths
and below them in a narrow window.

In an Omarchy session, the window follows the active theme while it is open.
The theme colors the window, panels, dialogs, text, borders, and controls.
Panora checks text and button labels at 4.5:1 contrast and control boundaries
and selection indicators at 3:1. It substitutes readable colors for missing or
low-contrast accents and uses Paper or Midnight if the theme cannot supply
readable foreground and background colors. Theme changes preserve focus,
unsaved edits, and playback. Saved Wallhaven swatches retain their colors.
**Use theme palette** copies the current swatches into the search draft on
request.

## Everyday use

The title and navigation tabs stay visible as you scroll each section.
Tab moves through Now, Sources and History, then any recovery button and
Settings. This order stays the same when the header wraps.

- **Now** shows the whole last accepted wallpaper in the center of the
  wallpaper strip. Click the left or right navigation button, or use Left and Right
  while the strip or a navigation card has focus. The angled side cards show cached previews when available, with chevrons for
  navigation. They load independently of the center image and move below it
  in a narrow window. A play badge marks video previews on either side.
  Keyboard focus highlights the navigation control while
  keeping the current wallpaper and its menu in front. Now reuses
  recently decoded previews for matching images.
  A ready neighbor moves immediately while Panora applies the wallpaper.
  Repeated input can move up to two positions from the accepted image while
  a change is in progress. Panora keeps the latest destination and applies it
  after any desktop write already underway. Image details and history follow
  desktop acknowledgement. Now retries temporary preview failures while
  loading. Next selects a fresh image once forward history ends. The image details show
  its resolution, aspect ratio, and saved search name when available.
  Use **Pause rotation** to stop scheduled changes and keep manual navigation
  available. The **⋮** menu sits in the upper-right corner of the preview and
  opens above the neighboring cards. It
  offers **Save**, opens the original location or **Picture settings**,
  and lets you exclude the image. Restore exclusions individually in **History → Excluded**.
  If the wallpaper or service changes before Exclude is applied, review the
  current image before trying again.
- **Save** in **⋮ Image actions** keeps a full-resolution copy.
  The first save asks for a folder. Later saves reuse it, and **Settings → Save
  folder** lets you change the destination. Now confirms the save and names
  the folder. The confirmation and any retry options stay with the wallpaper
  you saved. To rotate saved wallpapers, add the folder from
  **Sources → Add folder**.
- **Sources** manages folders, saved Wallhaven and Alpha Coders searches, the active
  Omarchy theme, and inputs for installed providers. Open **Add source** to
  choose a source. Select **Start wallpapers** when a saved source is ready and
  no wallpaper has been displayed. While Panora checks the first sources,
  Start becomes available as soon as one is ready. If all sources are off,
  **Enable a source** on Now opens Sources and keeps the displayed image.
- **History** lists accepted images and supports replay. **Excluded** lists
  marked images, including those outside the retained history window. Restore
  clears its exclusion mark. History retries busy and timed-out previews
  once after reading the other cards. Repeated images share a preview.
  **Reload history** retries busy previews on the same page. A preview
  whose cached bytes are missing is shown as unavailable.
- Now, History and Excluded show saved Wallhaven titles when available.
  Without a title, Now uses the image ID as its heading and names Wallhaven
  in the details. History and Excluded show **Wallhaven · ID**.
- The **Settings** button with a gear opens preferences for timing, picture fit, shared
  image rules and storage.
  When a single display and a wallpaper preview are available, **Picture fit**
  estimates framing using the selected settings. The estimate does not change
  the wallpaper.
  **Shared image filters** sets minimum resolution and aspect ratio for sources
  that inherit [shared rules](configuration.md#image-rules-for-each-source).
  **Preview matches** checks local files and previously downloaded images.
  Unchecked images are reported separately. For a catalog count, open a
  supported source in Sources and choose **Check results**.
  **Aspect ratio tolerance (pixels)** applies to pixel-based aspect ratios
  across all sources and defaults to 10.
  Choose a resolution preset or use **Custom size**. **Startup** contains
  **Start Panora at login** and platform-specific service controls for
  [Omarchy](arch.md#install-upgrade-and-remove), [Ubuntu](ubuntu.md), and
  [macOS](macos.md#background-service-controls).
  At the bottom of Settings, **Storage usage** shows the playback cache path.
  **Configuration file** shows the active TOML path and opens it using the
  desktop. Omarchy uses its configured editor if the file has no associated app.

**Settings → Wallpaper timing** controls the interval and
[rotation mode](configuration.md#rotation-mode).

Open **Settings → About Panora** to see and copy the version of the running
app, including the exact Arch package version when installed from a package.
On macOS, **Panora → About Panora** opens the same screen. On Omarchy,
`panora-ui --about` opens it directly. About works while the background service
is stopped. A checkout build shows **Development build** with its source
revision when available.

## Sources manager

On its first launch with a fresh profile, the installed Omarchy app enables
the active **Omarchy theme** source and starts rotation when an eligible
wallpaper is ready. Use **Sources** to add folders or edit image rules.

On other fresh profiles, **Choose folder and start** saves the selected folder,
then displays its first wallpaper and starts rotation when that folder is
ready. Cancel in the picker to leave setup as it was. If the check takes longer,
the folder stays saved and **Start wallpapers** lets you continue later.
Setup also lists the installed providers available under **Add source**.

If only folders are enabled and every scan finishes empty, **No wallpapers
found** appears and **Start wallpapers** stays unavailable. Review the folder
path or image rules in **Sources**. Save changes to the path or rules, or take
the source out of rotation and include it again to trigger a new scan. When a
source is ready, choose **Start wallpapers**. An empty online check can leave
earlier results available. Panora explains this before you choose whether to
start with them.

To preview a Wallhaven search, open its editor in **Sources** and choose
**Check results**. Panora sends the draft to Wallhaven and shows the matching
thumbnails from the first page with provider-reported dimensions.
The editor keeps **Cancel** and the save action in view as previews expand.
Use **Add search to rotation** to save and enable the search. The check leaves
settings, the catalog and playback alone.

Each row shows the source name and a folder path or provider summary. Open
the editor to see the full details and check which image rules apply.
Search by name, path, query or type. Filter by **In rotation**, **Off** or
**Needs attention**. Open a row to edit its source. Panora asks before
discarding unsaved edits and keeps the editor open while you filter.
**Save** and **Cancel** return focus to the source row when visible.
If your search or filter hides a saved source, choose **Show saved source**
to clear both and focus that row.

Use a row’s **⋮** menu to include a source in rotation, take it out of rotation
or remove it. The menu works with the editor open or closed. An **Out of
rotation** label marks a source you have turned off. Removing
a source requires confirmation and keeps original files and wallpaper history.
Check the folder path or search details in the confirmation. An ID distinguishes
sources with identical labels.

Type a **Folder path** or use **Browse…** to pick one. Expand **Folder options**
for local image filters and scan settings.

In a Wallhaven search, leave **Search terms** blank to browse by filters alone.
Open **Filters** for tags, categories, and colors. Choose **Any (OR)** to match
at least one selected tag or **All (AND)** to require every selected tag.
New searches default to Any. Older searches keep their saved behavior. Enter
a tag name and press Enter or click **Add tag**. Choose a
[bundled suggestion](providers/wallhaven-tags.md) or **Browse Wallhaven tags**
to look up other tags. Click **×** to remove a tag without opening suggestions.
With no categories selected, Panora searches all
three search categories in the editor. **Content rating** defaults to **Any rating**.

**Add color** opens the Wallhaven swatches, a custom color control, and
**Use theme palette**. The palette action copies the current Omarchy swatches
into the draft. You can select up to six colors and remove each one before
saving. Wallhaven matches any selected color using its closest supported
swatches.

Under **Image rules**, use **Match my screen** to set the detected display’s
pixel dimensions as the minimum and use its aspect ratio. You can also
inherit shared rules, choose a minimum or exact sizes, and select aspect
ratios manually. **Similar to my screen** uses a 5% tolerance.

Open the **Omarchy theme** row to see the active theme, its palette, and the
total and eligible still counts. Use **View all** to browse the larger
collection. The common **Image rules** control starts with shared rules and
lets you save a custom minimum size or aspect ratio for this source.
In Automatic presentation, native theme stills fill the display as they do in
Omarchy. Choose Fit to show the whole image without cropping.

Use **Rename** to set a display name or clear it to show the search terms or
**Wallhaven**. Use **More settings** to adjust sort direction and the page limit.

Open **Source troubleshooting** to see **Source status** for enabled sources.
Warnings name the failure and show when Panora can check again if a retry time
is available. A provider-wide retry appears once above the affected inputs.
For each enabled saved Wallhaven search, the catalog count shows how many candidates Panora has
discovered and how many are eligible under the saved rules and exclusions.
If the screen shape can't be resolved, the discovered total is still shown.
The latest check's inspected count is reported separately. Catalog counts
refresh after successful discovery checks while Source status is open. Use
**Refresh status** to read current counts on demand.

While editing valid image rules for a saved, enabled search, **With your unsaved
rules** shows a catalog estimate after a short pause. The saved count stays
visible. The estimate reports unknown images and partial checks, and uses the
existing catalog without exclusions. Save changed search criteria before checking
the affected catalog. Saving or discarding the draft clears the estimate.

Use the saved eligibility count to see what can enter rotation under the
active rules. Use the draft estimate to see how a rule edit could change that
pool before saving. Both checks read the local catalog. Remote originals may
still fail validation when selected.

**Show Wallhaven URL** gives you a browser URL you can copy. Panora applies
local eligibility rules after discovery and validates originals when selecting
wallpapers. Now names the affected provider and its failure, and the
**Check sources** shortcut opens and focuses the troubleshooting disclosure.

A rejected rotation change retains the saved value and offers **Retry** in
the row’s actions. A revision conflict
or uncertain save requires **Reload settings** before another edit. Reload
preserves edited fields and refreshes untouched fields.

### Alpha Coders

Choose **Sources → Add source → Alpha Coders** and enter a personal API key.
Add approved tags with typeahead. The suggestion totals describe each tag’s
catalog before image filters. A saved search matches any selected tag. Use
**More options** for keyword search or **Highest rated** sorting.

Use **Image rules** to inherit your settings or choose a minimum-resolution
preset, a custom size, and an aspect ratio. **Similar to my screen** allows a
source-specific percentage tolerance. Set it to 0 for the exact screen shape.

Use **Check results** to inspect the current draft. The combined count excludes
duplicates across tags. The individual tag counts can overlap. A check reports
partial results when the page limit is reached or a request fails. **Show more
previews** reveals additional thumbnails from the pages already checked. Save
the source to include it in regular discovery. **Manage key** replaces or removes
the key shared by all Alpha Coders searches. See [Alpha Coders](providers/alpha-coders.md).

### Installed providers

Providers with a compatible [editor manifest](providers/editor-manifest.md)
appear under **Add source**. Panora renders their fields and keeps a rejected
or stale draft open for correction. Choose **Use shared rules** or **Customize
for this source** in **Image rules**. The shared option shows the size and
shape filters that apply to the draft. A saved source only rotates when both
the source and its provider are enabled. To enable a disabled provider,
open the configuration file from Settings and set `enabled = true` in the
corresponding `[[providers]]` table.

Click an empty field with autocomplete to see popular suggestions if the
provider offers them. Type at least two characters to narrow the list.
A total beside a tag counts images in the provider’s catalog before your
other filters. Only the tag name is saved. You can also type a value and
press Enter to add it manually. Add or clear a typed value before
checking results or saving. Use Down Arrow to reopen suggestions.
Removing a tag moves focus to the next tag or back to the input.

Panora sends the provider an empty prefix on focus and the typed prefix
after a short pause, even before you save the source. The provider may use
an online service to find suggestions.

Choose **Check results** to see how many wallpapers match your current
settings. You can check a draft before naming it. A name is required to
save it. Panora checks catalog dimensions against
your image rules. A provider may contact its online service. Panora does
not download full wallpapers or start rotation. The count appears before
optional thumbnails. Previews may be skipped if the provider is busy.
Up to three examples appear below the count. Choose **Show more previews**
to see up to six. Changing a filter or leaving the editor cancels the check
and clears the previous result. Choose **Check results** again to update it.
If a complete check finds no matches, try the suggested filter change.

The count uses catalog information. When Panora downloads an image for
rotation it checks the actual dimensions. An image that hasn’t been
downloaded yet can still play.

## Recovery and accessibility

When the window reports reduced motion, Cover Flow switches previews without
sliding them. **Applying wallpaper…** remains visible while the request is
pending. Now announces the accepted image after the desktop responds.
Changes to the next scheduled time alone stay quiet.

History and Excluded distinguish repeated titles on the same page by their
position in the accessible names of headings and actions. In Sources, the
Edit and Actions names include the identifying details even when a narrow
window shortens a path. Press Escape in an unchanged editor to return to
the source row.

From Now and History, review desktop errors under **Desktop integration**.
For image rule errors, the review button opens **Image filters** in Settings
or the affected source’s image rules when it has its own filters.
If the first wallpaper has yet to appear or its source was turned off,
Now checks the enabled sources. It opens shared rules when all inherit,
the sole active override when applicable, or Sources for a mixed set.

Connection and settings-load problems remain visible across screens. An ordinary
poll can report that saved settings have changed or are invalid. Use **Reload
settings** after correcting invalid settings to restore editing while keeping drafts.
Opening Settings checks current display geometry for its image controls.
The window keeps labeled last-known details through a disconnect and disables
actions that need fresh state. A failed save is never replayed automatically.
Keyboard focus returns to Retry or the active heading after explicit recovery,
unless it has already moved elsewhere. Errors identify their fields and open
collapsed options before focus moves.

If a wallpaper application is unconfirmed, inspect the desktop. Use **Next**
or **Previous** on **Now** to establish a confirmed wallpaper before you resume
rotation. If no wallpaper has been accepted yet, use **Next wallpaper** on
**Now** to recover the first change.

Closing the window leaves installed playback running. Use the installed
service controls to stop it. The
[frontend guide](frontend.md#review-the-native-window) covers keyboard,
accessibility and narrow-window development checks.

## Omarchy bar

The packaged service adds the button on Omarchy 4.5. It appears while the
service runs, including at login if you enable **Start Panora at login**.

The [optional bar plugin](../integrations/omarchy/README.md) provides a bounded
Cover Flow preview of the last accepted image. Its resolution and aspect ratio
appear below, followed by the provider and source name when available. Click
a side card or use Left or Right in the focused popup to change wallpaper. The
strip scales with the popup and keeps navigation available when a thumbnail is
missing. Use the rotation control below the preview to pause or resume.
The popup lists **← Previous** and **→ Next**. The same row as **Pause** or
**Resume** has **Save** and **Exclude** icon buttons with tooltips. Save uses the
save folder from Panora Settings. Exclude keeps the current wallpaper on screen
and skips it in future rotation.
**Open Panora** launches the main window when the native client is configured.
The popup follows the active Omarchy palette, typography and control styling. Right-click
the button, or press Menu or Shift+F10 in the wallpaper popup, for **Open Panora**,
**About Panora**, **Hide from bar**, and **Quit Panora**. Hide disables the bar
widget and leaves rotation running. Re-enable it in Omarchy's Plugins settings.
Quit stops the background service, closes its open Panora windows, and hides the
button. The wallpaper and startup preference persist. To keep the service from
starting on the next login, clear **Start Panora at login** in Settings before
quitting. When an apply result is uncertain,
use Next or Previous to recover before resuming automatic rotation. Use the full
window for setup, Sources, History and Settings.
