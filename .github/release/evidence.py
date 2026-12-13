"""Select GitHub-recorded qualification and recover the retained 1.1.1 archives."""
import hashlib
import io
import json
import os
from pathlib import Path
import re
import subprocess
import sys
import zipfile

from verify import RELEASE_FILES, REVISION, VERSION, require, run

LEGACY_REVISION = "3e2d5f6fa149853431abf9b0917eecc8951c5e3c"
LEGACY_RUN = 45340533435
LEGACY_ATTEMPT = 3
# Artifact IDs and archive digests from GitHub's retained run, not release uploads.
LEGACY_ARCHIVES = (
    (15649355412, "765f149faf968753245c83c27ed62deb8260289a331cf53501c6c2bd466b972a"),
    (15648101804, "006abfa286c418cf6e07c0c409cab20ad41530df06a25e5d06fd07b57bba2ef2"),
    (15648031932, "bbc89fea61c77284f031fafe3372eb63bf6899ff3cf656d46cf1f912b195f88a"),
    (15648227801, "71cfc1302daf21b5e74d35041b262efb066fd66cd22a533f70759733cc44426c"),
    (15648091787, "04da44a28860dd55133fb2b0ce54d636fdda3fa98282441264e090b6dc40b1ba"),
)
NATIVE_JOBS = ("Linux x64 native runner", "Windows x64 native runner", "macOS ARM64 native runner")
SOFTWARE_JOBS = ("integrated", "android-emulator-ui", "map-software-acceptance")


def api(path, paginate=False):
    command = ["gh", "api"]
    if paginate:
        command.append("--paginate")
    response = run(*command, f"repos/{os.environ['GITHUB_REPOSITORY']}/{path}")
    if not paginate:
        return json.loads(response)
    pages = []
    decoder = json.JSONDecoder()
    while response.strip():
        page, offset = decoder.raw_decode(response.lstrip())
        pages.append(page)
        response = response.lstrip()[offset:]
    return pages


class QualificationRejected(ValueError):
    """GitHub returned job evidence that does not qualify the candidate."""


def require_jobs(jobs, required, signing_job=None):
    by_name = {job["name"]: job for job in jobs if job["name"] in required}
    if len(by_name) != len(required):
        raise QualificationRejected("Missing mandatory qualification jobs")
    for name in sorted(required):
        job = by_name[name]
        if job["status"] != "completed" or job["conclusion"] != "success":
            raise QualificationRejected(f"Mandatory qualification did not pass: {name} ({job['conclusion']})")
        if name == signing_job and not any(
                step["name"] == "Sign the release APK with the permanent field key"
                and step["conclusion"] == "success" for step in job["steps"]):
            raise QualificationRejected("The permanent APK signing step did not pass")
        print(f"{name}: success ({job['html_url']})")


def eligible_jobs(run_id, attempt, required, signing_job=None):
    jobs = api(f"actions/runs/{run_id}/attempts/{attempt}/jobs")["jobs"]
    try:
        require_jobs(jobs, required, signing_job)
    except QualificationRejected as rejection:
        print(f"Rejecting evidence from run {run_id}, attempt {attempt}: {rejection}")
        return False
    return True


def check_run(run_data, revision, branch, event):
    require(run_data["head_sha"] == revision and run_data["head_branch"] == branch
            and run_data["event"] == event and run_data["path"] == ".github/workflows/ci.yml"
            and run_data["head_repository"]["full_name"] == os.environ["GITHUB_REPOSITORY"],
            "Qualification source, branch, workflow or repository differs")
    require(run_data["status"] == "completed" and run_data["conclusion"] == "success",
            "Qualification run did not complete successfully")


def version_key(tag):
    return tuple(map(int, tag.removeprefix("v").split(".")))


def source_version(revision):
    gradle = run("git", "show", f"{revision}:android/app/build.gradle.kts")
    name = re.findall(r'^\s*versionName\s*=\s*"([^"]+)"\s*$', gradle, re.M)
    code = re.findall(r"^\s*versionCode\s*=\s*([0-9]+)\s*$", gradle, re.M)
    require(len(name) == len(code) == 1, "Could not resolve Android version from candidate source")
    return name[0], int(code[0])


def releases():
    return [release for page in api("releases?per_page=100", True) for release in page]


