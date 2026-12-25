"""Probe checks without a desktop, installed application or service."""

import unittest
from unittest.mock import patch

from build_startup_probe import OBSERVER, instrument
from measure_startup import measure


class StartupProbeTest(unittest.TestCase):
    def test_changed_anchor_fails_before_build(self):
        for source in ("", "marker marker"):
            with self.assertRaisesRegex(ValueError, "probe anchor"):
                instrument(source, "marker", "probe")

    @patch("measure_startup.subprocess.run")
    @patch("measure_startup.Path.read_bytes", return_value=b"stock client")
    def test_refuses_ordinary_client(self, _binary, run):
        with self.assertRaisesRegex(SystemExit, "uninstrumented"):
            measure("empty")
        run.assert_not_called()

    @patch("measure_startup.subprocess.run")
    @patch("measure_startup.Path.read_bytes", return_value=OBSERVER.encode())
    @patch("measure_startup.time.monotonic_ns", return_value=1000)
    def test_requires_preview_only_for_populated(self, _timer, _binary, run):
        run.return_value.stdout = "".join(
            f"PANORA {event} 1501000\n"
            for event in ["startup", "service", "module", "status", "config", "empty", "controls"]
        )
        with patch("builtins.print") as output:
            measure("empty")
            self.assertIn('"empty": [1.5]', output.call_args.args[0])
            with self.assertRaisesRegex(RuntimeError, "preview"):
                measure("populated")
