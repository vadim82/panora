"""Stage verified Arch, Ubuntu and macOS assets for the same Panora release commit."""

import argparse
import hashlib
import json
from pathlib import Path
import re
import shutil
import subprocess
import sys
import tempfile


ROOT = Path(__file__).resolve().parents[1]


def verify_checksum(path, checksums):
    with path.open("rb") as file:
        digest = hashlib.file_digest(file, "sha256").hexdigest()
    entries = [line for line in checksums if line.endswith(f"  {path.name}")]
    if entries != [f"{digest}  {path.name}"]:
        raise RuntimeError(f"Checksum verification failed for {path.name}.")
    return entries[0] + "\n"


def arch_assets(arch, revision, version, staged):
    receipt = (arch / "RELEASE-RECEIPT.txt").read_text().splitlines()
    recorded = [line.removeprefix("Revision: ") for line in receipt if line.startswith("Revision: ")]
    if recorded != [revision]:
        raise RuntimeError("The Arch receipt does not match the selected source revision.")
    names = [line.removeprefix("Artifact: ") for line in receipt if line.startswith("Artifact: ")]
    package_versions = rf"(?:{re.escape(version)}|r\d+\.{revision[:12]})"
    if len(names) != 1 or not re.fullmatch(rf"panora-{package_versions}-\d+-x86_64\.pkg\.tar\.zst", names[0]):
        raise RuntimeError("The Arch receipt must name one x86-64 package for the selected commit.")
    checksums = (arch / "SHA256SUMS").read_text().splitlines()
    source_line = verify_checksum(arch / f"panora-{revision}.tar.gz", checksums)
    recipe = arch / "PKGBUILD"
    recipe_line = verify_checksum(recipe, checksums)
    release_labels = [line for line in recipe.read_text().splitlines() if line.startswith("_release_version=")]
    if release_labels != [f"_release_version='{version}'"]:
        raise RuntimeError("The Arch recipe was not built with the selected release version.")
    package = staged / names[0]
    shutil.copyfile(arch / package.name, package)
    package_line = verify_checksum(package, checksums)
    if any(receipt.count(line.rstrip("\n")) != 1 for line in (source_line, recipe_line, package_line)):
        raise RuntimeError("The Arch checksums do not match the build receipt.")
    (staged / "SHA256SUMS").write_text(package_line)


def macos_assets(macos, revision, version, staged=None):
    receipts = list(macos.glob("RELEASE-RECEIPT.macos-*.json"))
    if len(receipts) != 1:
        raise RuntimeError("Select one verified macOS release output directory.")
    receipt = json.loads(receipts[0].read_text())
    build = receipt["artifact"]["build"]
    arch = build["Architecture"]
    if (arch not in {"arm64", "x86_64"} or build["Version"] != version
            or build["SourceRevision"] != revision or build["SourceDirty"] is not False
            or receipt["mode"] != "headless-smoke" or not receipt["checks"]
            or receipt["temporary_profile_removed"] is not True
            or receipt["artifact"]["signature"] != "verified locally"
            or build["Signing"] != "ad-hoc; local use only"
            or build["BuildMacOS"] != receipt["release"]["minimum_macos"]):
        raise RuntimeError("The macOS receipt does not match the selected release and verified build.")
    name = f"panora-v{version}-{revision[:12]}-macos-{arch}-adhoc.zip"
    if receipt["release"]["archive"] != name or receipts[0].name != f"RELEASE-RECEIPT.macos-{arch}.json":
        raise RuntimeError("The macOS receipt does not identify the expected release archive.")
    checksum_name = f"SHA256SUMS.macos-{arch}"
    checksums = (macos / checksum_name).read_text().splitlines()
    archive = macos / name
    if staged is not None:
        shutil.copyfile(archive, staged / name)
        archive = staged / name
    checksum_line = verify_checksum(archive, checksums)
    if checksum_line.split()[0] != receipt["release"]["sha256"]:
        raise RuntimeError("The macOS archive checksum does not match the preflight receipt.")
    if staged is not None:
        (staged / checksum_name).write_text(checksum_line)
        (staged / receipts[0].name).write_text(json.dumps(receipt, indent=2, sort_keys=True) + "\n")


