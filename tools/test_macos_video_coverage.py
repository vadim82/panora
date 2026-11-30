"""Use the Swift coverage function with synthetic windows and displays."""

from pathlib import Path
import subprocess
import sys
import tempfile
import unittest


@unittest.skipUnless(sys.platform == "darwin", "requires AppKit and AVFoundation")
class MacVideoCoverageTest(unittest.TestCase):
    def test_covered_area_clips_and_unions_overlapping_windows(self):
        root = Path(__file__).resolve().parents[1]
        source = (root / "tools/macos-wallpaper.swift").read_text()
        anchor = "// A command-line Swift entry point"
        self.assertEqual(source.count(anchor), 1)
        source = source.replace(anchor, """
let left = CGRect(x: -100, y: -20, width: 100, height: 100)
let right = CGRect(x: 0, y: -20, width: 100, height: 100)
let a = CGRect(x: -120, y: -70, width: 150, height: 150)
let b = CGRect(x: -50, y: -20, width: 120, height: 70)
let c = CGRect(x: 50, y: 50, width: 100, height: 120)
precondition(coveredArea([a, b, c], in: left) == 10000)
precondition(coveredArea([a, b, c], in: right) == 7300)
precondition(coveredArea([c], in: left) == 0)
precondition(coveredArea([a, a], in: right) == 3000)
exit(0)

""" + anchor)
        with tempfile.TemporaryDirectory(prefix="panora-coverage-test-") as temporary:
            directory = Path(temporary)
            swift = directory / "helper.swift"
            swift.write_text(source)
            binary = directory / "helper"
            subprocess.run(["xcrun", "swiftc", str(swift), "-o", str(binary)],
                           check=True, capture_output=True, timeout=60)
            subprocess.run([str(binary)], check=True, capture_output=True, timeout=5)


if __name__ == "__main__":
    unittest.main()