def candidate(version, revision, published):
    """Validate immutable identity, and version progression for a new publication."""
    require(VERSION.fullmatch(version) and REVISION.fullmatch(revision), "Invalid version or revision")
    branch = f"release/v{version}"
    require(api(f"git/ref/heads/{branch}")["object"]["sha"] == revision,
            "Canonical release branch differs from the requested revision")
    subprocess.run(["git", "merge-base", "--is-ancestor", revision, os.environ["GITHUB_SHA"]],
                   check=True)
    name, code = source_version(revision)
    require(name == version, "Candidate source versionName differs from the requested version")
    if version == "1.1.1":
        require(revision == LEGACY_REVISION and code == 3, "Unexpected historical candidate")
        return code, 2
    if published:
        return code, 0
    older = [release["tag_name"] for release in releases() if not release["draft"]
             and VERSION.fullmatch(release["tag_name"].removeprefix("v"))
             and release["tag_name"].startswith("v") and release["tag_name"] != f"v{version}"]
    require(bool(older), "No earlier published GNSS release to compare")
    previous = max(older, key=version_key)
    require(version_key(version) > version_key(previous), "Release version must increase")
    _, previous_code = source_version(f"refs/tags/{previous}")
    require(code > previous_code, "Android versionCode must increase")
    return code, previous_code


def matching_attempt(run_id, attempt, revision):
    artifacts = api(f"actions/runs/{run_id}/artifacts?per_page=100")["artifacts"]
    name = f"GNSS-release-{revision}-{attempt}"
    return sum(a["name"] == name and not a["expired"] for a in artifacts) == 1


def reusable_publication(revision):
    # A prior publication may have qualified successfully before a network or
    # permission failure. Match the current protected workflow revision.
    path = ("actions/runs?event=workflow_dispatch&status=completed"
            f"&head_sha={os.environ['GITHUB_SHA']}&branch=main&per_page=30")
    required = ("qualify / GNSS qualification", *(f"qualify / {name}" for name in SOFTWARE_JOBS),
                *(f"qualify / native-release / {name}" for name in NATIVE_JOBS))
    for record in api(path)["workflow_runs"]:
        if (record["head_repository"]["full_name"] != os.environ["GITHUB_REPOSITORY"]
                or record["path"] != ".github/workflows/release.yml"
                or record["id"] == int(os.environ["GITHUB_RUN_ID"])):
            continue
        run_id, attempt = record["id"], record["run_attempt"]
        if not matching_attempt(run_id, attempt, revision):
            continue
        if eligible_jobs(run_id, attempt, required, "qualify / integrated"):
            return run_id, attempt
    return "", ""


def select(version, revision):
    published = any(release["tag_name"] == f"v{version}" and not release["draft"]
                    for release in releases())
    code, previous_code = candidate(version, revision, published)
    branch = f"release/v{version}"
    run_id, attempt = "", ""
    if not published and version == "1.1.1":
        run_data = api(f"actions/runs/{LEGACY_RUN}/attempts/{LEGACY_ATTEMPT}")
        check_run(run_data, revision, branch, "push")
        jobs = api(f"actions/runs/{LEGACY_RUN}/attempts/{LEGACY_ATTEMPT}/jobs")["jobs"]
        require_jobs(jobs, SOFTWARE_JOBS)
        run_id, attempt = LEGACY_RUN, LEGACY_ATTEMPT
    elif not published:
        path = ("actions/workflows/ci.yml/runs?event=workflow_dispatch&status=success"
                f"&head_sha={revision}&branch=release%2Fv{version}&per_page=30")
        required = (*SOFTWARE_JOBS, "GNSS qualification",
                    *(f"native-release / {name}" for name in NATIVE_JOBS))
        for run_data in api(path)["workflow_runs"]:
            check_run(run_data, revision, branch, "workflow_dispatch")
            candidate_id, candidate_attempt = run_data["id"], run_data["run_attempt"]
            if (matching_attempt(candidate_id, candidate_attempt, revision)
                    and eligible_jobs(candidate_id, candidate_attempt, required, "integrated")):
                run_id, attempt = candidate_id, candidate_attempt
                break
        if not run_id:
            run_id, attempt = reusable_publication(revision)
    with open(os.environ["GITHUB_OUTPUT"], "a", encoding="utf-8") as output:
        print(f"code={code}\nprevious_code={previous_code}\nrun_id={run_id}\nattempt={attempt}"
              f"\npublished={str(published).lower()}", file=output)


def source_tree_matches(tested, parents, tree):
    return (tested["tree"]["sha"] == tree
            and [parent["sha"] for parent in tested["parents"]] == parents)


