"""Create and merge release-generated formula PRs from trusted main."""

import json
import os
import re
import subprocess
import sys
import time
from pathlib import Path

from ci_scope import FORMULA, FORMULA_PIN, git, is_formula_bump

TAG = r"v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)"
BRANCH = "automation/homebrew-"
ACTIONS_BOT = "github-actions[bot]"
GO_JOBS = (
    "Native client frontend",
    "Lint (CLI and service)",
    "Lint (Native bridge)",
    "Test (ubuntu-latest)",
    "Test (macos-latest)",
)


class ChecksPending(ValueError):
    pass


def gh(*args):
    return subprocess.check_output(["gh", *args])


def api(endpoint, *args):
    return json.loads(gh("api", f"repos/{os.environ['GITHUB_REPOSITORY']}/{endpoint}", *args))


def version(tag):
    match = re.fullmatch(TAG, tag)
    if not match:
        raise ValueError("Expected a stable release tag in vX.Y.Z form.")
    return tuple(map(int, match.groups()))


def formula_pin(contents):
    pins = list(FORMULA_PIN.finditer(contents))
    if len(pins) != 1:
        raise ValueError("Expected one tag and revision in Formula/panora.rb.")
    return pins[0]


def formula_update(contents, tag, revision):
    pin = formula_pin(contents)
    return (
        contents[: pin.start()]
        + pin[1] + f'"{tag}",\n'.encode()
        + pin[2] + f'"{revision}"'.encode()
        + contents[pin.end() :]
    )


def head_matches(base, head, tag, revision):
    fork = git("merge-base", base, head).decode().strip()
    paths = git("diff", "--name-only", "-z", "--no-renames", fork, head)
    if paths != FORMULA.encode() + b"\0" or not is_formula_bump(fork, head):
        return False
    expected = formula_update(git("show", f"{fork}:{FORMULA}"), tag, revision)
    # The generated patch must also apply exactly to the formula on current main.
    return (
        git("show", f"{head}:{FORMULA}") == expected
        and formula_update(git("show", f"{base}:{FORMULA}"), tag, revision) == expected
    )


def report(message):
    print(message)
    with open(os.environ["GITHUB_STEP_SUMMARY"], "a", encoding="utf-8") as summary:
        summary.write(message + "\n\n")


def released_versions():
    pages = api("releases?per_page=100", "--paginate", "--slurp")
    return {
        r["tag_name"]
        for page in pages
        for r in page
        if not r["draft"] and not r["prerelease"] and re.fullmatch(TAG, r["tag_name"])
    }


def release_revision(tag):
    stable = released_versions()
    if tag not in stable:
        raise ValueError(f"{tag} is not a published stable release.")
    latest = max(stable, key=version)
    if tag != latest:
        report(f"{tag} is older than the published stable release {latest}.")
        return None
    sha = api(f"commits/refs/tags/{tag}")["sha"]
    if not re.fullmatch(r"[0-9a-f]{40}", sha):
        raise ValueError("GitHub did not resolve the release tag to a commit.")
    if subprocess.run(["git", "merge-base", "--is-ancestor", sha, "HEAD"]).returncode != 0:
        raise ValueError(f"The release commit for {tag} is outside the history of main.")
    return sha


def find_pr(tag):
    owner = os.environ["GITHUB_REPOSITORY_OWNER"]
    prs = api(
        "pulls", "--method", "GET",
        "-f", "state=all", "-f", f"head={owner}:{BRANCH}{tag}", "-f", "base=main",
    )
    return next((pr for pr in prs if pr["state"] == "open"), prs[0] if prs else None)


def pull_request_problem(pr, base, branch, tag, revision):
    bots = {ACTIONS_BOT, f"{os.getenv('APP_SLUG', '')}[bot]"}
    repo = os.environ["GITHUB_REPOSITORY"]
    if (
        pr["user"]["type"] != "Bot"
        or pr["user"]["login"] not in bots
        or (pr["head"]["repo"] or {}).get("full_name") != repo
        or pr["head"]["ref"] != branch
        or (pr["base"]["repo"] or {}).get("full_name") != repo
        or pr["base"]["ref"] != "main"
    ):
        return "The PR was not created by the release workflow for this repository and tag."
    # GitHub can return a new PR before the synthetic pull ref exists. The
    # verified same-repository branch was pushed before the PR was created.
    git("fetch", "--no-tags", "origin", f"refs/heads/{branch}")
    if git("rev-parse", "FETCH_HEAD").decode().strip() != pr["head"]["sha"]:
        return "The PR head changed during inspection."
    if not head_matches(base, pr["head"]["sha"], tag, revision):
        return "The diff differs from the generated tag and revision update."
    return None


