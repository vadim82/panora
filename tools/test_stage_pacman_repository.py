"""Roll over a synthetic signed Arch feed without touching public artifacts."""

import os
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile
import unittest


STAGE = Path(__file__).resolve().parents[1] / "packaging/arch/stage-pacman-repository"
TOOLS = ("bash", "bsdtar", "repo-add", "vercmp", "gpg", "gpgv", "gpgconf", "zstd")


@unittest.skipUnless(sys.platform == "linux" and all(shutil.which(tool) for tool in TOOLS),
                     "requires Linux Arch packaging and OpenPGP tools")
class PacmanRepositoryTest(unittest.TestCase):
    def setUp(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        self.root = Path(temporary.name)
        self.site = self.root / "site"
        self.index = self.site / "arch/x86_64"
        self.index.mkdir(parents=True)
        keyhome = self.root / "gnupg"
        keyhome.mkdir(mode=0o700)
        self.env = os.environ | {"GNUPGHOME": str(keyhome)}
        self.addCleanup(self.command, "gpgconf", "--kill", "gpg-agent")
        self.command("gpg", "--batch", "--pinentry-mode", "loopback", "--passphrase", "",
                     "--quick-generate-key", "Panora pacman test", "ed25519", "sign", "1d")
        keys = self.command("gpg", "--with-colons", "--list-keys").stdout.splitlines()
        self.signer = next(line.split(":")[9] for line in keys if line.startswith("fpr:"))
        key = self.site / "arch/panora-signing-key.asc"
        key.write_text(self.command("gpg", "--batch", "--armor", "--export", self.signer).stdout)
        self.keyring = self.root / "keyring.gpg"
        self.command("gpg", "--batch", "--dearmor", "--output", self.keyring, key)
        # Substitute only the production trust anchor with this ephemeral key.
        self.stage_script = self.root / "stage-pacman-repository"
        self.stage_script.write_text(STAGE.read_text().replace(
            "8E2A94B8A2B91252C5B347FF787956F904D9C8B6", self.signer))
        initial = self.build("0.7.0")
        shutil.copyfile(initial, self.index / initial.name)
        self.command("gpg", "--batch", "--detach-sign", self.index / initial.name)
        self.command("repo-add", "--nocolor", "--include-sigs", "--sign", "--key", self.signer,
                     self.index / "panora.db.tar.gz", self.index / initial.name)
        # Pages checks out regular index files, not repo-add's aliases.
        for suffix in ("db", "files", "db.sig", "files.sig"):
            alias = self.index / f"panora.{suffix}"
            contents = alias.read_bytes()
            alias.unlink()
            alias.write_bytes(contents)
        for path in self.index.glob("*.tar.gz*"):
            path.unlink()

    def command(self, *args, check=True):
        return subprocess.run(args, check=check, capture_output=True, env=self.env,
                              text=True, timeout=30)

    def build(self, version, description="Test package"):
        contents = self.root / "contents"
        contents.mkdir(exist_ok=True)
        (contents / ".PKGINFO").write_text(
            f"pkgname = panora\npkgbase = panora\npkgver = {version}-1\n"
            f"pkgdesc = {description}\nurl = https://example.invalid\n"
            "builddate = 1\npackager = Test\nsize = 1\narch = x86_64\nlicense = MIT\n")
        package = self.root / f"panora-{version}-1-x86_64.pkg.tar.zst"
        self.command("bsdtar", "--zstd", "-cf", package, "-C", contents, ".PKGINFO")
        return package

    def stage(self, package, check=True):
        return self.command("bash", self.stage_script, package, self.site, self.signer, check=check)

    def test_signed_rollover_and_retry_keep_three_releases(self):
        for minor in (8, 9, 10, 11):
            package = self.build(f"0.{minor}.0")
            self.stage(package)
            expected = {f"panora-0.{value}.0-1-x86_64.pkg.tar.zst"
                        for value in range(max(7, minor - 2), minor + 1)}
            self.assertEqual({path.name for path in self.index.glob("*.pkg.tar.zst")}, expected)
            for name in expected:
                self.command("gpgv", "--keyring", self.keyring,
                             self.index / f"{name}.sig", self.index / name)
            for suffix in ("db", "files"):
                self.command("gpgv", "--keyring", self.keyring,
                             self.index / f"panora.{suffix}.sig", self.index / f"panora.{suffix}")
            self.assertIn(f"0.{minor}.0-1", self.command(
                "bsdtar", "-xOf", self.index / "panora.db", "panora-*/desc").stdout)
        before = {path.name: path.read_bytes() for path in self.index.iterdir()}
        self.stage(package)
        self.assertEqual({path.name: path.read_bytes() for path in self.index.iterdir()}, before)
        result = self.stage(self.build("0.10.0"), check=False)
        self.assertIn("already contains a newer Panora release", result.stderr)
        result = self.stage(self.build("0.11.0", "Changed build"), check=False)
        self.assertIn("published package for this version differs", result.stderr)


if __name__ == "__main__":
    unittest.main()
