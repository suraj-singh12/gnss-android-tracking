"""Attach verified assets to a draft, verify downloads, then publish once."""
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import urllib.request

from evidence import api, candidate, releases
from verify import RELEASE_FILES, file_info, require, run


def release_for(tag):
    matches = [release for release in releases() if release["tag_name"] == tag]
    require(len(matches) <= 1, "Multiple releases use the requested tag")
    return matches[0] if matches else None


def clear_empty_uploads(release):
    """GitHub can leave an empty starter after a failed upload to a draft."""
    require(release["draft"], "Only a draft can recover an incomplete upload")
    for asset in release["assets"]:
        if asset["name"] in RELEASE_FILES and asset["state"] == "starter" and asset["size"] == 0:
            latest = release_for(release["tag_name"])
            require(latest and latest["id"] == release["id"] and latest["draft"],
                    "Release changed during upload recovery")
            current = next((item for item in latest["assets"] if item["id"] == asset["id"]), None)
            require(current == asset, f"Asset changed during upload recovery: {asset['name']}")
            run("gh", "api",
                f"repos/{os.environ['GITHUB_REPOSITORY']}/releases/assets/{asset['id']}",
                "--method", "DELETE")
            print(f"Removed empty draft upload placeholder: {asset['name']}")
    return release_for(release["tag_name"])


def check_assets(release, root, complete):
    assets = {asset["name"]: asset for asset in release["assets"]}
    require(len(assets) == len(release["assets"]) and assets.keys() <= RELEASE_FILES,
            "Unexpected or duplicate release assets")
    if complete:
        require(assets.keys() == RELEASE_FILES, "Release does not contain all six assets")
    for name, asset in sorted(assets.items()):
        require(asset["state"] == "uploaded", f"Release upload is incomplete: {name}")
        expected = file_info(root / name)
        require(asset["size"] == expected["bytes"] and asset["digest"] == f"sha256:{expected['sha256']}",
                f"GitHub asset metadata differs: {name}")
        with tempfile.TemporaryDirectory() as directory:
            target = Path(directory) / name
            if release["draft"]:
                subprocess.run(["gh", "release", "download", release["tag_name"], "--pattern", name,
                                "--dir", directory, "--repo", os.environ["GITHUB_REPOSITORY"]], check=True)
            else:
                with urllib.request.urlopen(asset["browser_download_url"], timeout=90) as source:
                    target.write_bytes(source.read(expected["bytes"] + 1))
            require(file_info(target) == expected, f"Downloaded release asset differs: {name}")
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


def publish(version, revision, root, run_id, attempt):
    repo = os.environ["GITHUB_REPOSITORY"]
    tag = f"v{version}"
    release = release_for(tag)
    candidate(version, revision, bool(release and not release["draft"]))
    current_tag = tag_revision(tag)
    require(current_tag in (None, revision), "Existing tag points to another revision")
    if release and not release["draft"]:
        require(current_tag == revision and release["prerelease"], "Published release differs")
        check_assets(release, root, complete=True)
        print(f"Verified existing pre-release {release['html_url']}")
        return
    if release:
        require(release["target_commitish"] in (revision, f"release/{tag}"),
                "Existing draft targets another source")
    if current_tag is None:
        run("gh", "api", f"repos/{repo}/git/refs", "--method", "POST",
            "-f", f"ref=refs/tags/{tag}", "-f", f"sha={revision}")
    if release is None:
        with tempfile.TemporaryDirectory() as directory:
            notes = Path(directory) / "notes.md"
            notes.write_text(release_notes(tag, revision, run_id, attempt), encoding="utf-8")
            run("gh", "release", "create", tag, "--verify-tag", "--draft", "--prerelease",
                "--title", f"{tag} (pre-release)", "--target", revision,
                "--notes-file", notes, "--repo", repo)
        release = release_for(tag)
    release = clear_empty_uploads(release)
    current = check_assets(release, root, complete=False)
    for name in sorted(RELEASE_FILES - current):
        run("gh", "release", "upload", tag, root / name, "--repo", repo)
    release = release_for(tag)
    require(release["draft"], "Release state changed during upload")
    check_assets(release, root, complete=True)
    candidate(version, revision, published=False)
    require(tag_revision(tag) == revision, "Release tag changed before publishing")
    run("gh", "release", "edit", tag, "--draft=false", "--prerelease", "--latest=false", "--repo", repo)
    release = release_for(tag)
    require(not release["draft"] and release["prerelease"] and release["published_at"],
            "Release was not published as a pre-release")
    check_assets(release, root, complete=True)
    print(f"Verified published pre-release {release['html_url']}")


if __name__ == "__main__":
    version, revision, directory, run_id, attempt = sys.argv[1:]
    publish(version, revision, Path(directory), run_id, attempt)
