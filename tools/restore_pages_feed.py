"""Restore the signed live feeds with package files from GitHub Releases."""

import argparse
import gzip
import hashlib
import http.client
import io
from pathlib import Path
import re
import secrets
import subprocess
import tarfile
import tempfile
from urllib.parse import urlsplit
from urllib.request import Request, urlopen
import zlib

from check_pages_budget import MAX_SITE_BYTES


RELEASES = "https://github.com/vadim82/panora/releases/download/"
VERSION = r"(?:0|[1-9][0-9]*)\.(?:0|[1-9][0-9]*)\.(?:0|[1-9][0-9]*)"
APT_DIST = "apt/dists/resolute"
APT_CURRENT = f"{APT_DIST}/InRelease"
APT_PREVIOUS = "apt/previous/InRelease"
APT_INDEX = "main/binary-amd64/Packages"
APT_PACKAGE = re.compile(fr"pool/main/p/panora/panora_({VERSION})-1_amd64\.deb")
ARCH_DIR = "arch/x86_64"
ARCH_DATABASES = tuple(f"{ARCH_DIR}/{name}" for name in ("panora.db", "panora.files"))
FEED_HEADS = (APT_CURRENT, APT_PREVIOUS, *ARCH_DATABASES, *(f"{path}.sig" for path in ARCH_DATABASES))
MAX_METADATA_BYTES = 1024 * 1024


def url_base(value):
    parsed = urlsplit(value)
    loopback = parsed.scheme == "http" and parsed.hostname in {"localhost", "127.0.0.1", "::1"}
    if (not (parsed.scheme == "https" or loopback) or not parsed.hostname
            or parsed.username or parsed.password or parsed.query or parsed.fragment):
        raise argparse.ArgumentTypeError("Use an HTTPS base URL or a loopback HTTP fixture.")
    return value.rstrip("/") + "/"


def download(base_url, path, limit, output, *, fresh=False):
    url = base_url + path
    headers = {}
    if fresh:
        url += "?restore=" + secrets.token_hex(12)
        headers["Cache-Control"] = "no-cache"
    size = 0
    with urlopen(Request(url, headers=headers), timeout=30) as response:
        while chunk := response.read(64 * 1024):
            size += len(chunk)
            if size > limit:
                raise ValueError(f"Download exceeds its allowed size: {path}")
            output.write(chunk)
    return size


def metadata(base_url, path):
    result = io.BytesIO()
    download(base_url, path, MAX_METADATA_BYTES, result, fresh=True)
    return result.getvalue()


def live_heads(base_url):
    return {path: metadata(base_url, path) for path in FEED_HEADS}


def baseline_digest(heads):
    return hashlib.sha256(b"".join(hashlib.sha256(heads[path]).digest() for path in FEED_HEADS)).hexdigest()


def run(*args):
    return subprocess.run(args, stdin=subprocess.DEVNULL, stdout=subprocess.PIPE,
                          check=True, timeout=60).stdout


def write(site, name, contents):
    path = site / name
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_bytes(contents)


def file_digest(path):
    with path.open("rb") as stream:
        return hashlib.file_digest(stream, "sha256").hexdigest()


def apt_release_indexes(site, base_url, release, keyring):
    signed = run("gpgv", "--keyring", keyring, "--output", "-", site / release).decode()
    # GnuPG versions differ on whether the verified cleartext ends with a newline.
    signed = signed.rstrip("\n") + "\n"
    contents = {}
    for algorithm, length in (("SHA256", 64), ("SHA512", 128)):
        section = re.search(rf"(?m)^{algorithm}:\n((?: [^\n]+\n)+)", signed)
        if not section:
            raise ValueError(f"Missing {algorithm} checksums in {release}.")
        for name in (APT_INDEX, APT_INDEX + ".gz"):
            entries = re.findall(rf"(?m)^ ([a-f0-9]{{{length}}}) +([0-9]+) +{re.escape(name)}$",
                                 section[1])
            if len(entries) != 1:
                raise ValueError(f"Missing or ambiguous {algorithm} checksum for {name} in {release}.")
            digest, size = entries[0]
            path = f"{APT_DIST}/{Path(name).parent}/by-hash/{algorithm}/{digest}"
            data = metadata(base_url, path)
            if len(data) != int(size) or hashlib.new(algorithm.lower(), data).hexdigest() != digest:
                raise ValueError(f"APT index does not match {release}: {path}")
            if name in contents and contents[name] != data:
                raise ValueError(f"APT by-hash indexes disagree for {name} in {release}.")
            contents[name] = data
            write(site, path, data)
    with gzip.GzipFile(fileobj=io.BytesIO(contents[APT_INDEX + ".gz"])) as compressed:
        if compressed.read(MAX_METADATA_BYTES + 1) != contents[APT_INDEX]:
            raise ValueError(f"Compressed APT index does not match the plain index in {release}.")
    return contents


def apt_packages(index):
    packages = {}
    for entry in index.decode().strip().split("\n\n"):
        names = re.findall(r"(?m)^Filename: (.+)$", entry)
        hashes = re.findall(r"(?m)^SHA256: ([a-f0-9]{64})$", entry)
        match = APT_PACKAGE.fullmatch(names[0]) if len(names) == 1 else None
        if not match or len(hashes) != 1 or match[1] in packages:
            raise ValueError("Unexpected package record in signed APT index.")
        packages[match[1]] = ("apt/" + names[0], hashes[0])
    if not 1 <= len(packages) <= 2:
        raise ValueError("Signed APT index exceeds the supported rollback window.")
    return packages


