"""Verify PR test evidence for a single merge pushed to main."""

import json
import os
import re
import subprocess
import sys
from pathlib import Path

from ci_scope import git

APP_JOBS = {
    "Determine app check scope",
    "Native client frontend",
    "Test (ubuntu-latest)",
    "Test (macos-latest)",
    "Lint (CLI and service)",
    "Lint (Native bridge)",
}


def api(path):
    data = subprocess.check_output(
        ["gh", "api", f"repos/{os.environ['GITHUB_REPOSITORY']}/{path}"],
        timeout=12,
    )
    return json.loads(data)


def verified_run(before, commit):
    parents = git("show", "-s", "--format=%P", commit).decode().split()
    if len(parents) != 2 or parents[0] != before:
        return None
    head = parents[1]
    runs = api(
        f"actions/workflows/go.yml/runs?event=pull_request&head_sha={head}&per_page=1"
    )["workflow_runs"]
    if not runs:
        return None
    run = runs[0]
    if (
        run["status"] != "completed"
        or run["conclusion"] != "success"
        or run["head_sha"] != head
        or run["head_repository"]["full_name"] != os.environ["GITHUB_REPOSITORY"]
        or run["run_attempt"] != 1
    ):
        return None

    # The runs API reports the branch tip. The workflow records the actual
    # pull_request checkout (the synthetic merge) in its run name.
    match = re.fullmatch(r"PR #([0-9]+) merge ([0-9a-f]{40})", run["display_title"])
    if not match:
        return None
    number, tested = match.groups()
    pr = api(f"pulls/{number}")
    if not pr["merged"] or pr["merge_commit_sha"] != commit or pr["base"]["ref"] != "main":
        return None
    merge = api(f"git/commits/{tested}")
    if [p["sha"] for p in merge["parents"]] != parents:
        return None
    if merge["tree"]["sha"] != git("rev-parse", f"{commit}^{{tree}}").decode().strip():
        return None

    # A green workflow can include skipped jobs. Require the full suite.
    jobs = api(f"actions/runs/{run['id']}/attempts/1/jobs")
    if jobs["total_count"] != len(APP_JOBS) or len(jobs["jobs"]) != len(APP_JOBS):
        return None
    if {j["name"] for j in jobs["jobs"] if j["conclusion"] == "success"} != APP_JOBS:
        return None
    return run["id"]


def main():
    try:
        run_id = verified_run(*sys.argv[1:])
    except (OSError, subprocess.SubprocessError, KeyError, TypeError, ValueError) as error:
        print(f"PR verification unavailable ({type(error).__name__}).")
        run_id = None
    if run_id is None:
        print("Running the app suite on main.")
        return
    url = f"{os.environ['GITHUB_SERVER_URL']}/{os.environ['GITHUB_REPOSITORY']}/actions/runs/{run_id}"
    with Path(os.environ["GITHUB_STEP_SUMMARY"]).open("a") as summary:
        print(f"Identical merge tree and parents. Reused [passing PR checks]({url}).", file=summary)
    with Path(os.environ["GITHUB_OUTPUT"]).open("a") as output:
        print("reuse=true", file=output)


if __name__ == "__main__":
    main()