def ubuntu_assets(ubuntu, revision, version, staged=None):
    name = f"panora_{version}-1_amd64.deb"
    receipt_name = "RELEASE-RECEIPT.ubuntu-amd64.txt"
    receipt = (ubuntu / receipt_name).read_text()
    fields = {
        "Revision": revision,
        "Modified": "false",
        "Version": version,
        "Platform": "Ubuntu 26.04 amd64",
        "Artifact": name,
    }
    for field, value in fields.items():
        entries = [line for line in receipt.splitlines() if line.startswith(f"{field}:")]
        if entries != [f"{field}: {value}"]:
            raise RuntimeError(f"The Ubuntu receipt has an unexpected {field} field.")

    checksum_name = "SHA256SUMS.ubuntu-amd64"
    checksums = (ubuntu / checksum_name).read_text().splitlines()
    if len(checksums) != 1:
        raise RuntimeError(f"Expected one checksum for {name} in {checksum_name}.")
    package = ubuntu / name
    if staged is not None:
        shutil.copyfile(package, staged / name)
        package = staged / name
    checksum_line = verify_checksum(package, checksums)
    metadata = subprocess.run(
        ["dpkg-deb", "-f", str(package), "Package", "Version", "Architecture", "X-Panora-Revision"],
        check=True, stdin=subprocess.DEVNULL, stdout=subprocess.PIPE, text=True, timeout=10,
    ).stdout.splitlines()
    if sorted(metadata) != [
        "Architecture: amd64", "Package: panora", f"Version: {version}-1", f"X-Panora-Revision: {revision}",
    ]:
        raise RuntimeError(f"The Ubuntu package metadata does not match {name}.")
    if staged is not None:
        (staged / checksum_name).write_text(checksum_line)
        (staged / receipt_name).write_text(receipt)


def stage_release(root, revision, version, arch, macos, ubuntu, destination):
    if not re.fullmatch(r"[0-9]+\.[0-9]+\.[0-9]+", version):
        raise RuntimeError("Choose a three-part release version, for example 0.4.0.")
    revision = subprocess.run(
        ["git", "rev-parse", "--verify", "--end-of-options", f"{revision}^{{commit}}"],
        cwd=root, check=True, stdin=subprocess.DEVNULL, stdout=subprocess.PIPE,
        text=True, timeout=10,
    ).stdout.strip()
    destination = destination.absolute()
    if destination.exists() or destination.is_symlink():
        raise RuntimeError("Select a new staging directory.")
    with tempfile.TemporaryDirectory(prefix=".panora-release-assets-", dir=destination.parent) as temporary:
        staged = Path(temporary) / "verified"
        staged.mkdir()
        arch_assets(arch, revision, version, staged)
        macos_assets(macos, revision, version, staged)
        ubuntu_assets(ubuntu, revision, version, staged)
        destination.mkdir()
        staged.rename(destination)
    return revision


def verify_platform(platform, verify):
    parser = argparse.ArgumentParser(prog=f"stage-release.py {sys.argv[1]}")
    parser.add_argument("revision")
    parser.add_argument("version")
    parser.add_argument("directory", type=Path)
    options = parser.parse_args(sys.argv[2:])
    if not re.fullmatch(r"[a-f0-9]{40}", options.revision) or not re.fullmatch(r"[0-9]+\.[0-9]+\.[0-9]+", options.version):
        parser.error("Provide the full source commit and release version.")
    try:
        verify(options.directory, options.revision, options.version)
    except (RuntimeError, OSError, subprocess.SubprocessError, KeyError, TypeError, ValueError) as error:
        parser.exit(1, f"Panora {platform} release verification failed: {error}\n")
    print(f"Verified Panora v{options.version} {platform} assets from {options.revision}.")


def main():
    verifiers = {"verify-macos": ("macOS", macos_assets), "verify-ubuntu": ("ubuntu", ubuntu_assets)}
    if len(sys.argv) > 1 and (verifier := verifiers.get(sys.argv[1])):
        verify_platform(*verifier)
        return
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("revision")
    parser.add_argument("version")
    parser.add_argument("arch", type=Path)
    parser.add_argument("macos", type=Path)
    parser.add_argument("ubuntu", type=Path)
    parser.add_argument("output", type=Path)
    options = parser.parse_args()
    try:
        revision = stage_release(ROOT, options.revision, options.version, options.arch, options.macos, options.ubuntu, options.output)
    except (RuntimeError, OSError, subprocess.SubprocessError, KeyError, TypeError, ValueError) as error:
        parser.exit(1, f"Panora release staging failed: {error}\n")
    print(f"Panora v{options.version} from {revision}: {options.output}")


if __name__ == "__main__":
    main()
