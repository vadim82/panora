# Image providers

Providers find candidates and locate originals. Panora validates the files and
manages selection, cache, history and rotation.

| Provider | Inputs |
| --- | --- |
| [Local files](local.md) | JPEG, PNG, static WebP, and silent H.264 MP4 on macOS, Omarchy, and Ubuntu with the GNOME video extension |
| [Wallhaven](wallhaven.md) | Named searches |
| [Alpha Coders](alpha-coders.md) | Named searches using a personal API key |
| [Ultrawide Wallpapers](ultrawide.md) | Experimental collection searches in builds with the `ultrawide` tag |
| [Omarchy theme](omarchy.md) | The active theme’s native still backgrounds |

## Provider settings

Manage inputs in **Sources**. Each input has a stable ID. Removing an input
preserves its originals and history, and playback skips disabled inputs.
[Folder and search settings](../configuration.md#local-folder-management)

Providers validate their own settings and may use filter hints to narrow
discovery. Panora owns image rules and revision-checked writes. Installed
providers can describe their controls in an [editor manifest](editor-manifest.md).

## How Panora gets images

Discovery saves candidates and page checkpoints in the catalog. Playback checks
eligibility, resolves the chosen original and validates its bytes in the shared
cache. Provider dimensions and catalog counts are estimates.
[Selection and discovery](../architecture.md#what-happens-when-you-run-next)

## Running a provider

The service runs the bundled local provider as `panora provider local`, one
child process per JSON-RPC call. Installed provider programs use the same
stdin/stdout contract. The service runs Wallhaven and Alpha Coders in process and handles the
active Omarchy theme through its built-in discovery path.

Both `panora provider local` and `panora provider wallhaven` are available for
protocol diagnostics. The command selects the provider and the JSON request
selects the operation. For a folder diagnostic in the terminal, use `panora scan`.

| Method | Purpose |
| --- | --- |
| `describe` | Report capabilities and setting fields |
| `validate` | Validate provider settings |
| `discover` | Return a page of candidates |
| `resolve` | Locate a selected candidate's original |

The [protocol](protocol.md) defines messages, paging, errors and process limits.
In Go, the [Provider interface](../../internal/source/protocol.go),
[process client](../../internal/source/client.go) and
[dispatcher](../../internal/source/rpc.go) connect implementations in `internal/sources/`.

## Custom provider programs

`serve --local-plugin /absolute/plugin-directory` substitutes a development local
provider using a [manifest](protocol.md#plugin-manifest). Folder settings and
image rules remain in TOML. The [Python fixtures](protocol.md#python-fixture)
exercise this contract independently of Go interfaces. Install a trusted external
provider with `panora provider install DIRECTORY` and restart Panora's service.
See [installed providers](../configuration.md#installed-providers) and the
[editor manifest](editor-manifest.md).
