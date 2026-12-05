"""Ensure release staging requires matching, intact artifacts from all three platforms."""

import hashlib
import importlib.util
import json
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest
from unittest.mock import patch


SPEC = importlib.util.spec_from_file_location(
    "stage_release", Path(__file__).resolve().parents[1] / "packaging/stage-release.py")
release = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(release)
REVISION = "a" * 40
VERSION = "0.4.0"
PACKAGE = f"panora-{VERSION}-1-x86_64.pkg.tar.zst"
DEB = f"panora_{VERSION}-1_amd64.deb"
ARCHIVE = f"panora-v{VERSION}-{REVISION[:12]}-macos-arm64-adhoc.zip"


def checksum(path):
    return f"{hashlib.sha256(path.read_bytes()).hexdigest()}  {path.name}\n"


class StageReleaseTest(unittest.TestCase):
    def setUp(self):
        directory = tempfile.TemporaryDirectory()
        self.addCleanup(directory.cleanup)
        root = Path(directory.name)
        self.arch, self.macos, self.ubuntu = (root / name for name in ("Arch", "Mac", "Ubuntu"))
        self.destination = root / "Release assets"
        for directory in (self.arch, self.macos, self.ubuntu):
            directory.mkdir()
        self.deb = self.ubuntu / DEB
        self.deb.write_bytes(b"Example Ubuntu package")
        self.deb_checksums = self.ubuntu / "SHA256SUMS.ubuntu-amd64"
        self.deb_checksums.write_text(checksum(self.deb))
        self.deb_receipt = self.ubuntu / "RELEASE-RECEIPT.ubuntu-amd64.txt"
        self.deb_receipt.write_text(
            f"Revision: {REVISION}\nModified: false\nVersion: {VERSION}\n"
            f"Platform: Ubuntu 26.04 amd64\nArtifact: {DEB}\n"
        )
        self.deb_metadata = (
            f"Package: panora\nVersion: {VERSION}-1\nArchitecture: amd64\nX-Panora-Revision: {REVISION}\n"
        )
        package = self.arch / PACKAGE
        archive = self.macos / ARCHIVE
        source = self.arch / f"panora-{REVISION}.tar.gz"
        for name in (package, archive, source):
            name.write_text(f"Example {name.name}")
        self.write_arch_recipe(VERSION)
        (self.macos / "SHA256SUMS.macos-arm64").write_text(checksum(archive))
        self.mac_receipt = self.macos / "RELEASE-RECEIPT.macos-arm64.json"
        self.mac_receipt.write_text(json.dumps({
            "mode": "headless-smoke", "checks": ["paused startup"], "temporary_profile_removed": True,
            "artifact": {
                "signature": "verified locally",
                "build": {"Architecture": "arm64", "SourceRevision": REVISION, "SourceDirty": False,
                          "Version": VERSION, "Signing": "ad-hoc; local use only", "BuildMacOS": "27.2.1"},
            },
            "release": {"archive": ARCHIVE, "sha256": checksum(archive).split()[0], "minimum_macos": "27.2.1"},
        }))

    def write_arch_recipe(self, version):
        (self.arch / "PKGBUILD").write_text(f"_release_version='{version}'\n")
        arch_checksums = self.arch_checksums()
        (self.arch / "RELEASE-RECEIPT.txt").write_text(
            f"Revision: {REVISION}\nArtifact: {PACKAGE}\n" + arch_checksums
        )
        (self.arch / "SHA256SUMS").write_text(arch_checksums)

    def arch_checksums(self):
        return "".join(checksum(self.arch / name) for name in (PACKAGE, f"panora-{REVISION}.tar.gz", "PKGBUILD"))

    def stage(self):
        def run(command, **kwargs):
            if command[0] == "git":
                return subprocess.CompletedProcess(command, 0, stdout=f"{REVISION}\n")
            self.assertEqual(command[:2], ["dpkg-deb", "-f"])
            package = Path(command[2])
            self.assertEqual(package.name, DEB)
            self.assertEqual(package.parent.name, "verified")
            self.assertEqual(package.read_bytes(), self.deb.read_bytes())
            self.assertEqual(command[3:], ["Package", "Version", "Architecture", "X-Panora-Revision"])
            return subprocess.CompletedProcess(command, 0, stdout=self.deb_metadata)

        with patch.object(release.subprocess, "run", side_effect=run):
            return release.stage_release(
                release.ROOT, "HEAD", VERSION, self.arch, self.macos, self.ubuntu, self.destination
            )

    def test_stages_all_packages_without_unpublished_source_files(self):
        self.assertEqual(self.stage(), REVISION)
        self.assertEqual({path.name for path in self.destination.iterdir()}, {
            PACKAGE, ARCHIVE, DEB, "SHA256SUMS", "SHA256SUMS.macos-arm64", self.mac_receipt.name,
            self.deb_receipt.name, self.deb_checksums.name,
        })
        self.assertEqual((self.destination / "SHA256SUMS").read_text(), checksum(self.arch / PACKAGE))

        self.assertEqual((self.destination / self.deb_checksums.name).read_text(), checksum(self.deb))
        self.assertEqual((self.destination / self.deb_receipt.name).read_bytes(), self.deb_receipt.read_bytes())

    def test_rejects_missing_unrelated_duplicate_and_mismatched_ubuntu_checksums(self):
        correct = checksum(self.deb)
        for description, manifest in {
            "missing manifest": None,
            "missing entry": "",
            "unrelated entry": correct.replace(DEB, "another.deb"),
            "duplicate entry": correct + correct,
            "mismatched digest": "0" * 64 + correct[64:],
        }.items():
            with self.subTest(description=description):
                if manifest is None:
                    self.deb_checksums.unlink()
                else:
                    self.deb_checksums.write_text(manifest)
                with self.assertRaisesRegex((FileNotFoundError, RuntimeError), "[Cc]hecksum|SHA256SUMS"):
                    self.stage()
                self.assertFalse(self.destination.exists())

    def test_rejects_wrong_or_repeated_ubuntu_receipt_fields(self):
        receipt = self.deb_receipt.read_text()
        for line in receipt.splitlines():
            with self.subTest(field=line):
                field = line.split(":", 1)[0]
                for contents in (receipt.replace(line, f"{field}: wrong"), receipt + line + "\n"):
                    self.deb_receipt.write_text(contents)
                    with self.assertRaisesRegex(RuntimeError, f"unexpected {field}"):
                        self.stage()
                    self.assertFalse(self.destination.exists())

    def test_rejects_wrong_ubuntu_package_metadata(self):
        metadata = self.deb_metadata
        for field, value in (
            ("Package", "panora"), ("Version", f"{VERSION}-1"), ("Architecture", "amd64"),
            ("X-Panora-Revision", REVISION),
        ):
            with self.subTest(field=field):
                self.deb_metadata = metadata.replace(f"{field}: {value}", f"{field}: wrong")
                with self.assertRaisesRegex(RuntimeError, "Ubuntu package metadata"):
                    self.stage()
                self.assertFalse(self.destination.exists())

    def test_verifies_a_mac_archive_in_place(self):
        command = [sys.executable, str(Path(release.__file__)), "verify-macos", REVISION, VERSION, str(self.macos)]
        originals = {path.name: path.read_bytes() for path in self.macos.iterdir()}
        result = subprocess.run(command, capture_output=True, text=True, timeout=5)
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual({path.name: path.read_bytes() for path in self.macos.iterdir()}, originals)

        result = subprocess.run([*command[:3], "b" * 40, *command[4:]], capture_output=True, text=True, timeout=5)
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("receipt does not match", result.stderr)

        (self.macos / ARCHIVE).write_bytes(b"Corrupt archive")
        result = subprocess.run(command, capture_output=True, text=True, timeout=5)
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("Checksum verification failed", result.stderr)

    def test_arch_checksum_list_must_match_original_receipt(self):
        package = self.arch / PACKAGE
        package.write_text("Different bytes under the same package name")
        (self.arch / "SHA256SUMS").write_text(self.arch_checksums())
        with self.assertRaisesRegex(RuntimeError, "Arch checksums"):
            self.stage()
        self.assertFalse(self.destination.exists())

    def test_arch_release_label_must_match(self):
        for version in ("", "0.4.1"):
            with self.subTest(version=version):
                self.write_arch_recipe(version)
                with self.assertRaisesRegex(RuntimeError, "selected release version"):
                    self.stage()
                self.assertFalse(self.destination.exists())

    def test_revision_mismatch_leaves_no_staged_assets(self):
        self.mac_receipt.write_text(self.mac_receipt.read_text().replace(f'"{REVISION}"', f'"{"b" * 40}"'))
        with self.assertRaisesRegex(RuntimeError, "macOS receipt"):
            self.stage()
        self.assertFalse(self.destination.exists())

    def test_changed_archive_leaves_no_staged_assets(self):
        (self.macos / ARCHIVE).write_text("changed after preflight")
        with self.assertRaisesRegex(RuntimeError, "Checksum verification failed"):
            self.stage()
        self.assertFalse(self.destination.exists())

    def test_missing_macos_artifact_leaves_no_staged_assets(self):
        self.mac_receipt.unlink()
        with self.assertRaisesRegex(RuntimeError, "verified macOS release"):
            self.stage()
        self.assertFalse(self.destination.exists())


if __name__ == "__main__":
    unittest.main()