def check_problem(run, jobs, expected, head):
    if run["conclusion"] != "success":
        return f"The workflow concluded with {run['conclusion']}."
    for name, allowed in expected.items():
        matches = [job for job in jobs if job["name"] == name and job["head_sha"] == head]
        if len(matches) != 1:
            return f"The {name} check is missing from the current attempt."
        job = matches[0]
        if job["status"] != "completed" or job["conclusion"] not in allowed:
            return f"The {name} check did not pass."
    return None


def verification_problem(pr):
    branch = pr["head"]["ref"]
    head = pr["head"]["sha"]
    go_checks = {name: {"success", "skipped", "neutral"} for name in GO_JOBS}
    go_checks["Determine app check scope"] = {"success"}
    brew_checks = {"install": {"success"}}
    for workflow, expected in (("go.yml", go_checks), ("homebrew.yml", brew_checks)):
        runs = api(
            f"actions/workflows/{workflow}/runs", "--method", "GET",
            "-f", "event=pull_request", "-f", f"head_sha={head}", "-f", f"branch={branch}",
            "-f", "per_page=1",
        )["workflow_runs"]
        if not runs:
            raise ChecksPending(f"Waiting for the {workflow} pull-request workflow for {head}.")
        run = runs[0]
        if (
            (run["head_repository"] or {}).get("full_name") != os.environ["GITHUB_REPOSITORY"]
            or run["head_sha"] != head
            or run["head_branch"] != branch
            or run["event"] != "pull_request"
        ):
            return f"The {workflow} workflow does not match this PR head."
        if run["status"] == "action_required" or run["conclusion"] == "action_required":
            return f"{workflow} requires approval for this existing PR. [Run details]({run['html_url']})."
        if run["status"] != "completed":
            raise ChecksPending(f"{workflow} is {run['status'].replace('_', ' ')}. [Run details]({run['html_url']}).")
        jobs = api(f"actions/runs/{run['id']}/attempts/{run['run_attempt']}/jobs")["jobs"]
        problem = check_problem(run, jobs, expected, head)
        if problem:
            return f"{workflow} {problem} [Run details]({run['html_url']})."

    reviews = api(f"pulls/{pr['number']}/reviews?per_page=100", "--paginate", "--slurp")
    decisive = {}
    for page in reviews:
        for review in page:
            if review["user"] and review["state"] in {"APPROVED", "CHANGES_REQUESTED", "DISMISSED"}:
                decisive[review["user"]["login"]] = review["state"]
    if "CHANGES_REQUESTED" in decisive.values():
        return "A reviewer has requested changes."

    status = json.loads(gh(
        "pr", "view", str(pr["number"]), "--repo", os.environ["GITHUB_REPOSITORY"],
        "--json", "reviewDecision,mergeStateStatus",
    ))
    if status["reviewDecision"] in {"REVIEW_REQUIRED", "CHANGES_REQUESTED"}:
        return f"GitHub reports {status['reviewDecision'].lower().replace('_', ' ')}."
    if status["mergeStateStatus"] in {"UNKNOWN", "UNSTABLE"}:
        raise ChecksPending("Waiting for GitHub to finish evaluating the merge.")
    if status["mergeStateStatus"] != "CLEAN":
        return f"GitHub reports merge state {status['mergeStateStatus'].lower()}."
    return None


def update_revision(tag):
    version(tag)
    formula = Path(FORMULA).read_bytes()
    current = re.search(rb'"(v[0-9.]+)"', formula_pin(formula)[0])[1].decode()
    if version(current) >= version(tag):
        report(f"The formula already tracks Panora {current}.")
        return None
    return release_revision(tag)


