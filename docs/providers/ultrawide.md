# Ultrawide Wallpapers

This experimental provider uses [markpendlebury’s collection](https://github.com/markpendlebury/ultrawide-wallpapers)
and its [published catalog](https://markpendlebury.github.io/ultrawide-wallpapers/wallpapers.json).
It needs no account or Reddit connection. The service must be built with the
`ultrawide` Go tag. Distribution builds omit it pending review of automated
access, hosting limits, attribution and image reuse. No wallpapers are bundled.

For development, build the service with
`mise exec -- go build -tags ultrawide -o build/panora-ultrawide ./cmd/panora`.
Use the [isolated test environment](../installed-release-checklist.md#choose-an-isolated-test-environment)
and the matching [native client](../frontend.md#native-build-and-review).

## Browse before saving

1. Choose **Sources → Add source → Ultrawide Wallpapers**. **Open gallery**
   opens the upstream website. **Load catalog** fetches the shared metadata
   (about 5 MB in the December 2026 sample). The first **Check results** or
   enabled search can also load it.
2. Leave the search empty to browse the whole collection. Every search word
   must appear somewhere in the title, description, keywords or author.
   Add tags by typing or picking a suggestion. Counts apply the text, AI and
   image rules before tag selection. Tags match whole keywords, ignoring case.
3. Choose **Image rules** to inherit shared preferences or override them.
   For a 5120×1440 display, try a 5120×1440 minimum and 32:9. Panora uses
   dimensions and your tolerance, so counts can differ from the gallery label.
4. Choose **Check results**, then **Show more previews** for the next 24.
   Open a thumbnail for details. The preview preserves the entire frame.
   A failed preview can be retried without downloading the original.
   Counts describe metadata. Playback also checks exclusions and actual files.
5. Save to enroll the search. Cancel discards edits. The downloaded catalog
   remains available to other searches. Only playback requests original images.

## Settings

Saved searches use the [shared input format](../configuration.md#installed-providers)
with provider ID `ultrawide-wallpapers`. The following are optional fields in
`settings_json`.

| Field | Values |
| --- | --- |
| `query` | Up to 512 UTF-8 bytes, empty by default |
| `tags` | Up to 32 strings of at most 128 bytes each |
| `match` | `any` (default) or `all` |
| `ai` | `hide` (default), `strict` hides probable images too, `all` shows all |
| `sort` | `shuffle` (stable default), `title` or `resolution` by pixel count |

Missing AI labels are treated as unknown and pass the filter. Labels are
estimates. Preview order does not control playback order.

## Catalog refresh

**Refresh catalog** in the editor or saved row menu rechecks all searches'
shared catalog, even when paused. **Refresh status** only reads existing health.
A changed catalog invalidates old pagination. Check the draft again to browse
the new version. While active, the discovery coordinator also checks after
24 hours. Network failures retain the last good snapshot and show a retry time
in the editor. Offline playback requires cached originals. Thumbnails are
loaded on demand and may be unavailable offline.

A canonical original path identifies an image across searches. A rename
creates a new identity. Replacing bytes at the same path keeps the identity
and any validated cached copy until normal eviction. Removed paths drop out
of fresh selection after a successful scan. History entries remain, but a
removed original may no longer be retrievable.
