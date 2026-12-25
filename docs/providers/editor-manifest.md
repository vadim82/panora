# Provider editor manifest

The optional `editor` object in `plugin.json` describes the provider’s
settings controls. Providers validate those settings. Panora owns source
names, image rules, rotation participation and saved configuration.

## Version 1

`editor` contains `version: 1` and a required `groups` array. Groups are
rendered in array order. Each has a unique `id`, an optional visible `label`,
and a required `fields` array. An empty array is valid. An editor can contain
up to 16 groups and 48 fields. Each field has a unique `key`, a `label` and
one of the host `control` values below. Group IDs and field keys start with a
lowercase letter and use up to 48 lowercase letters, digits, underscores or
hyphens. `constructor` and `prototype` are reserved field keys.

| Control | Setting value | Additional members |
| --- | --- | --- |
| `text` | String | Optional `placeholder` |
| `integer` | JSON integer in JavaScript's safe range | Optional `min`, `max` |
| `checkbox` | Boolean | |
| `select` | String | Ordered `options` with unique string `value` and display `label` |
| `multivalue` | Array of up to 32 strings | Optional `placeholder` and `suggest: "suggest"` |
| `bitmask` | String of `0` and `1`, one per option | Ordered `options` with unique string `value` and display `label` |
| `swatches` | Array of up to 32 lowercase `#rrggbb` strings | Ordered preset `options` with `#rrggbb` values and display labels |

Fields can declare `default`, `help`, `required` and
`visible_when: {"key": "...", "equals": ...}`. A condition compares another
field's scalar value exactly. Hiding a field preserves its draft and
does not change the provider's validation rules. Panora displays defaults
for settings absent from the saved object. Values are sent as the provider's
`config` object. The service rejects a save if the provider's `validate`
operation fails or the reviewed revision is stale. The client retains the
draft and permits continuing after settings have been reviewed.

Every editor includes the host's **Image rules**. Choose inherited shared rules
or customize a source's resolution and aspect ratio separately. Changes are
stored with the configured source outside its provider-specific settings.

Malformed and unsupported editor declarations leave the affected provider's
editor unavailable and explain the recovery action. Other installed providers
and built-in editors remain accessible. The declarative fields can display text
and use Panora controls. They cannot load executable UI, HTML or styling.

## Suggestions

For a field that declares `suggest`, also advertise the optional
[`suggest` operation](protocol.md#methods) from `describe`. The generic editor
automatically requests suggestions after a short pause while the field has
focus. The provider receives the field key, typed prefix and result limit
before the user saves the source. The request excludes the source
name, settings object and other draft values. Up to ten returned strings may be
shown. Focusing an empty field requests popular values with an empty
prefix. Typed prefixes start at two characters. A provider may include a
catalog total per suggestion. The editor displays totals beside the values
and saves only the selected strings. The editor ignores superseded and
dismissed responses. Arrow keys move the
highlight, Enter applies the highlighted or manually entered value, and Escape
closes the suggestions. Manual entry remains available on empty results and
provider failures.

## Check results

**Check results** sends the current provider settings and image rules to
the service on request. It works before saving a new source or an edit.
Panora calls the provider’s existing `discover` method to read metadata.
Include image dimensions so Panora can check the draft’s resolution and
aspect ratio. Counts use distinct candidate IDs. Images without dimensions
are reported separately. The service never calls `resolve` for a count.
Advertise [`thumbnails`](protocol.md) to include up to six small previews
from matching candidates. The count appears first. Changing a filter,
rechecking or closing the editor cancels unfinished work.

## Run two editor fixtures

Python 3 is required for this example. The provider reads regular image files
from a directory you select and leaves the originals in place. The fixture's
tags, captions and presentation preferences are examples of settings.

From the Panora checkout, stage and install both fixtures using the CLI:

```sh
fixtures=$(mktemp -d)
for fixture in fixture-images fixture-album; do
  mkdir "$fixtures/$fixture"
  cp "docs/providers/examples/editor/$fixture.json" "$fixtures/$fixture/plugin.json"
  install -m 755 docs/providers/examples/editor/fixture.py "$fixtures/$fixture/fixture.py"
  panora provider install "$fixtures/$fixture"
done
```

Restart the service and open **Sources → Add source**. Select **Fixture images**
or **Fixture album**. Use an absolute directory that contains ordinary supported
images. The first form reveals its caption after selecting **Featured**, and tag
suggestions include **forest** when you type `fo`. The second
form reveals **Album size** after unchecking **Shuffle order**. To check validation,
save a nonexistent folder or a featured album with an empty caption. To check
rule independence, save one fixture with shared rules and the other with
custom minimums and ratio. Reopen both editors to review the results.

See [installed providers](../configuration.md#installed-providers) for the
installation directory and saved input behavior.