def versions(packages):
    return sorted(packages, key=lambda version: tuple(map(int, version.split("."))))


def arch_record(site, path, keyring, version):
    archive = site / path
    run("gpgv", "--keyring", keyring, site / f"{path}.sig", archive)
    with tarfile.open(archive, mode="r:gz") as index:
        records = [member for member in index if member.isfile() and member.name.endswith("/desc")]
        if len(records) != 1 or records[0].size > MAX_METADATA_BYTES:
            raise ValueError(f"Expected one Panora package record in {path}.")
        with index.extractfile(records[0]) as record:
            description = record.read().decode()
    expected_name = f"panora-{version}-1-x86_64.pkg.tar.zst"
    hashes = re.findall(r"(?m)^%SHA256SUM%\n([a-f0-9]{64})$", description)
    if (len(hashes) != 1 or f"%FILENAME%\n{expected_name}\n" not in description
            or f"%VERSION%\n{version}-1\n" not in description):
        raise ValueError(f"Signed Arch and APT indexes disagree on the current release: {path}")
    return hashes[0]


def release_package(site, base_url, version, path, limit):
    target = site / path
    target.parent.mkdir(parents=True, exist_ok=True)
    with target.open("wb") as output:
        size = download(base_url, f"v{version}/{target.name}", limit, output)
    return target, size


def restore(site, base_url, release_url):
    heads = live_heads(base_url)
    with tempfile.TemporaryDirectory(prefix=".restore-feed-", dir=site) as temporary:
        work = Path(temporary)
        keyrings = {}
        for repo, certificate in (("apt", "panora-archive-key.asc"), ("arch", "panora-signing-key.asc")):
            keyrings[repo] = work / f"{repo}.gpg"
            keyrings[repo].write_bytes(run("gpg", "--homedir", work, "--batch", "--dearmor", "--output", "-",
                                          site / repo / certificate))
        staging = work / "feed"
        for path, contents in heads.items():
            write(staging, path, contents)

        current = apt_release_indexes(staging, base_url, APT_CURRENT, keyrings["apt"])
        previous = apt_release_indexes(staging, base_url, APT_PREVIOUS, keyrings["apt"])
        current_packages = apt_packages(current[APT_INDEX])
        previous_packages = apt_packages(previous[APT_INDEX])
        current_version = versions(current_packages)[-1]
        retained = previous_packages | current_packages
        if (len(retained) > 3 or versions(retained)[-1] != current_version
                or current_version in previous_packages
                or versions(current_packages)[:-1] != versions(previous_packages)[-1:]
                or any(current_packages[version] != previous_packages[version]
                       for version in current_packages.keys() & previous_packages.keys())):
            raise ValueError("Signed APT indexes disagree on the rollback window.")
        for name, contents in current.items():
            write(staging, f"{APT_DIST}/{name}", contents)

        arch_hashes = {arch_record(staging, path, keyrings["arch"], current_version) for path in ARCH_DATABASES}
        if len(arch_hashes) != 1:
            raise ValueError("Signed Arch indexes disagree on the package checksum.")
        arch_hash = arch_hashes.pop()

        budget = MAX_SITE_BYTES
        for version in versions(retained):
            apt_path, expected_hash = retained[version]
            package, size = release_package(staging, release_url, version, apt_path, budget)
            budget -= size
            if file_digest(package) != expected_hash:
                raise ValueError(f"Release package does not match the signed APT index: {apt_path}")

            # Since Ubuntu support began, both feeds have published the same stable tags together.
            # The current and previous APT indexes identify the three successfully deployed tags.
            arch_path = f"{ARCH_DIR}/panora-{version}-1-x86_64.pkg.tar.zst"
            package, size = release_package(staging, release_url, version, arch_path, budget)
            budget -= size
            signature = f"{arch_path}.sig"
            write(staging, signature, metadata(base_url, signature))
            run("gpgv", "--keyring", keyrings["arch"], staging / signature, package)
            if version == current_version and file_digest(package) != arch_hash:
                raise ValueError(f"Release package does not match the signed Arch index: {arch_path}")

        if live_heads(base_url) != heads:
            raise ValueError("The live package feeds changed during restore. Retry the publication.")
        for path in staging.rglob("*"):
            if path.is_file():
                target = site / path.relative_to(staging)
                target.parent.mkdir(parents=True, exist_ok=True)
                path.replace(target)
    return baseline_digest(heads)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("site", type=Path)
    parser.add_argument("base_url", type=url_base)
    parser.add_argument("--release-base-url", type=url_base, default=RELEASES)
    parser.add_argument("--check-baseline", metavar="SHA256")
    args = parser.parse_args()
    try:
        if args.check_baseline is not None:
            if baseline_digest(live_heads(args.base_url)) != args.check_baseline:
                raise ValueError("The live package feeds changed after staging. Retry the publication.")
        else:
            print(restore(args.site.resolve(strict=True), args.base_url, args.release_base_url))
    except (OSError, ValueError, EOFError, http.client.HTTPException, subprocess.SubprocessError,
            tarfile.TarError, zlib.error) as error:
        parser.exit(1, f"Pages feed restore failed: {error}\n")


if __name__ == "__main__":
    main()
