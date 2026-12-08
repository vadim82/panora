"""Exercise the Pages rollover guard with real commits and isolated job data."""

from contextlib import chdir
import json
from pathlib import Path
import subprocess
import tempfile
import unittest
from unittest.mock import patch

import check_pages_deployment as guard


class PagesDeploymentTest(unittest.TestCase):
    def setUp(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        self.pages = Path(temporary.name)
        self.git("init", "-q")
        self.commit("Legacy feed")

    def git(self, *args):
        return subprocess.run(["git", "-C", self.pages, "-c", "user.name=Test", "-c", "user.email=test@example.invalid", *args],
                              stdout=subprocess.PIPE, text=True, check=True, timeout=10).stdout

    def commit(self, message, trailers=None):
        args = [] if trailers is None else ["-m", trailers]
        self.git("commit", "-q", "--allow-empty", "-m", message, *args)

    def stage(self, run_id):
        self.commit("Stage release", f"Panora-Pages-Tag: v0.17.0\nPanora-Pages-Run: {run_id}")

    def job_lookup(self, jobs, expected_run):
        actual_run = guard.run

        def fake_run(*command, **kwargs):
            if command[0] != "gh":
                return actual_run(*command, **kwargs)
            self.assertEqual(command, ("gh", "api", "--paginate", "--slurp",
                                       f"repos/example/panora/actions/runs/{expected_run}/jobs?filter=all&per_page=100"))
            return json.dumps(jobs)

        return patch.object(guard, "run", side_effect=fake_run)

    def test_legacy_branch_and_retry_need_no_job_lookup(self):
        with self.job_lookup([], "unused") as commands:
            guard.check_deployment(self.pages, "v0.17.0", "example/panora")
            self.stage(301)
            guard.check_deployment(self.pages, "v0.17.0", "example/panora")
        self.assertTrue(all(call.args[0] == "git" for call in commands.call_args_list))

    def test_pending_or_failed_deployment_blocks_new_tag(self):
        self.stage(301)
        self.commit("Update key without advancing the feed")
        success = {"name": "Stage signed APT repository", "status": "completed", "conclusion": "success"}
        for status, conclusion in (("waiting", None), ("completed", "failure"), ("completed", "cancelled")):
            deploy = {"name": guard.DEPLOY_JOB, "status": status, "conclusion": conclusion}
            with self.subTest(status=status, conclusion=conclusion), self.job_lookup([{"jobs": [success, deploy]}], 301):
                with self.assertRaisesRegex(ValueError, "Retry Publish release for v0.17.0"):
                    guard.check_deployment(self.pages, "v0.18.0", "example/panora")

    def test_same_tag_retry_records_its_successful_deployment(self):
        self.stage(301)
        self.stage(729)
        deploy = {"name": guard.DEPLOY_JOB, "status": "completed", "conclusion": "success"}
        with self.job_lookup([{"jobs": []}, {"jobs": [deploy]}], 729):
            guard.check_deployment(self.pages, "v0.18.0", "example/panora")

    def test_checkpoint_read_does_not_depend_on_callers_checkout(self):
        self.stage(301)
        with tempfile.TemporaryDirectory() as checkout, chdir(checkout):
            Path(".git").write_text("gitdir: unavailable\n")
            self.assertEqual(guard.previous_checkpoint(self.pages), ("v0.17.0", "301"))

    def test_unreadable_checkpoint_never_advances_the_feed(self):
        self.stage("malformed")
        with self.assertRaisesRegex(ValueError, "invalid deployment checkpoint"):
            guard.check_deployment(self.pages, "v0.18.0", "example/panora")


if __name__ == "__main__":
    unittest.main()
