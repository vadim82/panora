"""Build the instrumented Linux client from a built ui/frontend/dist.

Only run the resulting executable in a disposable desktop guest. This
overlay is never part of the application or a release build.
"""

import json
from pathlib import Path
import re
import subprocess
from tempfile import TemporaryDirectory


# Use the guest's CLOCK_MONOTONIC, shared with the launcher. Include bridge
# latency. The test method emits only predefined events, never bridge data.
PROBE = """
func (c *Client) StartupProbe(event string) {
    switch event {
    case "startup", "service", "module", "status", "config", "empty", "controls", "preview", "offline":
        var stamp unix.Timespec
        if unix.ClockGettime(unix.CLOCK_MONOTONIC, &stamp) == nil {
            fmt.Printf("PANORA %s %d\\n", event, stamp.Nano())
        }
    }
}
"""

# Check enabled, laid-out controls and await image decode. These observations
# establish webview readiness, not presentation by the guest compositor.
OBSERVER = """
(() => {
  const finished = new Set();
  async function mark(name) {
    await window.go.main.Client.StartupProbe(name);
    finished.add(name);
    if (finished.has('empty') || (finished.has('controls') && finished.has('preview'))) {
      setTimeout(() => window.runtime.Quit(), 500);
    }
  }
  mark('module');
  const visible = node => node && node.getClientRects().length;
  let controls = false, preview = false, offline = false;
  function observe() {
    if (!offline && visible(document.querySelector('#notice:not([hidden])')) &&
        visible(document.querySelector('#refresh:enabled'))) {
      offline = true;
      mark('offline');
    }
    if (visible(document.querySelector('#choose-first-folder:enabled'))) {
      mark('empty');
      return;
    }
    if (!controls && visible(document.querySelector('#next:enabled'))) {
      controls = true;
      mark('controls');
    }
    const image = document.getElementById('live-preview');
    if (!preview && visible(image) && image.complete && image.naturalWidth) {
      preview = true;
      image.decode().then(() => {
        if (image.isConnected) mark('preview');
      });
    }
    if (!controls || !preview) requestAnimationFrame(observe);
  }
  requestAnimationFrame(observe);
})();
"""


def instrument(source, marker, replacement, count=1):
    if source.count(marker) != count:
        raise ValueError(f"expected {count} occurrence(s) of probe anchor {marker!r}")
    return source.replace(marker, replacement)


def build():
    ui = Path("ui").resolve()
    dist = ui / "frontend/dist"
    scripts = re.findall(r'<script [^>]*src="(\./assets/[^"]+\.js)"', (dist / "index.html").read_text())
    if len(scripts) != 1:
        raise ValueError("expected one bundled JavaScript entry in frontend/dist/index.html")
    script = scripts[0]
    desktop = instrument(
        (ui / "desktop_wails.go").read_text(),
        '"embed"', '"embed"\n"fmt"\n"golang.org/x/sys/unix"'
    )
    desktop = instrument(
        desktop,
        'client.ctx, cancel =', 'client.StartupProbe("startup")\nclient.ctx, cancel ='
    )
    desktop = instrument(
        desktop,
        'go client.ServiceCommand("start")',
        'go func() { client.ServiceCommand("start"); client.StartupProbe("service") }()',
        count=3,
    )
    client = (ui / "client.go").read_text()
    for signature, event in [("Status() Snapshot", "status"), ("Configuration() SettingsResult", "config")]:
        marker = f"func (c *Client) {signature} {{"
        client = instrument(client, marker, marker + f'\ndefer c.StartupProbe("{event}")')
    output = Path("build/panora-ui-probe").resolve()
    output.parent.mkdir(exist_ok=True)
    with TemporaryDirectory() as directory:
        overlay = {}
        for path, contents in [
            (ui / "desktop_wails.go", desktop + PROBE),
            (ui / "client.go", client),
            (dist / script, OBSERVER + (dist / script).read_text()),
        ]:
            copy = Path(directory) / path.name
            copy.write_text(contents)
            overlay[str(path)] = str(copy)
        manifest = Path(directory) / "overlay.json"
        manifest.write_text(json.dumps({"Replace": overlay}))
        subprocess.run(
            ["go", "-C", "ui", "build", "-overlay", manifest, "-tags",
             "wails,production,webkit2_41", "-o", output, "."], check=True, timeout=300,
        )
    if OBSERVER.encode() not in output.read_bytes():
        raise RuntimeError("missing embedded observer")


if __name__ == "__main__":
    build()