def promotion_source(head, tree):
    """Find proof that the identical integration tree completed the dev PR gates."""
    parents = run("git", "show", "-s", "--format=%P", head).split()
    if len(parents) != 2:
        return None
    source = [pr for pr in api(f"commits/{head}/pulls")
              if pr["merged_at"] and pr["merge_commit_sha"] == head and pr["base"]["ref"] == "dev"
              and pr["head"]["sha"] == parents[1]
              and pr["head"]["repo"] and pr["head"]["repo"]["full_name"] == os.environ["GITHUB_REPOSITORY"]]
    if len(source) != 1:
        return None
    pr = source[0]
    runs = api("actions/workflows/ci.yml/runs?event=pull_request&status=success"
               f"&head_sha={parents[1]}&per_page=30")["workflow_runs"]
    required = (*SOFTWARE_JOBS, "GNSS qualification", *(f"native-pr / {name}" for name in NATIVE_JOBS))
    for record in runs:
        if record["head_branch"] != pr["head"]["ref"]:
            continue
        check_run(record, parents[1], pr["head"]["ref"], "pull_request")
        run_id, attempt = record["id"], record["run_attempt"]
        artifacts = api(f"actions/runs/{run_id}/artifacts?per_page=100")["artifacts"]
        for artifact in artifacts:
            match = re.fullmatch(rf"GNSS-release-([0-9a-f]{{40}})-{attempt}", artifact["name"])
            if not match or artifact["expired"] or artifact["workflow_run"]["head_sha"] != parents[1]:
                continue
            tested_revision = match[1]
            evidence = api(f"git/commits/{tested_revision}")
            if source_tree_matches(evidence, parents, tree) and eligible_jobs(run_id, attempt, required):
                return tested_revision, run_id
    return None


def promotion():
    candidate_sha = os.environ["GITHUB_SHA"]
    head = os.environ["HEAD_SHA"]
    base = os.environ["BASE_SHA"]
    require(os.environ["HEAD_REF"] == "dev" and os.environ["HEAD_REPO"] == os.environ["GITHUB_REPOSITORY"],
            "Promotions must come from this repository's dev branch")
    require(run("git", "rev-parse", "HEAD").strip() == candidate_sha, "Unexpected promotion checkout")
    subprocess.run(["git", "merge-base", "--is-ancestor", base, head], check=True)
    tree = run("git", "rev-parse", f"{candidate_sha}^{{tree}}").strip()
    require(run("git", "rev-parse", f"{head}^{{tree}}").strip() == tree,
            "Proposed promotion differs from the integrated dev tree")
    try:
        evidence = promotion_source(head, tree)
    except subprocess.CalledProcessError:
        print("GitHub evidence is unavailable. Qualifying the promotion from source.")
        evidence = None
    if evidence:
        revision, run_id = evidence
        summary = (f"Promotion {candidate_sha} and tested integration {revision} share tree {tree}. "
                   f"Mandatory qualifications passed in [run {run_id}]"
                   f"({os.environ['GITHUB_SERVER_URL']}/{os.environ['GITHUB_REPOSITORY']}/actions/runs/{run_id}).")
        print(summary)
        with open(os.environ["GITHUB_STEP_SUMMARY"], "a", encoding="utf-8") as output:
            print(summary, file=output)
    with open(os.environ["GITHUB_OUTPUT"], "a", encoding="utf-8") as output:
        print(f"reused={str(bool(evidence)).lower()}", file=output)


def recover_legacy(root):
    root.mkdir(parents=True, exist_ok=True)
    found = set()
    for artifact_id, digest in LEGACY_ARCHIVES:
        prefix = f"repos/{os.environ['GITHUB_REPOSITORY']}/actions/artifacts/{artifact_id}"
        artifact = api(f"actions/artifacts/{artifact_id}")
        provenance = artifact["workflow_run"]
        require(not artifact["expired"] and provenance["id"] == LEGACY_RUN
                and provenance["head_sha"] == LEGACY_REVISION and artifact["digest"] == f"sha256:{digest}",
                f"Unexpected provenance for retained archive {artifact_id}")
        archive = subprocess.check_output(["gh", "api", f"{prefix}/zip"])
        require(hashlib.sha256(archive).hexdigest() == digest, f"Archive checksum mismatch: {artifact_id}")
        with zipfile.ZipFile(io.BytesIO(archive)) as zipped:
            for member in zipped.namelist():
                name = Path(member).name
                if name in RELEASE_FILES:
                    require(name not in found, f"Retained assets contain a duplicate {name}")
                    (root / name).write_bytes(zipped.read(member))
                    found.add(name)
    require(found == RELEASE_FILES, "Retained archives lack required files")
    manifest = json.loads((root / "manifest.json").read_text())
    expected = f"{os.environ['GITHUB_SERVER_URL']}/{os.environ['GITHUB_REPOSITORY']}/actions/runs/{LEGACY_RUN}"
    require(manifest["build"]["workflow_run"] == expected
            and manifest["build"]["ref"] == "refs/heads/release/v1.1.1", "Legacy build provenance differs")


if __name__ == "__main__":
    if sys.argv[1] == "select":
        select(*sys.argv[2:])
    elif sys.argv[1] == "recover-legacy":
        recover_legacy(Path(sys.argv[2]))
    elif sys.argv[1] == "promotion":
        promotion()
    else:
        raise SystemExit("Unknown evidence operation")
