"""Keep oversized or nonportable staged Pages trees out of deployment."""

from pathlib import Path
import tempfile
import unittest

from check_pages_budget import check_budget


class PagesBudgetTest(unittest.TestCase):
    def test_counts_all_published_content_and_excludes_git_metadata(self):
        with tempfile.TemporaryDirectory() as directory:
            site = Path(directory)
            (site / "apt").mkdir()
            (site / "apt/package.deb").write_bytes(b"12345")
            (site / "index.html").write_bytes(b"678")
            (site / ".git").mkdir()
            (site / ".git/objects").write_bytes(b"not published")
            self.assertEqual(check_budget(site, 8), 8)
            with self.assertRaisesRegex(ValueError, "budget is 7 bytes"):
                check_budget(site, 7)

    def test_rejects_symlinks_instead_of_undercounting_them(self):
        with tempfile.TemporaryDirectory() as directory:
            site = Path(directory)
            (site / "package").symlink_to("/etc/passwd")
            with self.assertRaisesRegex(ValueError, "regular files"):
                check_budget(site)


if __name__ == "__main__":
    unittest.main()
