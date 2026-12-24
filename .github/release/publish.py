"""Attach verified assets to a draft, verify downloads, then publish once.

Re-running with the same verified bundle is safe after any partial publication.
A run resumes the single matching draft, removes only incomplete uploads, uploads
missing files and refuses a release whose identity, notes or completed assets
differ from the verified evidence. An already published release is only verified.

GitHub's release listing is eventually consistent: a release that was just created
or edited can be missing or stale for a short time. Releases are therefore re-read
by ID, and the listing is polled until it agrees before any decision that depends on
it, such as creating a draft.
"""
import json
import os
from pathlib import Path
import re
import subprocess
import sys
import tempfile
import time
import urllib.request

from evidence import api, candidate, releases
from verify import RELEASE_FILES, file_info, require, run

# Bounded wait for the listing to agree: 5 + 10 + 15 + 20 + 25 seconds.
SETTLE_ATTEMPTS = 6
SETTLE_DELAY = 5
sleep = time.sleep


def repository():
    return os.environ["GITHUB_REPOSITORY"]


def title_for(tag):
    return f"{tag} (pre-release)"


def releases_for(tag):
    return [release for release in releases() if release["tag_name"] == tag]


def release_for(tag):
    matches = releases_for(tag)
    require(len(matches) <= 1, "Multiple releases use the requested tag: "
            + ", ".join(str(release["id"]) for release in matches)
            + ". Inspect them; delete only an unwanted draft, then re-dispatch.")
    return matches[0] if matches else None


def release_by_id(release_id):
    return api(f"releases/{release_id}")


def settle(read, accept):
    """Re-read until accept(value) holds; return the last value either way."""
    value = read()
    for attempt in range(1, SETTLE_ATTEMPTS):
        if accept(value):
            break
        sleep(SETTLE_DELAY * attempt)
        value = read()
    return value


def listed_release(tag, release_id=None):
    """The single listed release for tag, waiting for a known or suspected one."""
    if release_id is None:
        matches = settle(lambda: releases_for(tag), bool)
    else:
        matches = settle(lambda: releases_for(tag),
                         lambda found: release_id in [release["id"] for release in found])
    require(len(matches) <= 1, "Multiple releases use the requested tag: "
            + ", ".join(str(release["id"]) for release in matches)
            + ". Inspect them; delete only an unwanted draft, then re-dispatch.")
    if release_id is not None:
        require(matches and matches[0]["id"] == release_id,
                f"GitHub has not listed the new draft {release_id} for {tag}. "
                "Re-dispatch the same candidate; the draft is resumed, not duplicated.")
    return matches[0] if matches else None


def manifest_evidence(root):
    """Qualification run and attempt recorded inside the verified manifest."""
    build = json.loads((root / "manifest.json").read_text(encoding="utf-8"))["build"]
    server = os.environ.get("GITHUB_SERVER_URL", "https://github.com")
    match = re.fullmatch(rf"{re.escape(server)}/{re.escape(repository())}/actions/runs/([0-9]+)",
                         build["workflow_run"])
    require(match is not None, "Manifest qualification run is not from this repository")
    return match[1], str(build["attempt"])


def normalized(text):
    return (text or "").replace("\r\n", "\n").strip()


def check_identity(release, tag, revision, notes=None):
    """Refuse a release that differs from the one this candidate would publish."""
    require(release["tag_name"] == tag and release["prerelease"],
            f"Release {release['id']} is not the {tag} pre-release")
    require(release["name"] == title_for(tag), f"Release {release['id']} title differs")
    require(release["target_commitish"] in (revision, f"release/{tag}"),
            "Existing release targets another source")
    if notes is None:
        require(revision in (release["body"] or ""),
                "Published release notes do not name the candidate revision")
    else:
        require(normalized(release["body"]) == normalized(notes),
                f"Existing draft {release['id']} notes differ from the verified evidence. "
                "Inspect the draft; delete it only if nothing in it is wanted, then re-dispatch.")


