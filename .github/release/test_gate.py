"""Fast release-gate regression tests. No build, secrets or GitHub writes."""
import copy
import hashlib
import json
import os
from pathlib import Path
import subprocess
import tempfile
import unittest
from unittest.mock import patch
import zipfile

from evidence import check_run, eligible_jobs, require_jobs, source_tree_matches
import publish
from publish import clear_incomplete_uploads
from verify import APK, FIELD_SIGNER, RELEASE_FILES, android_metadata, check_version, verify_manifest

REVISION = "a" * 40
OTHER_REVISION = "b" * 40


class ReleaseGateTest(unittest.TestCase):
    def test_reject_wrong_version_and_nonincreasing_code(self):
        metadata = {"android_version": "2.0.0", "android_version_code": 4}
        check_version(metadata, "2.0.0", 4, 3)
        for version, code, previous in (("2.0.1", 4, 3), ("2.0.0", 5, 3), ("2.0.0", 4, 4)):
            with self.subTest(version=version, code=code, previous=previous):
                with self.assertRaises(ValueError):
                    check_version(metadata, version, code, previous)

    def test_reject_wrong_source_or_checksum(self):
        actual = {"source_revision": REVISION, "assets": {APK: {"bytes": 3, "sha256": "a" * 64}}}
        sums = f"{'a' * 64}  {APK}\n"
        verify_manifest(actual, actual, sums, sums, False)
        with self.assertRaisesRegex(ValueError, "source_revision"):
            verify_manifest({**actual, "source_revision": OTHER_REVISION}, actual, sums, sums, False)
        with self.assertRaisesRegex(ValueError, "SHA256SUMS"):
            verify_manifest(actual, actual, sums.replace("a", "b", 64), sums, False)
        changed_size = {**actual, "assets": {APK: {"bytes": 5, "sha256": "a" * 64}}}
        with self.assertRaisesRegex(ValueError, "assets"):
            verify_manifest(changed_size, actual, sums, sums, False)

    def test_reject_invalid_signer_and_source_in_apk(self):
        badging = ("package: name='org.gnss.tracking' versionName='1.1.1' versionCode='3'\n"
                   "sdkVersion:'26'\ntargetSdkVersion:'35'\napplication-debuggable")
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / APK
            with zipfile.ZipFile(path, "w") as zipped:
                zipped.writestr("classes.dex", REVISION)
            signature = "Signer #1 certificate SHA-256 digest: "
            with patch("verify.run", side_effect=[badging, signature + "0" * 64]):
                with self.assertRaisesRegex(ValueError, "Unexpected APK signing certificate"):
                    android_metadata(path, REVISION, Path(directory), True, True)
            with patch("verify.run", side_effect=[badging, signature + FIELD_SIGNER, ""]):
                self.assertEqual(android_metadata(path, REVISION, Path(directory), True, True)
                                 ["android_signer_sha256"], FIELD_SIGNER)
            with patch("verify.run", side_effect=[badging, signature + FIELD_SIGNER, ""]):
                with self.assertRaisesRegex(ValueError, "APK does not contain"):
                    android_metadata(path, OTHER_REVISION, Path(directory), True, True)

    def test_failed_cancelled_skipped_and_missing_checks_cannot_qualify(self):
        names = ("integrated", "macOS ARM64 native runner")
        jobs = [{"name": name, "status": "completed", "conclusion": "success", "html_url": name}
                for name in names]
        require_jobs(jobs, names)
        for result in ("failure", "cancelled", "skipped", None):
            with self.subTest(result=result):
                with self.assertRaisesRegex(ValueError, "Mandatory qualification did not pass"):
                    require_jobs([jobs[0], {**jobs[1], "conclusion": result}], names)
        with self.assertRaisesRegex(ValueError, "Missing mandatory"):
            require_jobs(jobs[:1], names)

    def test_disqualified_run_can_fall_back_to_fresh_qualification(self):
        with patch("evidence.api", return_value={"jobs": []}):
            self.assertFalse(eligible_jobs(1, 1, ("integrated",)))
        with patch("evidence.api", side_effect=OSError("GitHub API unavailable")):
            with self.assertRaisesRegex(OSError, "GitHub API unavailable"):
                eligible_jobs(1, 1, ("integrated",))

    def test_release_evidence_requires_successful_field_signing(self):
        step = {"name": "Sign the release APK with the permanent field key", "conclusion": "success"}
        job = {"name": "integrated", "status": "completed", "conclusion": "success",
               "html_url": "integrated", "steps": [step]}
        require_jobs([job], ("integrated",), "integrated")
        with self.assertRaisesRegex(ValueError, "permanent APK signing step"):
            require_jobs([{**job, "steps": [{**step, "conclusion": "skipped"}]}],
                         ("integrated",), "integrated")

    def test_promotion_reuse_requires_matching_tree_and_parents(self):
        tested = {"tree": {"sha": REVISION}, "parents": [{"sha": REVISION}, {"sha": OTHER_REVISION}]}
        self.assertTrue(source_tree_matches(tested, [REVISION, OTHER_REVISION], REVISION))
        self.assertFalse(source_tree_matches(tested, [REVISION, OTHER_REVISION], OTHER_REVISION))
        self.assertFalse(source_tree_matches(tested, [OTHER_REVISION, REVISION], REVISION))

    def test_only_incomplete_draft_uploads_can_be_removed(self):
        starter = {"id": 1, "name": APK, "state": "starter", "size": 0}
        complete = {"id": 2, "name": "manifest.json", "state": "uploaded", "size": 2}
        draft = {"id": 7, "draft": True, "tag_name": "v2.0.0", "assets": [starter, complete]}
        recovered = {**draft, "assets": [complete]}
        with patch.dict(os.environ, {"GITHUB_REPOSITORY": "owner/repo"}):
            with patch("publish.release_by_id", side_effect=[draft, recovered]), \
                    patch("publish.run") as send:
                self.assertEqual(clear_incomplete_uploads(draft), recovered)
                send.assert_called_once_with("gh", "api", "repos/owner/repo/releases/assets/1",
                                             "--method", "DELETE")
            with patch("publish.run") as send:
                with self.assertRaisesRegex(ValueError, "Only a draft"):
                    clear_incomplete_uploads({**draft, "draft": False})
                send.assert_not_called()

    def test_wrong_run_revision_cannot_qualify(self):
        repo = "owner/repo"
        branch = "release/v2.0.0"
        run = {"head_sha": REVISION, "head_branch": branch, "event": "workflow_dispatch",
               "path": ".github/workflows/ci.yml", "head_repository": {"full_name": repo},
               "status": "completed", "conclusion": "success"}
        with patch.dict(os.environ, {"GITHUB_REPOSITORY": repo}):
            check_run(run, REVISION, branch, "workflow_dispatch")
            with self.assertRaisesRegex(ValueError, "Qualification source"):
                check_run(run, OTHER_REVISION, branch, "workflow_dispatch")


