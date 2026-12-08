"""Keep repository retention aligned with successful Pages deployments."""

import argparse
import json
import re
import subprocess


RELEASE_TAG = re.compile(r"v(?:0|[1-9][0-9]*)\.(?:0|[1-9][0-9]*)\.(?:0|[1-9][0-9]*)")
DEPLOY_JOB = "Publish package repositories"


def run(*command, input_text=None):
    return subprocess.run(command, input=input_text, stdout=subprocess.PIPE, text=True,
                          check=True, timeout=60).stdout


def previous_checkpoint(pages):
    message = run("git", "-C", pages, "log", "-1", "--first-parent", "--format=%B",
                  "--extended-regexp", "--grep=^Panora-Pages-(Tag|Run):", "HEAD")
    if not message:
        return None
    trailers = run("git", "-C", pages, "interpret-trailers", "--parse", input_text=message)
    tags = re.findall(r"^Panora-Pages-Tag: (.+)$", trailers, re.M)
    runs = re.findall(r"^Panora-Pages-Run: (.+)$", trailers, re.M)
    if (len(tags) != 1 or not RELEASE_TAG.fullmatch(tags[0]) or
            len(runs) != 1 or not re.fullmatch(r"[1-9][0-9]*", runs[0])):
        raise ValueError("the previous Pages commit has an invalid deployment checkpoint")
    return tags[0], runs[0]


def check_deployment(pages, tag, repository):
    prior = previous_checkpoint(pages)
    if prior is None or prior[0] == tag:
        return
    prior_tag, run_id = prior
    endpoint = f"repos/{repository}/actions/runs/{run_id}/jobs?filter=all&per_page=100"
    job_pages = json.loads(run("gh", "api", "--paginate", "--slurp", endpoint))
    if any(job["name"] == DEPLOY_JOB and job["status"] == "completed" and job["conclusion"] == "success"
           for page in job_pages for job in page["jobs"]):
        return
    raise ValueError(f"Pages deployment for {prior_tag} has not succeeded (workflow run {run_id}). "
                     f"Retry Publish release for {prior_tag} before publishing {tag}.")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("pages")
    parser.add_argument("tag")
    parser.add_argument("repository")
    args = parser.parse_args()
    try:
        check_deployment(args.pages, args.tag, args.repository)
    except (OSError, ValueError, KeyError, TypeError, subprocess.SubprocessError) as error:
        parser.exit(1, f"Pages deployment check failed: {error}\n")


if __name__ == "__main__":
    main()
