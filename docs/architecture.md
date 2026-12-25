# Architecture

The foreground service owns discovery, selection, history and the rotation
timer. Providers find candidates. Desktop adapters apply files validated by
playback. The CLI and window use HTTP/JSON over a private Unix socket.

The service reports `setup_required` until an input is enabled.
[First-run defaults](configuration.md#first-run-defaults)

## Ownership

| Package | Responsibility |
| --- | --- |
| `cmd/panora` | Entry point and operating-system signals |
| `internal/cli` | Command flags, output, provider and backend wiring |
| `internal/shellview` | Bounded read-only status and Cover Flow projections shared by shell clients |
| `internal/service` | Startup, control listener and shutdown coordination |
| `internal/control` | Private socket transport and versioned API |
| `internal/appservice` | Installed user-service status and explicit lifecycle operations |
| `internal/playback` | Eligibility, fair selection, history, recovery and scheduling |
| `internal/catalog` | SQLite schema, identity, provenance and transactions |
| `internal/media` | Whole-pixel dimensions and exact fractional geometry shared by cache, catalog and playback |
| `internal/cache` | Selected-file copy/download, validation, publication and eviction |
| `internal/source` | Provider interface, versioned editor manifests, program registry and bounded JSON-RPC child processes |
| `internal/omarchytheme` | Read-only active theme state, palette and still enumeration |
| `internal/sources/*` | Local traversal, Wallhaven, Alpha Coders and experimental Ultrawide metadata implementations |
| `internal/desktop` | Backend readiness, Fit preparation and wallpaper application |
| `internal/localfiles`, `internal/filelock` | Shared regular-file checks for image reads, path checks and advisory locks |

The CLI injects provider implementations into playback through the provider
interface. The installed service starts the local provider from its own
executable and calls Wallhaven in process.
[Dependency tests](../internal/cli/architecture_test.go) enforce those package
boundaries. [Provider commands](providers/README.md#running-a-provider) expose
the same operations over JSON-RPC. Playback reads Omarchy theme state and
delegates desktop command serialization and dispatch to the adapter.

The [native client](../ui/README.md) is a separate Go module. It, the
[Omarchy bar](../integrations/omarchy/README.md), and the
[Ubuntu panel indicator](ubuntu.md#use-the-top-panel) use the same service. The [frontend guide](frontend.md) covers request coordination and
embedded assets. The [socket reference](socket-api.md) covers revision checks,
stable IDs, and read-only projections.

## Installed macOS service lifecycle

`internal/appservice` owns the installed app's LaunchAgent registration and bounded
start/stop/restart operations. It uses `internal/control` and serializes explicit
operations across clients with `internal/filelock`. The Wails bridge accepts a fixed
operation allowlist. The native bundle and user environment determine executable,
registration and log paths.

One Aqua user-session job runs the sibling `panora serve` executable with absolute
arguments. `RunAtLoad` follows the opt-in login preference and `KeepAlive` stays false.
The bundled service owns a separate AppKit menu agent from socket readiness
through shutdown. The agent locks to one socket and verifies the service
instance before sending playback or shutdown requests. The Wails window can
quit independently. Polling observes state. The app reuses a compatible
external service and preserves unverifiable or incompatible owners. Explicit
Restart stops and joins the verified
job before starting it. See [startup controls](macos.md#background-service-controls),
[paths and log limits](configuration.md#default-file-locations), and
[verified scope](status.md#platform-coverage).

Homebrew registrations use the stable `opt/panora/bin/panora` wrapper. The
wrapper starts the binary in its versioned keg so the service and bundled
helpers come from the same build. The managed process observes Homebrew's link.
When it points to a complete replacement keg, the service drains its work and
replaces itself in the same launchd job. The registration and login preference
stay in place. A stopped service uses the new keg when it next starts. Opening
the first supporting Homebrew build can migrate an older managed registration
from the same formula.

## Installed Omarchy service lifecycle

The Arch package supplies `/usr/lib/systemd/user/panora.service`. The unit
belongs to the graphical session and starts Panora with a bounded Wayland
and Omarchy IPC readiness check. The managed process publishes the same
private socket as foreground `serve`. `Restart=no` keeps explicit Stop
effective. Login enablement and a running service are independent.
After reporting readiness, the packaged service makes a bounded, best-effort
attempt to register and enable its bar widget for users without a registration.
The widget derives its visibility from the existing read-only socket snapshot.

`internal/appservice` serializes managed operations and checks the packaged
unit and socket peer before it can Stop or Restart a process. Compatible
external service instances remain usable. Their lifecycle stays with the
process owner. The native installed client starts the service on open or an
explicit Start. Native status polling and shell calls remain read-only
with respect to startup. The service still owns the backend, state and the
only timer.

The Arch install script maintains a root-owned
`/var/lib/panora-package-lifetime` file in the installation root. The CLI delegates
package lifetime verification to `internal/appservice`. After verifying its
unit and main process, the packaged service watches this inode for unlink.
Compatible upgrades reuse the inode. After a successful
upgrade and Arch's user-manager reload, the package's post-transaction hook
checks each live user manager for a stock unit still using the replaced
executable. An activating unit gets a bounded readiness wait with fresh unit,
process ownership and executable checks before refresh. It requests `try-restart` with conflicting jobs left in place.
The hook preserves the login registration and skips offline roots.

Before removing the package files, pacman unlinks the marker. Each service
cancels its own startup or playback after receiving that notification.
The removal helper waits through the relevant live user managers for stock
units to stop. An admission concurrent with removal must verify a live link
after installing its watch.

## Installed Ubuntu service lifecycle

The Ubuntu package supplies a unit for stock GNOME Wayland with the same
systemd manager, private socket, and package lifetime guard as Omarchy.
The unit waits for GNOME Shell and both writable wallpaper slots before it
reports readiness. Login enablement is per user and off by default. Debian
maintainer scripts reload live user managers, refresh a running stock service
on upgrade, and drain packaged playback when the package is removed.

After publishing its private socket, the stock Ubuntu service supervises and
joins one panel helper. When Panora Panel is enabled, the helper serves the
GNOME Shell connection that owns the extension's session bus name. The popup
requests small status snapshots and reads cached Cover Flow thumbnails while
open. The helper checks the displayed service, history and image identity
through the same private socket image actions as other shell clients.
With Panora Panel disabled, the helper registers its StatusNotifierItem with
Ubuntu AppIndicators. Switching presentation closes the old connection. Before
publishing a replacement, the helper gives Ubuntu AppIndicators up to two seconds
to remove Panora's registered item path. **Open Panora** forwards the Wayland activation token to the
window's separate application unit so it survives a playback restart.

## Desktop adapter commands

Adapters implement the Go `WallpaperBackend` interface under
[`internal/desktop`](../internal/desktop). The service supplies a validated
file and presentation options. Desktop rendering remains with the OS or shell.

On Omarchy, the service samples window coverage only for an active local
video. The adapter manages the renderer pause without changing accepted
history, the selected wallpaper, or the rotation timer.
On macOS the service owns a native video renderer for the accepted clip.
The helper samples display coverage, prepares a frame before acknowledging
the apply, and removes its windows when its service pipe closes. The Go
service keeps its existing rotation, dispatch and history ownership. Adapters
report video readiness for selection and dispatch, and coverage pause support
for [clients](socket-api.md#desktop-capabilities).

| Desktop | Integration |
| --- | --- |
| Omarchy | `omarchy theme bg set <path>` hands the file to the shell |
| GNOME | GSettings applies and confirms placement and both appearance slots for stills. Read-only Mutter queries supply active output geometry for Fit and source rules. An optional Shell 50 extension receives a validated video file descriptor and private lifetime socket over the session bus. It acknowledges the first decoded frame and removes its layers on lease closure. An unexpected decoder or frame failure after acceptance sends one failure byte back on that lease. The service exposes a warning for the accepted clip until it replaces or closes the lease. One decoder and image upload serve independently cropped layers on all active outputs. A session-bus observer wakes playback to restore the accepted clip when the renderer becomes available again or its quality setting changes. |
| Niri / Noctalia | `noctalia msg wallpaper-set <path>` requests a global image |
| macOS | The [Swift helper](../tools/macos-wallpaper.swift) applies still images through AppKit and renders video with AVFoundation |

A compatible GNOME renderer receives the coverage threshold with the initial
Play call. The service writes live threshold changes to the accepted lease.
Legacy Play retains fullscreen-only window detection.

The shared runner bounds subprocess lifetime, stdout (64 KiB), and stderr
(4 KiB). Panora checks the adapter result before committing history.
The [desktop guide](desktop.md) covers the Space observer, placement and
renderer limits.

To add an adapter, provide a bounded readiness probe and verify repeated
changes, placement, and recovery in a real supported session. Keep rendering
and platform-specific dependencies behind the adapter boundary.

## What happens when you run Next?

1. Reload provider settings and resolve image rules per provider/input identity.
   A missing source block inherits the legacy global rule. Geometry failures
   affect only sources using a screen shape rule. If Next has forward history, try
   that first. Previous only navigates history. Skip disabled inputs or unusable
   entries with an explanation; use validated cached bytes when available.
2. For a fresh choice, read committed candidates for the enabled input revisions.
   Independent background discovery commits each page with its next cursor.
   A slow refresh does not hold the playback action lock. Exclude Wallhaven,
   Alpha Coders and Ultrawide candidates with known nonmatching dimensions from the
   draw. Previously decoded dimensions take precedence over the search
   listing's dimensions. Shuffle also uses known dimensions for other HTTPS
   candidates. Local discovery reads bounded image headers before committing
   each page. Selection uses those dimensions for uncached local candidates and
   checks actual bytes only for the selected candidates. Previously cached
   local images can be rematerialized and checked again after eviction.
3. Avoid the current identity and known matching content hashes while alternatives
   remain. **Balance sources** chooses a provider uniformly, then an input
   uniformly, then a candidate. **Shuffle all images** chooses uniformly from
   distinct candidates across inputs, using catalog image IDs and known content
   hashes to group memberships. It then chooses an eligible membership of the
   selected image.
4. Reuse validated cached bytes when available; otherwise resolve and materialize
   the origin. Verify actual format, dimensions and ratio against that membership's
   resolved source rules. Shared image/cache identity never chooses an arbitrary
   search's rule. History replay retains its committed source membership and
   rechecks that source's current rules. Remove failed candidates
   from this selection attempt and give another provider a turn when possible.
   Shuffle all images tries other distinct images before choosing a different
   membership of a failed image.
5. Check backend readiness, validate presentation options and finish Omarchy Fit rendering
   or GNOME placement checks. Commit the pending intent at the dispatch boundary
   and send the desktop command.
   On success, atomically update history/cursor/last-action and clear the intent.
   This restarts the service's single rotation interval.

If only the current content matches, it can play again. Selection failures never
relax filters or erase accepted history. Status remains readable while one mutation runs;
a competing mutation returns `busy`. Status describes accepted requests, not
observed screen pixels. External changes and diagnostic `debug set` are untracked.
The status snapshot carries current-image metadata from the committed catalog
entry. The native window and bar read it without paging History or probing the
desktop.

Actions have a cooperative 25-second deadline. A stalled filesystem call can
outlast cancellation. Fresh selection budgets 100,000 candidates across inputs.
Catalog rows count before eligibility filtering. If the pool exceeds the
budget, Panora reports `catalog_failed` and asks you to narrow inputs.
Selection makes at most 32 attempts of up to four seconds each. See
[configuration](configuration.md) for image and cache limits.

## Upcoming wallpaper preparation

After a wallpaper is accepted, playback prepares up to five upcoming originals
within the cache budget. Eligible forward History takes priority. When a refill
needs fresh choices, it loads and filters the committed candidate pool once
and draws from it using the saved rotation mode. Each prepared original and
its thumbnail become available as soon as validation completes. Preparation
protects the current and already prepared originals from eviction during the
pass. Clients can preview the first two positions.

The worker wakes on playback, discovery completion, and configuration or theme
changes. Navigation cancels in-progress preparation before entering the
desktop path. Next and scheduled rotation validate the ready choice again and
promote remaining slots after acknowledgement. Settings, exclusions or theme
changes can invalidate selections. The queue is held in memory and leaves
accepted history, the desktop and the rotation schedule alone.

The native window keeps one unapplied navigation destination. The service
cancels matching preparation up to the dispatch boundary, including Omarchy
Fit rendering and GNOME placement checks. It serializes dispatched writes and advances history only
after acknowledgement. A dispatch failure or lost acknowledgement preserves
the existing uncertain intent and clears the window's queued destination.

## Background discovery

One coordinator discovers eligible inputs on startup or when their revision
changes. After the initial pass, it handles demand from scheduled wallpaper
changes and **Next**. A fresh accepted choice uses part of the selected input's
candidate inventory and can request a refresh when it runs low. Each change
also gives at most one other depleted input a chance to recover, starting with
the least recently attempted. Failed or empty listings, fully filtered pools
and failed original choices can qualify. A change that finds no playable
image can still request discovery. The wallpaper interval bounds refreshes
after a successful listing. After a failed listing, the retry deadline applies.
Expiry alone does not trigger discovery while paused.

At most four jobs run concurrently: one local and three remote. Inputs wait in
request order with a stable key tie-breaker. Each job has a three-second
timeout and a page budget of `max(1, 1000 / enabled_input_count)`.

The coordinator checks saved discovery settings every second and cancels
obsolete jobs. Unchanged file bytes reuse the same validated settings and
projected input list for scheduling, health and maintenance. The Omarchy
observer also reads those validated settings. Each page rechecks
the enabled input revision before committing. Edits to siblings leave that
input's catalog intact. Invalid configuration cancels work while preserving
committed candidates and history.

Playback reads committed candidates without waiting for refresh. While discovery
runs, an empty matching catalog returns `discovery_pending`; rotation retries
after one second. A successful empty refresh is distinct from pending work.
A complete local scan removes unobserved members from fresh selection. Partial
scans preserve candidates from the last complete scan. Background maintenance
prunes obsolete rows in bounded batches between playback actions. The
[catalog reference](catalog.md#catalog-maintenance) defines what it retains.

The coordinator publishes immutable, revision-checked provider/input health
snapshots. Status does not wait for workers or SQL. Health timestamps and counts
reset on restart; checkpoints and retry gates persist. Counts describe committed
metadata, with actual-byte eligibility unknown. See
[status fields](socket-api.md#refresh-health-fields).

## Exclusions

Playback filters excluded image IDs and content hashes using an in-memory set
refreshed after each committed change. After validating newly materialized
bytes, it checks for identical content before committing desktop intent.
The native Exclude action binds the displayed service, history entry and
image to the mutation. Playback verifies those identities while holding the
action lock, before changing exclusions.
Manual and automatic selection share the check. See [CLI commands](cli.md#exclude-and-restore-images)
and [catalog storage](catalog.md#exclusions).

The built-in Omarchy theme source observes the native theme generation and
prepares its active collection off the rotation path. Discovery enrolls its
verified stills in the same catalog and prepares a bounded in-memory thumbnail
snapshot. An unchanged scan retains the existing snapshot. A changed enabled
collection wakes playback and invalidates prepared choices from the previous
inventory, including changes within the same theme generation. The socket
gallery reads that snapshot. Playback uses the existing
cache, exclusion and history paths and checks that a choice's original is still
in the active collection. The theme observation can move the scheduler's next
attempt after a native intro, while the scheduler remains the sole rotation timer.

## Provider retry policy

Playback blocks failed work until its retry deadline. Transient failures start
with a five-second delay that doubles to a five-minute cap. Success resets the
operation's attempt counter.

During active rotation the discovery coordinator retries unavailable, timed-out,
rate-limited and other transient listing failures up to five times without
waiting for a wallpaper change. It uses the persisted discovery attempt count
and checks deadlines on its existing one-second tick. After five retries,
discovery waits for playback demand. Pausing suspends automatic retries.
Resolution, download and cache failures remain demand-driven.

Authentication rejection/requirement, invalid
provider settings, unsupported or missing resources and invalid image bytes use
a one-hour retry delay. Image-rule mismatches do not create a retry gate, so
changed rules take effect immediately. Shutdown/request cancellation is not
recorded as an outage. A speculative provider attempt that times out follows
the same retry policy as a requested attempt.

An unavailable local root uses the transient discovery delay. Its retry is
scoped to that folder and revision, and normal checks resume after a successful
scan. See [local folder errors](providers/local.md#settings).

Typed `Retry-After` seconds or HTTP dates can extend the delay up to the provider
protocol's 24-hour maximum. A 429, or an unavailable response carrying a positive
hint, also creates a provider-wide gate. Authentication failures share the
one-hour gate across that provider's affected request stage. Metadata quotas cover
discovery and resolution; original downloads use a separate gate. Checks run before
provider calls, between discovery pages and before downloading selected bytes.
On an HTTPS cache miss, a closed download gate also skips the detail lookup.
A gate learned during that lookup still blocks the subsequent download.
Already in-flight calls can finish. A success cannot clear a newer unexpired
gate learned by another operation.

Discovery retry deadlines belong to an input and settings revision. A failed
materialization blocks only that image/input/revision, leaving other candidates
and metadata discovery available. Cached bytes are checked before network gates and remain usable;
healthy providers continue independently. Changing input discovery settings
starts a new revision, while provider-wide limits survive edits and restart.
Manual Next/Previous use the same gates. No general manual refresh/retry/cancel endpoint
is exposed; obsolete jobs cancel on configuration changes and shutdown joins work.

Related retry gates commit together. Provider deadlines and the catalog write
budget are independent. Playback waits through temporary SQLite contention while
it saves learned gates. A storage failure or exhausted write budget stops the
service so it cannot keep operating with an unsaved limit.
[Catalog storage](catalog.md#refresh-health) defines retry keys and persistence.
[Status fields](socket-api.md#refresh-health-fields) define the bounded retry summaries.

## Storage and recovery

The service owns one database writer and playback cache directory for its lifetime.
Advisory locks reject competing state, cache and socket owners.
[Configuration](configuration.md#default-file-locations) defines paths and budgets,
and the [catalog](catalog.md) owns schema, transactions and file reconciliation.
Provider calls, file copies and desktop operations run outside SQL transactions.

An unconfirmed dispatch preserves its pending intent and pauses rotation.
A successful explicit Next or Previous resolves uncertainty before Resume.
When Omarchy rejects a stale theme before dispatch or the GNOME video renderer
explicitly rejects a replacement, playback restores the previous state,
including any earlier uncertain intent. An accepted apply whose
history cannot be committed stops the service with intent intact. Legacy JSON
state is reported without reset or import. The
[storage ADRs](adrs/README.md) record the design decisions.

## Shared playback cache

Local copies and public HTTPS downloads share one staging and validation path.
The desktop receives a cached filename. Content hashes let different providers
reuse shared bytes. [Catalog and cache reconciliation](catalog.md#file-publication-and-reconciliation)
describes reuse and eviction. Playback protects current and pending files, and
the GNOME adapter supplies the saved light and dark backing paths before
eviction. If these files leave insufficient capacity, the new change fails.

HTTPS destinations must use port 443 and public addresses. DNS answers are checked
and pinned. Redirects are bounded and rechecked, and proxies are disabled.
Copies, downloads and decoding have finite byte, pixel and time bounds. See
[playback cache budgets](configuration.md#runtime-cache-budgets) and the separate
[Fit cache](fit.md#generated-files).

## Settings publication

Settings writers hold the advisory file lock. The service also serializes
settings publication with discovery, which checks the current input revision
before committing a page. The
[configuration API](socket-api.md#configuration-routes) defines revision checks,
publication failure and uncertain-save handling.

A cache-budget edit applies under the playback action lock after publication.
The shared cache mutex serializes it with preview reads, publication and eviction.
Preview and dimension reads wait for short lock conflicts with cancelable
delays of 5, 10, 20, 40 and 80 ms. Longer conflicts return `busy`.
Playback's cache owns a separate, bounded in-memory store of encoded thumbnails.
Full-size cache identity and content are verified before serving a thumbnail,
including when the encoded bytes are already in memory.
See [cache status](socket-api.md#cache-status), [image previews](socket-api.md#image-previews)
and [draft-rule snapshots](catalog.md#draft-rule-snapshots).

## Shutdown and shell clients

The service acknowledges a socket shutdown request before signaling the
composer. It cancels and joins playback and discovery, drains requests, then
releases storage and socket ownership. Closing the native window only cancels
that client's requests.

The bar uses the [shell snapshot](socket-api.md#thin-shell-snapshot-json-v1)
and sends explicit CLI playback commands. Snapshot reads preserve the
service, image, and history identity of any retained preview. They do not
start the service, write settings, or recover original files.

## Experimental Ultrawide discovery

With the `ultrawide` build tag the CLI injects the in-process provider through
`internal/source`. The coordinator allows a separate 12-second acquisition
budget before the usual three-second discovery pass. Searches share one
conditional fetch and immutable index. A changed revision schedules enabled
inputs, including after explicit refresh while paused. The [catalog](catalog.md#experimental-ultrawide-snapshot)
owns persistence. The provider resolves only indexed paths on the fixed
GitHub repository. Playback owns original downloads, eligibility and rotation.