TAG = "v2.1.0"
RUN_ID = "77"


def fake_notes(tag, revision, run_id, attempt):
    return f"**Software-qualified pre-release.** Source `{revision}` on `release/{tag}`. run {run_id}/{attempt}\n"


class FakeGitHub:
    """In-memory releases API whose listing, like GitHub's, can lag behind writes."""

    def __init__(self, root, tag_sha=None, list_lag=0, publish_lag=0):
        self.root = root
        self.tag_sha = tag_sha
        self.list_lag = list_lag
        self.publish_lag = publish_lag
        self.stale_reads = 0
        self.store = {}
        self.hidden = {}
        self.blobs = {}
        self.writes = []
        self.downloads = []
        self.sleeps = []
        self.fail_upload_after = None
        self.ids = iter(range(500, 10000))

    def add_release(self, draft=True, hidden=0, **fields):
        release_id = next(self.ids)
        self.store[release_id] = {
            "id": release_id, "tag_name": TAG, "draft": draft, "prerelease": True,
            "name": f"{TAG} (pre-release)", "body": fake_notes(TAG, REVISION, RUN_ID, "1"),
            "target_commitish": REVISION, "published_at": None if draft else "2026-12-24T12:38:20Z",
            "html_url": f"https://github.com/owner/repo/releases/tag/{TAG}", "assets": [], **fields}
        self.hidden[release_id] = hidden
        return self.store[release_id]

    def add_asset(self, release, name, data=None, state="uploaded"):
        data = (self.root / name).read_bytes() if data is None else data
        asset = {"id": next(self.ids), "name": name, "state": state, "size": len(data),
                 "digest": f"sha256:{hashlib.sha256(data).hexdigest()}",
                 "browser_download_url": f"https://example.invalid/{name}"}
        self.blobs[asset["id"]] = data
        release["assets"].append(asset)
        return asset

    def view(self, release):
        return copy.deepcopy(release)

    def releases(self):
        listed = []
        for release_id, release in self.store.items():
            if self.hidden[release_id] > 0:
                self.hidden[release_id] -= 1
            else:
                listed.append(self.view(release))
        return listed

    def api(self, path, paginate=False):
        if path.startswith("releases/"):
            release = self.view(self.store[int(path.removeprefix("releases/"))])
            if self.stale_reads > 0:
                self.stale_reads -= 1
                release.update(draft=True, published_at=None)
            return release
        if path == f"git/matching-refs/tags/{TAG}":
            return ([{"ref": f"refs/tags/{TAG}", "object": {"type": "commit", "sha": self.tag_sha}}]
                    if self.tag_sha else [])
        raise AssertionError(f"Unexpected API read {path}")

    def run(self, *args):
        if args[:3] == ("gh", "release", "upload"):
            return self.upload(args[3], Path(args[4]))
        self.require_gh_api(args)
        endpoint, method = args[2], args[args.index("--method") + 1]
        fields = dict(value.split("=", 1) for flag, value in zip(args, args[1:]) if flag in ("-f", "-F"))
        if endpoint.endswith("/git/refs") and method == "POST":
            self.writes.append("tag")
            self.tag_sha = fields["sha"]
            return json.dumps({"ref": fields["ref"], "object": {"type": "commit", "sha": self.tag_sha}})
        if endpoint.endswith("/releases") and method == "POST":
            payload = json.loads(Path(args[args.index("--input") + 1]).read_text(encoding="utf-8"))
            self.writes.append("create")
            release = self.add_release(hidden=self.list_lag, name=payload["name"], body=payload["body"],
                                       target_commitish=payload["target_commitish"],
                                       draft=payload["draft"], prerelease=payload["prerelease"])
            return json.dumps(self.view(release))
        if "/releases/assets/" in endpoint and method == "DELETE":
            asset_id = int(endpoint.rsplit("/", 1)[1])
            for release in self.store.values():
                for asset in release["assets"]:
                    if asset["id"] == asset_id:
                        self.writes.append(("delete", asset["name"]))
                        release["assets"].remove(asset)
                        return ""
            raise AssertionError("Deleted a missing asset")
        if method == "PATCH":
            release = self.store[int(endpoint.rsplit("/", 1)[1])]
            self.writes.append("publish")
            release.update(draft=fields["draft"] != "false", prerelease=fields["prerelease"] == "true",
                           published_at="2026-12-24T12:38:20Z")
            self.stale_reads = self.publish_lag
            return json.dumps(self.view(release))
        raise AssertionError(f"Unexpected command {args}")

    @staticmethod
    def require_gh_api(args):
        if args[:2] != ("gh", "api"):
            raise AssertionError(f"Unexpected command {args}")

    def upload(self, tag, path):
        drafts = [release for release in self.store.values() if release["tag_name"] == tag and release["draft"]]
        if len(drafts) != 1:
            raise AssertionError("gh would upload to an ambiguous or missing draft")
        if self.fail_upload_after is not None:
            if self.fail_upload_after == 0:
                self.writes.append(("partial", path.name))
                self.add_asset(drafts[0], path.name, b"", state="starter")
                raise subprocess.CalledProcessError(1, "gh release upload")
            self.fail_upload_after -= 1
        self.writes.append(("upload", path.name))
        self.add_asset(drafts[0], path.name)
        return ""

    def download(self, release, asset, target):
        self.downloads.append(asset["name"])
        target.write_bytes(self.blobs[asset["id"]])

    def publish(self, attempt="1"):
        with patch.dict(os.environ, {"GITHUB_REPOSITORY": "owner/repo",
                                     "GITHUB_SERVER_URL": "https://github.com"}), \
                patch("publish.api", self.api), patch("publish.releases", self.releases), \
                patch("publish.run", self.run), patch("publish.download_asset", self.download), \
                patch("publish.candidate", return_value=(5, 4)), \
                patch("publish.release_notes", fake_notes), patch("publish.sleep", self.sleeps.append):
            publish.publish("2.1.0", REVISION, self.root, RUN_ID, attempt)

    def written(self, kind):
        return sorted(write[1] for write in self.writes if isinstance(write, tuple) and write[0] == kind)

    def only_release(self):
        [release] = self.store.values()
        return release


