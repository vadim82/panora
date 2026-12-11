import os
from pathlib import Path
import subprocess
import tempfile
import unittest
from unittest.mock import patch

import ci_reuse

BASE, HEAD, TESTED, MERGED, TREE = (c * 40 for c in "abcde")
REPO = "example/panora"


class ReuseTest(unittest.TestCase):
    def setUp(self):
        self.run_data = {
            "id": 123, "display_title": f"PR #42 merge {TESTED}",
            "head_repository": {"full_name": REPO}, "head_sha": HEAD,
            "status": "completed", "conclusion": "success", "run_attempt": 1,
        }
        self.pr = {"merged": True, "merge_commit_sha": MERGED, "base": {"ref": "main"}}
        self.merge = {"tree": {"sha": TREE}, "parents": [{"sha": BASE}, {"sha": HEAD}]}
        self.jobs = [{"name": name, "conclusion": "success"} for name in ci_reuse.APP_JOBS]
        self.responses = {
            f"actions/workflows/go.yml/runs?event=pull_request&head_sha={HEAD}&per_page=1":
                {"workflow_runs": [self.run_data]},
            "pulls/42": self.pr,
            f"git/commits/{TESTED}": self.merge,
            "actions/runs/123/attempts/1/jobs": {"jobs": self.jobs, "total_count": len(self.jobs)},
        }
        self.enterContext(patch.dict(os.environ, GITHUB_REPOSITORY=REPO))
        self.api = self.enterContext(patch("ci_reuse.api", side_effect=self.responses.__getitem__))
        commands = {
            ("show", "-s", "--format=%P", MERGED): f"{BASE} {HEAD}".encode(),
            ("rev-parse", f"{MERGED}^{{tree}}"): TREE.encode(),
        }
        self.git = self.enterContext(patch("ci_reuse.git", side_effect=lambda *args: commands[args]))

    def test_full_suite_for_identical_tree_and_parents(self):
        self.assertEqual(ci_reuse.verified_run(BASE, MERGED), 123)

    def test_no_reuse_for_direct_push_or_multiple_merges(self):
        self.assertIsNone(ci_reuse.verified_run(TREE, MERGED))
        self.git.side_effect = None
        self.git.return_value = BASE.encode()
        self.assertIsNone(ci_reuse.verified_run(BASE, MERGED))
        self.api.assert_not_called()

    def test_mismatched_evidence(self):
        for record, change in (
            (self.run_data, {"display_title": "old run"}),
            (self.run_data, {"conclusion": "failure"}),
            (self.run_data, {"head_repository": {"full_name": "fork/panora"}}),
            (self.run_data, {"head_sha": BASE}),
            (self.run_data, {"run_attempt": 2}),
            (self.pr, {"merge_commit_sha": TESTED}),
            (self.pr, {"merged": False}),
            (self.pr, {"base": {"ref": "other"}}),
            (self.merge, {"tree": {"sha": HEAD}}),
            (self.merge, {"parents": [{"sha": TREE}, {"sha": HEAD}]}),
            (self.jobs[0], {"conclusion": "skipped"}),
            (self.jobs[0], {"name": "unexpected"}),
        ):
            with self.subTest(change=change), patch.dict(record, change):
                self.assertIsNone(ci_reuse.verified_run(BASE, MERGED))
        self.jobs.pop()
        self.assertIsNone(ci_reuse.verified_run(BASE, MERGED))

    def test_output_only_on_verified_success(self):
        with tempfile.TemporaryDirectory() as directory:
            output = Path(directory, "output")
            summary = Path(directory, "summary")
            with patch.dict(os.environ, GITHUB_OUTPUT=str(output), GITHUB_STEP_SUMMARY=str(summary),
                            GITHUB_SERVER_URL="https://github.com"), patch("sys.argv", ["ci", BASE, MERGED]):
                with patch("ci_reuse.api", side_effect=subprocess.TimeoutExpired("gh", 12)):
                    ci_reuse.main()
                self.assertFalse(output.exists())
                ci_reuse.main()
                self.assertEqual(output.read_text(), "reuse=true\n")
                self.assertIn(f"{REPO}/actions/runs/123", summary.read_text())
