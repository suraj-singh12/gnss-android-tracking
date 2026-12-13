"""Fast release-gate regression tests. No build, secrets or GitHub writes."""
import os
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch
import zipfile

from evidence import check_run, eligible_jobs, require_jobs, source_tree_matches
from publish import clear_empty_uploads
from verify import APK, FIELD_SIGNER, android_metadata, check_version, verify_manifest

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

    def test_only_empty_draft_upload_placeholders_can_be_removed(self):
        starter = {"id": 1, "name": APK, "state": "starter", "size": 0}
        complete = {"id": 2, "name": "manifest.json", "state": "uploaded", "size": 2}
        draft = {"id": 1, "draft": True, "tag_name": "v2.0.0", "assets": [starter, complete]}
        recovered = {**draft, "assets": [complete]}
        with patch.dict(os.environ, {"GITHUB_REPOSITORY": "owner/repo"}):
            with patch("publish.release_for", side_effect=[draft, recovered]), patch("publish.run") as send:
                self.assertEqual(clear_empty_uploads(draft), recovered)
                send.assert_called_once_with("gh", "api", "repos/owner/repo/releases/assets/1",
                                             "--method", "DELETE")
            with patch("publish.run") as send:
                with self.assertRaisesRegex(ValueError, "Only a draft"):
                    clear_empty_uploads({**draft, "draft": False})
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


if __name__ == "__main__":
    unittest.main()