def clear_incomplete_uploads(release):
    """Remove draft uploads that never completed, for example after a lost connection."""
    require(release["draft"], "Only a draft can recover an incomplete upload")
    for asset in release["assets"]:
        if asset["name"] in RELEASE_FILES and asset["state"] != "uploaded":
            latest = release_by_id(release["id"])
            require(latest["draft"], "Release changed during upload recovery")
            current = next((item for item in latest["assets"] if item["id"] == asset["id"]), None)
            require(current == asset, f"Asset changed during upload recovery: {asset['name']}")
            run("gh", "api", f"repos/{repository()}/releases/assets/{asset['id']}",
                "--method", "DELETE")
            print(f"Removed incomplete draft upload: {asset['name']} ({asset['state']}, "
                  f"{asset['size']} bytes)", flush=True)
    return release_by_id(release["id"])


def download_asset(release, asset, target):
    if release["draft"]:
        subprocess.run(["gh", "release", "download", release["tag_name"], "--pattern", asset["name"],
                        "--dir", str(target.parent), "--repo", repository()], check=True)
    else:
        with urllib.request.urlopen(asset["browser_download_url"], timeout=90) as source:
            target.write_bytes(source.read(asset["size"] + 1))


def check_metadata(release, root):
    """Refuse unexpected, duplicate or differing completed assets before any write."""
    assets = {asset["name"]: asset for asset in release["assets"]}
    require(len(assets) == len(release["assets"]) and assets.keys() <= RELEASE_FILES,
            "Unexpected or duplicate release assets")
    for name, asset in sorted(assets.items()):
        if asset["state"] != "uploaded":
            continue
        expected = file_info(root / name)
        require(asset["size"] == expected["bytes"] and asset["digest"] == f"sha256:{expected['sha256']}",
                f"GitHub asset metadata differs: {name}")
    return assets


def check_assets(release, root, complete):
    assets = check_metadata(release, root)
    if complete:
        require(assets.keys() == RELEASE_FILES, "Release does not contain all six assets")
    for name, asset in sorted(assets.items()):
        require(asset["state"] == "uploaded", f"Release upload is incomplete: {name}")
        expected = file_info(root / name)
        with tempfile.TemporaryDirectory() as directory:
            target = Path(directory) / name
            download_asset(release, asset, target)
            require(target.is_file() and file_info(target) == expected,
                    f"Downloaded release asset differs: {name}")
        print(f"{name} {expected['bytes']} {expected['sha256']}", flush=True)
    return assets.keys()


def tag_revision(tag):
    refs = api(f"git/matching-refs/tags/{tag}")
    matches = [ref for ref in refs if ref["ref"] == f"refs/tags/{tag}"]
    if not matches:
        return None
    obj = matches[0]["object"]
    while obj["type"] == "tag":
        obj = api(f"git/tags/{obj['sha']}")["object"]
    require(obj["type"] == "commit", "Release tag does not reference a commit")
    return obj["sha"]


def release_notes(tag, revision, run_id, attempt):
    changelog = run("git", "show", f"{revision}:CHANGELOG.md")
    header = f"## [{tag.removeprefix('v')}]"
    section = changelog.split(header, 1)[1].split("\n## [", 1)[0]
    changes = section.partition("\n")[2].split("### Qualification and limitations")[0].strip()
    repo = os.environ["GITHUB_REPOSITORY"]
    return f"""**Software-qualified pre-release.** Source `{revision}` on `release/{tag}`.
[Qualification run {run_id}, attempt {attempt}](https://github.com/{repo}/actions/runs/{run_id}/attempts/{attempt}).

{changes}

### Installation and upgrades

- Verify the six downloads using `sha256sum -c SHA256SUMS`. The checksum file lists the four binaries and the manifest.
- Android 8.0 and later. Verify delivery of any queued data and back up field records before updating.
  Install with `adb install -r GNSS-Tracker-debug.apk` over 1.1.0 or 1.1.1. This debuggable APK uses
  the permanent field signing certificate. For 1.0.0, confirm delivery and backup before removing
  the old APK, which used a different key. Uninstalling removes data on the phone.
- Run the portable Command executable for macOS Apple silicon, Windows x64, or Linux x64.
  On macOS and Linux, give the download execute permission with `chmod +x`. Start Command from a
  terminal and open the local dashboard URL it prints. Command executables are unsigned.
  Preserve the existing data directory and offline maps. Enhanced maps require `-enhanced-map`;
  the optional native preparation pack is installed independently.

### Acceptance outstanding

The exact Command executables passed CI native smoke and pack compatibility on all three platforms.
Physical handset behavior, native desktop field use, LAN and fleet/endurance retests, live provider
acquisition, and real downloader/pack recovery remain open in
[#115](https://github.com/{repo}/issues/115), [#124](https://github.com/{repo}/issues/124),
and [#125](https://github.com/{repo}/issues/125). Fixture timings do not predict live downloads.
The reported 1 km Enhanced extraction and 5 km terrain cases still need field retesting.
Enhanced maps remain opt-in. The alternative vector acquisition architecture remains research.

GPL-3.0-only. See `LICENSE` and `THIRD_PARTY_NOTICES.md`.
"""


