"""Reject a staged Pages tree before it approaches GitHub Pages' 1 GB limit."""

import argparse
from pathlib import Path
import stat


MAX_SITE_BYTES = 800_000_000


def check_budget(site, limit=MAX_SITE_BYTES):
    total = 0
    for path in site.rglob("*"):
        if ".git" in path.relative_to(site).parts:
            continue
        info = path.lstat()
        if stat.S_ISDIR(info.st_mode):
            continue
        if not stat.S_ISREG(info.st_mode):
            raise ValueError(f"Pages requires regular files: {path.relative_to(site)}")
        total += info.st_size
    if total > limit:
        raise ValueError(f"Staged Pages site uses {total:,} bytes; budget is {limit:,} bytes. "
                         "Keep older packages in GitHub Releases; do not deploy this tree.")
    return total


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("site", type=Path)
    args = parser.parse_args()
    if not args.site.is_dir():
        parser.error("Provide the staged site directory.")
    try:
        total = check_budget(args.site)
    except (OSError, ValueError) as error:
        parser.exit(1, f"Pages budget check failed: {error}\n")
    print(f"Staged Pages site: {total:,} / {MAX_SITE_BYTES:,} bytes")


if __name__ == "__main__":
    main()
