"""Exercise the signed APT snapshot with real Debian and OpenPGP tools."""

import hashlib
import os
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile
import unittest


STAGE = Path(__file__).resolve().parents[1] / "packaging/ubuntu/stage-apt-repository.py"
TOOLS = ("apt-ftparchive", "dpkg-deb", "gpg", "gpgconf", "gpgv")


@unittest.skipUnless(all(shutil.which(tool) for tool in TOOLS), "requires Debian and OpenPGP tools")
class AptRepositoryTest(unittest.TestCase):
    def setUp(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        self.root = Path(temporary.name)
        self.site = self.root / "site"
        self.site.mkdir()
        keyhome = self.root / "gnupg"
        keyhome.mkdir(mode=0o700)
        self.env = os.environ | {"GNUPGHOME": str(keyhome)}
        self.addCleanup(self.command, "gpgconf", "--kill", "gpg-agent")
        self.command("gpg", "--batch", "--pinentry-mode", "loopback", "--passphrase", "",
                     "--quick-generate-key", "Panora APT test", "ed25519", "sign", "1d")
        keys = self.command("gpg", "--with-colons", "--list-keys").stdout.splitlines()
        self.signer = next(line.split(":")[9] for line in keys if line.startswith("fpr:"))
        self.key = self.root / "key.asc"
        self.key.write_text(self.command("gpg", "--batch", "--armor", "--export", self.signer).stdout)
        self.index = self.site / "apt/dists/resolute/main/binary-amd64/Packages"

    def command(self, *args, check=True):
        return subprocess.run(args, check=check, capture_output=True, input="\n",
                              env=self.env, text=True, timeout=30)

    def build(self, version, description="Test package"):
        root = self.root / "package"
        control = root / "DEBIAN/control"
        control.parent.mkdir(parents=True, exist_ok=True)
        control.write_text(f"Package: panora\nVersion: {version}-1\nArchitecture: amd64\n"
                           f"Maintainer: Test <test@example.invalid>\nDescription: {description}\n")
        package = self.root / f"panora_{version}-1_amd64.deb"
        self.command("dpkg-deb", "--root-owner-group", "--build", root, package)
        return package

    def stage(self, package, check=True):
        return self.command(sys.executable, STAGE, package, self.site, self.key, self.signer, check=check)

    def test_retains_packages_and_old_index_hashes(self):
        old = self.build("0.9.0")
        self.stage(old)
        original = self.index.read_bytes()
        self.stage(self.build("0.10.0"))
        for version in ("0.9.0", "0.10.0"):
            self.assertIn(f"Version: {version}-1\n", self.index.read_text())
        old_hash = hashlib.sha512(original).hexdigest()
        self.assertEqual((self.index.parent / "by-hash/SHA512" / old_hash).read_bytes(), original)
        current = self.index.read_bytes()
        result = self.stage(old, check=False)
        self.assertIn("already contains a newer Panora release", result.stderr)
        self.assertEqual(self.index.read_bytes(), current)

    def test_rejects_replacing_a_published_package(self):
        self.stage(self.build("0.14.0"))
        result = self.stage(self.build("0.14.0", "Different build"), check=False)
        self.assertIn("published APT package for this version differs", result.stderr)

    def test_rejects_tampered_pool_and_index(self):
        package = self.build("0.14.0")
        self.stage(package)
        target, = (self.site / "apt/pool/main/p/panora").iterdir()
        target.write_bytes(b"unexpected bytes")
        result = self.stage(package, check=False)
        self.assertIn("APT pool does not match the signed index", result.stderr)
        self.index.write_text("Invalid index\n")
        result = self.stage(package, check=False)
        self.assertIn("Packages does not match the signed APT release", result.stderr)
