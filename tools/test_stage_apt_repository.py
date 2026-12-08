"""Exercise the signed APT snapshot with real Debian and OpenPGP tools."""

import gzip
import hashlib
from http.server import SimpleHTTPRequestHandler, ThreadingHTTPServer
import os
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile
import threading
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

    def test_rollover_retains_previous_client_indexes_and_package_downloads(self):
        versions = [f"0.{minor}.0" for minor in range(9, 14)]
        previous_index = None
        for number, version in enumerate(versions):
            self.stage(self.build(version))
            index = self.index.read_bytes()
            advertised = [f"Version: {value}-1\n" for value in versions[max(0, number - 1):number + 1]]
            self.assertEqual(index.decode().count("Version:"), len(advertised))
            for entry in advertised:
                self.assertIn(entry, index.decode())
            pool = self.site / "apt/pool/main/p/panora"
            self.assertEqual({path.name for path in pool.iterdir()},
                             {f"panora_{value}-1_amd64.deb" for value in versions[max(0, number - 2):number + 1]})
            if previous_index is not None:
                for algorithm in ("sha256", "sha512"):
                    digest = hashlib.new(algorithm, previous_index).hexdigest()
                    self.assertEqual((self.index.parent / "by-hash" / algorithm.upper() / digest).read_bytes(),
                                     previous_index)
                for entry in previous_index.decode().strip().split("\n\n"):
                    fields = dict(line.split(": ", 1) for line in entry.splitlines() if ": " in line)
                    package = self.site / "apt" / fields["Filename"]
                    self.assertEqual(hashlib.sha256(package.read_bytes()).hexdigest(), fields["SHA256"])
            self.assertLessEqual(sum(1 for _ in (self.index.parent / "by-hash").glob("*/*")), 8)
            previous_index = index
        before = {path.relative_to(self.site): path.read_bytes() for path in self.site.rglob("*") if path.is_file()}
        self.stage(self.root / f"panora_{versions[-1]}-1_amd64.deb")
        # A retry keeps the previous publication's indexes and package window.
        for path, contents in before.items():
            if path.name != "InRelease":
                self.assertEqual((self.site / path).read_bytes(), contents)
        result = self.stage(self.build(versions[-2]), check=False)
        self.assertIn("already contains a newer Panora release", result.stderr)

    def test_migrates_unbounded_index_without_breaking_previous_clients(self):
        repository = self.site / "apt"
        pool = repository / "pool/main/p/panora"
        pool.mkdir(parents=True)
        for minor in (9, 10, 11, 12):
            package = self.build(f"0.{minor}.0")
            shutil.copyfile(package, pool / package.name)
        self.index.parent.mkdir(parents=True)
        result = subprocess.run(["apt-ftparchive", "packages", "pool/main/p/panora"], cwd=repository,
                                capture_output=True, check=True, timeout=30)
        self.index.write_bytes(result.stdout)
        self.index.with_suffix(".gz").write_bytes(gzip.compress(result.stdout, mtime=0))
        release = self.root / "legacy-release"
        result = subprocess.run(["apt-ftparchive", "release", "dists/resolute"], cwd=repository,
                                capture_output=True, check=True, timeout=30)
        release.write_bytes(result.stdout)
        self.command("gpg", "--batch", "--output", repository / "dists/resolute/InRelease",
                     "--clearsign", release)
        legacy_index = self.index.read_bytes()
        self.stage(self.build("0.13.0"))
        self.assertEqual(len(list(pool.iterdir())), 5)
        old_hash = self.index.parent / "by-hash/SHA256" / hashlib.sha256(legacy_index).hexdigest()
        self.assertEqual(old_hash.read_bytes(), legacy_index)
        self.stage(self.build("0.14.0"))
        self.assertEqual({path.name for path in pool.iterdir()},
                         {f"panora_0.{minor}.0-1_amd64.deb" for minor in (12, 13, 14)})
        self.assertFalse(old_hash.exists())

    @unittest.skipUnless(shutil.which("apt-get"), "requires the APT client")
    def test_client_with_previous_signed_release_downloads_by_hash_and_old_package(self):
        for minor in (9, 10, 11):
            self.stage(self.build(f"0.{minor}.0"))
        previous = (self.site / "apt/dists/resolute/InRelease").read_bytes()
        self.stage(self.build("0.12.0"))
        requests = []
        site = self.site

        class Handler(SimpleHTTPRequestHandler):
            def __init__(self, *args, **kwargs):
                super().__init__(*args, directory=str(site), **kwargs)

            def do_GET(self):
                requests.append(self.path)
                if self.path == "/apt/dists/resolute/InRelease":
                    self.send_response(200)
                    self.send_header("Content-Length", str(len(previous)))
                    self.end_headers()
                    self.wfile.write(previous)
                else:
                    super().do_GET()

            def log_message(self, *args):
                pass

        server = ThreadingHTTPServer(("127.0.0.1", 0), Handler)
        thread = threading.Thread(target=server.serve_forever, daemon=True)
        thread.start()
        self.addCleanup(server.server_close)
        self.addCleanup(thread.join)
        self.addCleanup(server.shutdown)
        client = self.root / "client"
        (client / "lists/partial").mkdir(parents=True)
        (client / "status").touch()
        source = client / "sources.list"
        source.write_text(f"deb [signed-by={self.key}] http://127.0.0.1:{server.server_port}/apt resolute main\n")
        options = ["-o", f"Dir::Etc::sourcelist={source}", "-o", "Dir::Etc::sourceparts=-",
                   "-o", f"Dir::State::lists={client / 'lists'}", "-o", f"Dir::State::status={client / 'status'}",
                   "-o", "APT::Sandbox::User=", "-o", "Acquire::Languages=none"]
        self.command("apt-get", *options, "update")
        self.assertTrue(any("/by-hash/" in path for path in requests), requests)
        result = subprocess.run(["apt-get", *options, "download", "panora=0.10.0-1"], cwd=client,
                                capture_output=True, text=True, timeout=30)
        self.assertEqual(result.returncode, 0, result.stderr)
        downloaded = client / "panora_0.10.0-1_amd64.deb"
        self.assertEqual(downloaded.read_bytes(), (self.root / downloaded.name).read_bytes())

    def test_rejects_tampering_with_retained_previous_index_and_package(self):
        for minor in (9, 10, 11):
            self.stage(self.build(f"0.{minor}.0"))
        old_package = self.site / "apt/pool/main/p/panora/panora_0.9.0-1_amd64.deb"
        original = old_package.read_bytes()
        old_package.write_bytes(b"tampered rollback")
        result = self.stage(self.build("0.12.0"), check=False)
        self.assertIn("APT pool does not match the signed index", result.stderr)
        old_package.write_bytes(original)
        previous = self.site / "apt/previous/InRelease"
        previous.write_text("tampered signature")
        result = self.stage(self.build("0.12.0"), check=False)
        self.assertNotEqual(result.returncode, 0)
        self.assertNotIn("0.12.0-1", self.index.read_text())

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
