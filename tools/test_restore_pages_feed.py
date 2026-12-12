"""Exercise Pages feed restoration with signed files and isolated HTTP fixtures."""

import gzip
import hashlib
from http.server import SimpleHTTPRequestHandler, ThreadingHTTPServer
import io
import os
from pathlib import Path
import shutil
import subprocess
import sys
import tarfile
import tempfile
import threading
import unittest
from unittest.mock import patch

import restore_pages_feed


RESTORE = Path(__file__).with_name("restore_pages_feed.py")
APT_DIST = Path("apt/dists/resolute")
APT_INDEX = Path("main/binary-amd64/Packages")
ARCH_INDEX = Path("arch/x86_64")
VERSIONS = ("0.18.1", "0.18.2", "0.18.3")


@unittest.skipUnless(all(shutil.which(tool) for tool in ("gpg", "gpgv", "gpgconf")), "requires OpenPGP tools")
class RestorePagesFeedTest(unittest.TestCase):
    def setUp(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        self.root = Path(temporary.name)
        self.pages = self.root / "pages"
        self.releases = self.root / "releases"
        self.site = self.root / "site"
        keyhome = self.root / "gnupg"
        keyhome.mkdir(mode=0o700)
        self.env = os.environ | {"GNUPGHOME": str(keyhome)}
        self.addCleanup(self.command, "gpgconf", "--kill", "gpg-agent")
        self.command("gpg", "--batch", "--pinentry-mode", "loopback", "--passphrase", "",
                     "--quick-generate-key", "Panora Pages test", "ed25519", "sign", "1d")
        public_key = self.command("gpg", "--batch", "--armor", "--export").stdout
        for name in ("apt/panora-archive-key.asc", "arch/panora-signing-key.asc"):
            self.write(self.site / name, public_key)
        for version in VERSIONS:
            for name in (self.deb(version), self.arch_package(version)):
                self.write(self.releases / f"v{version}" / name, f"artifact {name}\n".encode())
        self.make_apt_index(VERSIONS[:2], Path("apt/previous/InRelease"))
        self.make_apt_index(VERSIONS[1:], APT_DIST / "InRelease")
        self.make_arch_index()
        fixture = self.root

        class Handler(SimpleHTTPRequestHandler):
            def __init__(self, *args, **kwargs):
                super().__init__(*args, directory=str(fixture), **kwargs)

            def log_message(self, *args):
                pass

        server = ThreadingHTTPServer(("127.0.0.1", 0), Handler)
        thread = threading.Thread(target=server.serve_forever, daemon=True)
        thread.start()
        self.addCleanup(server.server_close)
        self.addCleanup(thread.join)
        self.addCleanup(server.shutdown)
        self.base_url = f"http://127.0.0.1:{server.server_port}"

    def command(self, *args, check=True):
        result = subprocess.run(args, capture_output=True, env=self.env, timeout=30)
        if check:
            self.assertEqual(result.returncode, 0, result.stderr.decode(errors="replace"))
        return result

    def write(self, path, contents):
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_bytes(contents)
        return path

    def deb(self, version):
        return f"panora_{version}-1_amd64.deb"

    def arch_package(self, version):
        return f"panora-{version}-1-x86_64.pkg.tar.zst"

    def make_apt_index(self, versions, signed_path):
        paragraphs = []
        for version in versions:
            name = self.deb(version)
            contents = (self.releases / f"v{version}" / name).read_bytes()
            paragraphs.append(f"Package: panora\nVersion: {version}-1\nArchitecture: amd64\n"
                              f"Filename: pool/main/p/panora/{name}\nSize: {len(contents)}\n"
                              f"SHA256: {hashlib.sha256(contents).hexdigest()}\n")
        raw = "\n".join(paragraphs).encode()
        indexes = {APT_INDEX: raw, APT_INDEX.with_suffix(".gz"): gzip.compress(raw, mtime=0)}
        metadata = "Origin: Panora\nSuite: resolute\nAcquire-By-Hash: yes\n"
        for algorithm in ("SHA256", "SHA512"):
            metadata += algorithm + ":\n"
            for path, contents in indexes.items():
                digest = hashlib.new(algorithm.lower(), contents).hexdigest()
                self.write(self.pages / APT_DIST / path.parent / "by-hash" / algorithm / digest, contents)
                metadata += f" {digest} {len(contents):8d} {path}\n"
        if signed_path == APT_DIST / "InRelease":
            for path, contents in indexes.items():
                self.write(self.pages / APT_DIST / path, contents)
        source = self.write(self.root / "unsigned-release", metadata.encode())
        target = self.pages / signed_path
        target.parent.mkdir(parents=True, exist_ok=True)
        self.command("gpg", "--batch", "--output", target, "--clearsign", source)

    def make_arch_index(self, current_version=VERSIONS[-1]):
        index = self.pages / ARCH_INDEX
        index.mkdir(parents=True, exist_ok=True)
        for version in VERSIONS:
            name = self.arch_package(version)
            signature = index / f"{name}.sig"
            if not signature.exists():
                self.command("gpg", "--batch", "--output", signature, "--detach-sign",
                             self.releases / f"v{version}" / name)
        name = self.arch_package(current_version)
        package = (self.releases / f"v{current_version}" / name).read_bytes()
        desc = (f"%FILENAME%\n{name}\n\n%NAME%\npanora\n\n%VERSION%\n{current_version}-1\n\n"
                f"%SHA256SUM%\n{hashlib.sha256(package).hexdigest()}\n").encode()
        for name in ("panora.db", "panora.files"):
            target = index / name
            with tarfile.open(target, "w:gz") as archive:
                entry = tarfile.TarInfo(f"panora-{current_version}-1/desc")
                entry.size = len(desc)
                archive.addfile(entry, io.BytesIO(desc))
            self.command("gpg", "--batch", "--yes", "--detach-sign", target)

    def restore(self, check=True):
        return self.command(sys.executable, RESTORE, self.site, f"{self.base_url}/pages/",
                            "--release-base-url", f"{self.base_url}/releases/", check=check)

    def test_restores_exact_indexes_signatures_and_retained_release_assets(self):
        self.restore()
        for source in (path for path in self.pages.rglob("*") if path.is_file()):
            relative = source.relative_to(self.pages)
            self.assertEqual((self.site / relative).read_bytes(), source.read_bytes(), relative)
        for version in VERSIONS:
            for name, target in (
                (self.deb(version), Path("apt/pool/main/p/panora")),
                (self.arch_package(version), ARCH_INDEX),
            ):
                self.assertEqual((self.site / target / name).read_bytes(),
                                 (self.releases / f"v{version}" / name).read_bytes())

    def test_rejects_invalid_prior_signed_apt_metadata(self):
        (self.pages / "apt/previous/InRelease").write_bytes(b"not a signed APT index")
        result = self.restore(check=False)
        self.assertNotEqual(result.returncode, 0)
        self.assertIn(b"apt/previous/InRelease", result.stderr)
        self.assertFalse((self.site / APT_DIST / "InRelease").exists())

    def test_accepts_verified_apt_cleartext_without_a_final_newline(self):
        def run(*args):
            verified = self.command(*args).stdout
            return verified.rstrip(b"\n") if args[0] == "gpgv" and "--output" in args else verified

        with patch.object(restore_pages_feed, "run", side_effect=run):
            restore_pages_feed.restore(self.site, f"{self.base_url}/pages/", f"{self.base_url}/releases/")

        self.assertEqual((self.site / APT_DIST / "InRelease").read_bytes(),
                         (self.pages / APT_DIST / "InRelease").read_bytes())

    def test_rejects_a_changed_previous_apt_by_hash_index(self):
        previous = next(path for path in (self.pages / APT_DIST / APT_INDEX.parent / "by-hash/SHA512").iterdir()
                        if b"Version: 0.18.1-1\n" in path.read_bytes())
        previous.write_bytes(b"not the previously signed bytes")
        result = self.restore(check=False)
        self.assertNotEqual(result.returncode, 0)
        self.assertIn(b"APT index does not match apt/previous/InRelease", result.stderr)
        self.assertFalse((self.site / APT_DIST / "InRelease").exists())

    def test_rejects_replaced_arch_release_asset(self):
        version = VERSIONS[0]
        name = self.arch_package(version)
        (self.releases / f"v{version}" / name).write_bytes(b"replaced package")
        result = self.restore(check=False)
        self.assertNotEqual(result.returncode, 0)
        self.assertIn(name.encode(), result.stderr)
        self.assertFalse((self.site / ARCH_INDEX / "panora.db").exists())

    def test_rejects_valid_feeds_advertising_different_versions(self):
        self.make_arch_index(current_version=VERSIONS[1])
        result = self.restore(check=False)
        self.assertNotEqual(result.returncode, 0)
        self.assertIn(b"Signed Arch and APT indexes disagree on the current release", result.stderr)
        self.assertFalse((self.site / ARCH_INDEX / "panora.db").exists())

    def test_predeploy_check_rejects_live_feed_change(self):
        baseline = self.restore().stdout.decode().strip()
        check = (sys.executable, RESTORE, self.site, f"{self.base_url}/pages/", "--check-baseline", baseline)
        self.command(*check)
        (self.pages / APT_DIST / "InRelease").write_bytes(b"changed feed")
        result = self.command(*check, check=False)
        self.assertNotEqual(result.returncode, 0)
        self.assertIn(b"live package feeds changed after staging", result.stderr)