class PublicationRecoveryTest(unittest.TestCase):
    """Re-running publication after each kind of partial or altered state (#146)."""

    def setUp(self):
        directory = tempfile.TemporaryDirectory()
        self.addCleanup(directory.cleanup)
        self.root = Path(directory.name)
        for name in sorted(RELEASE_FILES):
            (self.root / name).write_bytes(f"verified {name}\n".encode())
        (self.root / "manifest.json").write_text(json.dumps({"build": {
            "workflow_run": f"https://github.com/owner/repo/actions/runs/{RUN_ID}", "attempt": 1}}))

    def assertPublished(self, github, release_id=None):
        release = github.only_release()
        if release_id is not None:
            self.assertEqual(release["id"], release_id)
        self.assertFalse(release["draft"])
        self.assertTrue(release["prerelease"])
        self.assertEqual(github.tag_sha, REVISION)
        self.assertEqual(sorted(asset["name"] for asset in release["assets"]), sorted(RELEASE_FILES))
        self.assertTrue(all(asset["state"] == "uploaded" for asset in release["assets"]))
        self.assertEqual(github.writes.count("publish"), 1)

    def test_new_draft_missing_from_lagging_listing_is_published_once(self):
        # Run 51576671415 attempt 1: the listing omitted the draft just created.
        github = FakeGitHub(self.root, list_lag=2)
        github.publish()
        self.assertPublished(github)
        self.assertEqual(github.writes.count("create"), 1)
        self.assertEqual(github.writes.count("tag"), 1)
        self.assertTrue(github.sleeps)
        self.assertEqual(github.only_release()["body"], fake_notes(TAG, REVISION, RUN_ID, "1"))

    def test_retry_waits_for_a_lagging_draft_instead_of_creating_another(self):
        github = FakeGitHub(self.root, tag_sha=REVISION)
        draft = github.add_release(hidden=3)
        github.publish()
        self.assertPublished(github, draft["id"])
        self.assertNotIn("create", github.writes)
        self.assertNotIn("tag", github.writes)

    def test_retry_resumes_partial_uploads_and_keeps_verified_files(self):
        github = FakeGitHub(self.root, tag_sha=REVISION)
        draft = github.add_release()
        github.add_asset(draft, APK)
        github.add_asset(draft, "manifest.json")
        github.add_asset(draft, "SHA256SUMS", b"", state="starter")
        github.add_asset(draft, "GNSS-Command-linux-x64", b"partial", state="open")
        github.publish()
        self.assertPublished(github, draft["id"])
        self.assertEqual(github.written("delete"), ["GNSS-Command-linux-x64", "SHA256SUMS"])
        self.assertEqual(github.written("upload"), sorted(RELEASE_FILES - {APK, "manifest.json"}))

    def test_interrupted_upload_is_idempotent_across_reruns(self):
        github = FakeGitHub(self.root)
        github.fail_upload_after = 2
        with self.assertRaises(subprocess.CalledProcessError):
            github.publish()
        release_id = github.only_release()["id"]
        self.assertTrue(github.only_release()["draft"])
        github.fail_upload_after = None
        github.publish()
        self.assertPublished(github, release_id)
        writes = list(github.writes)
        github.downloads.clear()
        github.publish()
        self.assertEqual(github.writes, writes, "A third run must only verify")
        self.assertEqual(sorted(github.downloads), sorted(RELEASE_FILES))
        self.assertEqual(github.writes.count("create"), 1)

    def test_retry_after_unlisted_draft_does_not_duplicate_it(self):
        github = FakeGitHub(self.root, list_lag=100)
        with self.assertRaisesRegex(ValueError, "has not listed the new draft"):
            github.publish()
        release_id = github.only_release()["id"]
        github.hidden[release_id] = 0
        github.publish()
        self.assertPublished(github, release_id)
        self.assertEqual(github.writes.count("create"), 1)

    def test_publication_seen_late_is_not_reported_as_failure(self):
        github = FakeGitHub(self.root, publish_lag=2)
        github.publish()
        self.assertPublished(github)

    def test_duplicate_releases_for_the_tag_fail_closed(self):
        github = FakeGitHub(self.root, tag_sha=REVISION)
        github.add_release()
        github.add_release()
        with self.assertRaisesRegex(ValueError, "Multiple releases"):
            github.publish()
        self.assertEqual(github.writes, [])

    def test_modified_draft_is_refused_before_any_write(self):
        cases = {
            "notes": ({"body": "edited"}, None, "notes differ"),
            "title": ({"name": "v2.1.0"}, None, "title differs"),
            "target": ({"target_commitish": OTHER_REVISION}, None, "another source"),
            "not prerelease": ({"prerelease": False}, None, "not the v2.1.0 pre-release"),
            "changed file": ({}, (APK, b"rebuilt"), "metadata differs"),
            "extra file": ({}, ("notes.txt", b"x"), "Unexpected or duplicate"),
            "duplicate file": ({}, ("manifest.json", None), "Unexpected or duplicate"),
        }
        for label, (fields, asset, message) in cases.items():
            with self.subTest(label):
                github = FakeGitHub(self.root, tag_sha=REVISION)
                draft = github.add_release(**fields)
                github.add_asset(draft, "SHA256SUMS", b"", state="starter")
                if asset:
                    if asset[0] == "manifest.json":
                        github.add_asset(draft, "manifest.json")
                    github.add_asset(draft, *asset)
                with self.assertRaisesRegex(ValueError, message):
                    github.publish()
                self.assertEqual(github.writes, [])

    def test_draft_asset_served_with_other_bytes_is_never_published(self):
        github = FakeGitHub(self.root, tag_sha=REVISION)
        draft = github.add_release()
        asset = github.add_asset(draft, APK)
        github.blobs[asset["id"]] = b"tampered"
        with self.assertRaisesRegex(ValueError, "Downloaded release asset differs"):
            github.publish()
        self.assertEqual(github.writes, [])

    def test_tag_on_another_revision_is_refused(self):
        github = FakeGitHub(self.root, tag_sha=OTHER_REVISION)
        with self.assertRaisesRegex(ValueError, "another revision"):
            github.publish()
        self.assertEqual(github.writes, [])

    def test_notes_cite_the_attempt_that_built_the_verified_files(self):
        github = FakeGitHub(self.root)
        with self.assertRaisesRegex(ValueError, "differs from the verified manifest"):
            github.publish(attempt="2")
        self.assertEqual(github.writes, [])

    def published(self):
        github = FakeGitHub(self.root, tag_sha=REVISION)
        release = github.add_release(draft=False)
        for name in sorted(RELEASE_FILES):
            github.add_asset(release, name)
        return github, release

    def test_published_release_redispatch_only_verifies_every_download(self):
        github, release = self.published()
        github.publish(attempt="9")  # Evidence inputs are irrelevant once published.
        self.assertEqual(github.writes, [])
        self.assertEqual(sorted(github.downloads), sorted(RELEASE_FILES))
        self.assertFalse(github.only_release()["draft"])

    def test_modified_published_release_is_reported_not_repaired(self):
        cases = {
            "extra file": lambda github, release: github.add_asset(release, "notes.txt", b"x"),
            "changed file": lambda github, release: release["assets"][0].update(
                digest="sha256:" + "0" * 64),
            "served bytes": lambda github, release: github.blobs.update(
                {release["assets"][0]["id"]: b"tampered"}),
            "missing file": lambda github, release: release["assets"].pop(),
            "notes": lambda github, release: release.update(body="Edited without the source"),
            "title": lambda github, release: release.update(name="v2.1.0"),
            "latest release": lambda github, release: release.update(prerelease=False),
            "tag": lambda github, release: setattr(github, "tag_sha", None),
        }
        for label, change in cases.items():
            with self.subTest(label):
                github, release = self.published()
                change(github, release)
                with self.assertRaises(ValueError):
                    github.publish()
                self.assertEqual(github.writes, [])


if __name__ == "__main__":
    unittest.main()