def create_tag(tag, revision):
    created = json.loads(run("gh", "api", f"repos/{repository()}/git/refs", "--method", "POST",
                             "-f", f"ref=refs/tags/{tag}", "-f", f"sha={revision}"))
    require(created["ref"] == f"refs/tags/{tag}" and created["object"]["sha"] == revision,
            "GitHub created a different tag")


def create_draft(tag, revision, notes):
    payload = {"tag_name": tag, "target_commitish": revision, "name": title_for(tag),
               "body": notes, "draft": True, "prerelease": True}
    with tempfile.TemporaryDirectory() as directory:
        request = Path(directory) / "release.json"
        request.write_text(json.dumps(payload), encoding="utf-8")
        created = json.loads(run("gh", "api", f"repos/{repository()}/releases", "--method", "POST",
                                 "--input", str(request)))
    require(created["draft"] and created["tag_name"] == tag, "GitHub created an unexpected release")
    print(f"Created draft {created['id']} for {tag}", flush=True)
    return created["id"]


def verify_published(release, tag, revision, root):
    require(tag_revision(tag) == revision, "Published release tag differs from the candidate")
    require(not release["draft"] and release["published_at"], "Release is not published")
    check_identity(release, tag, revision)
    check_assets(release, root, complete=True)


def publish(version, revision, root, run_id, attempt):
    repo = repository()
    tag = f"v{version}"
    release = release_for(tag)
    current_tag = tag_revision(tag)
    require(current_tag in (None, revision), "Existing tag points to another revision")
    if release is None and current_tag is not None:
        # An earlier attempt reached the tag; its draft may not be listed yet.
        release = listed_release(tag)
    if release is not None:
        release = release_by_id(release["id"])
    published = bool(release and not release["draft"])
    candidate(version, revision, published)
    if published:
        verify_published(release, tag, revision, root)
        print(f"Verified existing pre-release {release['html_url']}")
        return

    # Only an unpublished release is written, so its notes must cite the run and
    # attempt that built the verified files.
    require(manifest_evidence(root) == (str(run_id), str(attempt)),
            "Requested qualification evidence differs from the verified manifest")
    notes = release_notes(tag, revision, run_id, attempt)
    if release is not None:
        check_identity(release, tag, revision, notes)
        check_metadata(release, root)
    if current_tag is None:
        create_tag(tag, revision)
    if release is None:
        release_id = create_draft(tag, revision, notes)
        listed_release(tag, release_id)
        release = release_by_id(release_id)
        check_identity(release, tag, revision, notes)
    release_id = release["id"]

    release = clear_incomplete_uploads(release)
    current = check_assets(release, root, complete=False)
    for name in sorted(RELEASE_FILES - current):
        run("gh", "release", "upload", tag, str(root / name), "--repo", repo)
    release = settle(lambda: release_by_id(release_id),
                     lambda found: {asset["name"] for asset in found["assets"]
                                    if asset["state"] == "uploaded"} == RELEASE_FILES)
    require(release["draft"], "Release state changed during upload")
    listed_release(tag, release_id)
    check_identity(release, tag, revision, notes)
    check_assets(release, root, complete=True)

    candidate(version, revision, published=False)
    require(tag_revision(tag) == revision, "Release tag changed before publishing")
    run("gh", "api", f"repos/{repo}/releases/{release_id}", "--method", "PATCH",
        "-F", "draft=false", "-F", "prerelease=true", "-f", "make_latest=false")
    release = settle(lambda: release_by_id(release_id),
                     lambda found: not found["draft"] and found["published_at"])
    require(not release["draft"] and release["prerelease"] and release["published_at"],
            "Release was not published as a pre-release")
    verify_published(release, tag, revision, root)
    print(f"Verified published pre-release {release['html_url']}")


if __name__ == "__main__":
    version, revision, directory, run_id, attempt = sys.argv[1:]
    publish(version, revision, Path(directory), run_id, attempt)
