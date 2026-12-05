"""Sign a Pages snapshot containing verified Panora Ubuntu release packages."""

import argparse
import gzip
import hashlib
from pathlib import Path
import re
import shutil
import subprocess
import tempfile


POOL = Path("pool/main/p/panora")
DIST = Path("dists/resolute")
INDEX = Path("main/binary-amd64/Packages")
PACKAGE = re.compile(r"panora_((?:0|[1-9][0-9]*)\.(?:0|[1-9][0-9]*)\.(?:0|[1-9][0-9]*))-1_amd64\.deb")


def checksum(path, algorithm="sha256"):
    with path.open("rb") as data:
        return hashlib.file_digest(data, algorithm).hexdigest()


def run(*args, cwd=None, stdin=subprocess.DEVNULL):
    return subprocess.run(args, cwd=cwd, stdin=stdin, stdout=subprocess.PIPE, check=True, timeout=120).stdout


def package_version(path):
    return tuple(map(int, PACKAGE.fullmatch(path.name)[1].split(".")))


def verify_pool(repository, keyring, temporary):
    pool = repository / POOL
    packages = set(pool.iterdir()) if pool.is_dir() else set()
    release = repository / DIST / "InRelease"
    if not release.exists() and not packages:
        return packages
    verified = temporary / "previous"
    run("gpgv", "--keyring", keyring, "--output", verified, release)
    fields = verified.read_text().split("\nSHA256:\n")
    if len(fields) != 2:
        raise ValueError("The signed APT release has no SHA256 index checksums.")
    entries = re.findall(rf"^ ([a-f0-9]{{64}}) +[0-9]+ +{re.escape(str(INDEX))}$", fields[1], re.M)
    index = repository / DIST / INDEX
    if entries != [checksum(index)]:
        raise ValueError("Packages does not match the signed APT release.")
    indexed = set()
    for entry in index.read_text().strip().split("\n\n"):
        filename = re.findall(r"^Filename: (.+)$", entry, re.M)
        hashes = re.findall(r"^SHA256: ([a-f0-9]{64})$", entry, re.M)
        if (len(filename) != 1 or Path(filename[0]).parent != POOL
                or not PACKAGE.fullmatch(Path(filename[0]).name)):
            raise ValueError("The signed APT index names an unexpected package.")
        path = repository / filename[0]
        if path not in packages or path in indexed or path.is_symlink() or hashes != [checksum(path)]:
            raise ValueError(f"The APT pool does not match the signed index for {path.name}.")
        indexed.add(path)
    if indexed != packages:
        raise ValueError("The APT pool has unindexed packages.")
    return packages


def stage_repository(package, site, public_key, signer):
    repository = site / "apt"
    target = repository / POOL / package.name
    index = repository / DIST / INDEX
    with tempfile.TemporaryDirectory(prefix="panora-apt-sign-") as temporary:
        temporary = Path(temporary)
        keyring = temporary / "panora.gpg"
        keyring.write_bytes(run("gpg", "--batch", "--dearmor", "--output", "-", public_key))
        packages = verify_pool(repository, keyring, temporary)
        if any(package_version(previous) > package_version(package) for previous in packages):
            raise ValueError("The APT repository already contains a newer Panora release.")
        if target in packages:
            if checksum(target) != checksum(package):
                raise ValueError("The published APT package for this version differs.")
        else:
            target.parent.mkdir(parents=True, exist_ok=True)
            shutil.copyfile(package, target)

        index.parent.mkdir(parents=True, exist_ok=True)
        index.write_bytes(run("apt-ftparchive", "packages", str(POOL), cwd=repository))
        compressed = index.with_suffix(".gz")
        compressed.write_bytes(gzip.compress(index.read_bytes(), mtime=0))
        for algorithm in ("sha256", "sha512"):
            by_hash = index.parent / "by-hash" / algorithm.upper()
            by_hash.mkdir(parents=True, exist_ok=True)
            for path in (index, compressed):
                shutil.copyfile(path, by_hash / checksum(path, algorithm))

        metadata = {
            "Origin": "Panora", "Label": "Panora", "Suite": "resolute", "Codename": "resolute",
            "Architectures": "amd64", "Components": "main", "Acquire-By-Hash": "yes",
        }
        options = [f"-o=APT::FTPArchive::Release::{key}={value}" for key, value in metadata.items()]
        release = temporary / "Release"
        release.write_bytes(run("apt-ftparchive", *options, "release", str(DIST), cwd=repository))
        signed = temporary / "InRelease"
        run("gpg", "--batch", "--pinentry-mode", "loopback", "--passphrase-fd", "0", "--local-user", signer + "!",
            "--digest-algo", "SHA512", "--output", signed, "--clearsign", release, stdin=None)
        run("gpgv", "--keyring", keyring, signed)
        shutil.copyfile(signed, repository / DIST / "InRelease")
        shutil.copyfile(public_key, repository / "panora-archive-key.asc")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("package", type=Path, help="package already checked by stage-release.py verify-ubuntu")
    parser.add_argument("site", type=Path)
    parser.add_argument("public_key", type=Path)
    parser.add_argument("signer")
    args = parser.parse_args()
    if not PACKAGE.fullmatch(args.package.name) or not re.fullmatch(r"[A-F0-9]{40}", args.signer):
        parser.error("Provide a versioned amd64 package and the full signing subkey fingerprint.")
    try:
        stage_repository(args.package.resolve(strict=True), args.site.resolve(strict=True),
                         args.public_key.resolve(strict=True), args.signer)
    except (OSError, ValueError, subprocess.SubprocessError) as error:
        parser.exit(1, f"APT staging failed: {error}\n")


if __name__ == "__main__":
    main()