def create_pr(tag, revision):
    branch = BRANCH + tag
    if git("ls-remote", "origin", f"refs/heads/{branch}"):
        git("fetch", "--no-tags", "origin", f"refs/heads/{branch}")
        if not head_matches("HEAD", "FETCH_HEAD", tag, revision):
            raise ValueError(f"The existing {branch} branch contains a different change.")
    else:
        formula = Path(FORMULA)
        formula.write_bytes(formula_update(formula.read_bytes(), tag, revision))
        subprocess.run(["ruby", "-c", FORMULA], check=True)
        git("add", "--", FORMULA)
        git("diff", "--cached", "--check")
        bot = f"{os.environ['APP_SLUG']}[bot]"
        user_id = json.loads(gh("api", f"users/{bot.replace('[', '%5B').replace(']', '%5D')}"))["id"]
        git("config", "user.name", bot)
        git("config", "user.email", f"{user_id}+{bot}@users.noreply.github.com")
        gh("auth", "setup-git")
        git("commit", "-m", f"Update Homebrew formula to Panora {tag}")
        git("push", "origin", f"HEAD:refs/heads/{branch}")
    body = f"The Homebrew formula now tracks Panora {tag} and its exact release commit."
    repo = os.environ["GITHUB_REPOSITORY"]
    body += f"\n\n[Publish release runs](https://github.com/{repo}/actions/workflows/publish.yml)"
    pr = api(
        "pulls", "--method", "POST", "-f", "base=main", "-f", f"head={branch}",
        "-f", f"title=Update Homebrew formula to Panora {tag}", "-f", f"body={body}",
    )
    report(f"Opened the formula update. [Formula PR]({pr['html_url']}).")
    return pr


def merge_pr(number, head):
    result = api(f"pulls/{number}/merge", "--method", "PUT", "-f", f"sha={head}", "-f", "merge_method=merge")
    if not result["merged"]:
        raise ValueError("GitHub declined to merge the verified PR.")
    report(f"Merged formula PR #{number} at verified head {head}.")


def plan():
    if update_revision(os.environ["RELEASE_TAG"]):
        with open(os.environ["GITHUB_OUTPUT"], "a", encoding="utf-8") as output:
            output.write("update=true\n")


def as_app(operation, *args):
    token = os.environ["GH_TOKEN"]
    os.environ["GH_TOKEN"] = os.environ["APP_TOKEN"]
    try:
        return operation(*args)
    finally:
        os.environ["GH_TOKEN"] = token


def publish():
    tag = os.environ["RELEASE_TAG"]
    revision = update_revision(tag)
    if not revision:
        return
    # Creating a formula commit advances the checkout's HEAD before validation.
    base = git("rev-parse", "HEAD").decode().strip()
    pr = find_pr(tag)
    if pr:
        report(f"Reusing the existing PR for {tag}. [Formula PR]({pr['html_url']}).")
    else:
        pr = as_app(create_pr, tag, revision)
    if pr["state"] != "open":
        raise ValueError(f"The existing formula PR for {tag} is closed.")
    branch = BRANCH + tag
    problem = pull_request_problem(pr, base, branch, tag, revision)
    if problem:
        raise ValueError(problem)

    deadline = time.monotonic() + 53 * 60
    last_pending = ""
    while True:
        try:
            problem = verification_problem(pr)
        except ChecksPending as pending:
            if time.monotonic() >= deadline:
                raise ValueError(f"Timed out waiting for formula checks. {pending}") from pending
            if str(pending) != last_pending:
                last_pending = str(pending)
                report(last_pending)
            time.sleep(15)
        else:
            if problem:
                raise ValueError(problem)
            break

    # Refresh main and recheck the PR before writing. GitHub independently
    # enforces branch protection and the supplied head SHA at merge.
    git("fetch", "--no-tags", "origin", "refs/heads/main")
    git("checkout", "--detach", "FETCH_HEAD")
    current_revision = update_revision(tag)
    if not current_revision:
        return
    current = find_pr(tag)
    head = pr["head"]["sha"]
    if current_revision != revision or not current or current["state"] != "open" or current["head"]["sha"] != head:
        raise ValueError("The release or PR head changed before merge.")
    problem = pull_request_problem(current, "HEAD", branch, tag, revision) or verification_problem(current)
    if problem:
        raise ValueError(problem)
    as_app(merge_pr, current["number"], head)


if __name__ == "__main__":
    try:
        {"plan": plan, "publish": publish}[sys.argv[1]]()
    except (ValueError, subprocess.CalledProcessError) as error:
        report(str(error))
        sys.exit(1)
