# Android qualification · PR #153

[Review guide](../README.md) · [Source images](../screenshots/README.md) · [CI run](https://github.com/suraj-singh12/gnss-android-tracking/actions/runs/52064108805) · [PR #153](https://github.com/suraj-singh12/gnss-android-tracking/pull/153)

**GNSS qualification passed on attempt 2.** Both attempts used the same proposed merge. This records software verification. Owner approval, physical acceptance, merge and release remain separate.

## The Night failure and retry

| Attempt | What ran | Preserved records |
|---|---|---|
| [1](https://github.com/suraj-singh12/gnss-android-tracking/actions/runs/52064108805/attempts/1) | The integrated job reported one failing visual test for Night 360 × 800 at 1×. The emulator, native and map jobs passed. | [Failure excerpt](ci/attempt-1-excerpt.txt) · [Jobs and steps](ci/attempt-1.json) |
| [2](https://github.com/suraj-singh12/gnss-android-tracking/actions/runs/52064108805/attempts/2) | Only failed jobs were retried. The Android suite, real Command bridge, remaining checks and aggregate gate passed. Successful jobs from attempt 1 were retained. | [Success excerpt](ci/attempt-2-excerpt.txt) · [Jobs and steps](ci/attempt-2.json) |

The public job log identifies the test and assertion location. The detailed failed assertion and its corresponding CI image were unavailable. The original CI test report ZIP exceeded the workspace transfer limit and the artifact host denied the direct download. The cause remains unresolved. The successful [local repeat](tests/merge-visual.xml) and [Night audit](layout/merge-render/night-360x800-1.0.json) used the same proposed merge. They do not reconstruct the failing screen.

## Results

| Check | Result | Evidence |
|---|---|---|
| Android standalone | 341 passed, 39 bridge cases deferred | [Local test XML](tests/standalone) · [Counts](tests/counts.json) |
| Android to real Command | 39 passed, zero skipped | [Bridge XML](tests/real-command/TEST-org.gnss.tracking.CommandIntegrationTest.xml) · [CI totals](ci/test-counts-and-archives.txt) |
| Android lint | Zero errors. Warnings went from 142 to 141 | [Before](lint/before-lint.xml) · [After](lint/final-lint.xml) · [Comparison](lint/comparison.txt) |
| Native layout and rendering | 252 captures on six profiles. No findings or baseline differences on the proposed merge | [Before](layout/before) · [Merge](layout/merge-render) · [Other runs](layout) |
| Android 14 emulator | 72 UI dumps per tour, 64 usable PNGs per tour. The SOS control measured at least 48dp in all final dumps. | [Bounds summary](visual/emulator-bounds.json) · [Per-frame geometry](emulator) |
| Repository checks | Documentation links corrected before the final run. Test tools and protocol checks passed. | [Local test tools](tests/test-tools.txt) · [Workflow steps](ci/attempt-2.json) |

The XML files come from local runs. The job metadata, filtered console excerpts and manifest come from GitHub Actions. Local paths, hostnames, environment data and raw console streams are excluded. The clean standalone rerun used the first Java compilation tier after a local HotSpot compiler crash. No CI gate was changed. The prior [documentation failure](https://github.com/suraj-singh12/gnss-android-tracking/actions/runs/52061120851) and [cancelled superseded run](https://github.com/suraj-singh12/gnss-android-tracking/actions/runs/52059942981) are distinct from the final run's two attempts.

## Revision map

| Role | Git identity |
|---|---|
| Before | `be57d9fb629afc2aaf479830c3d1ae4cde30cae2` |
| Before emulator · PR #149 | `e81680655f8ac47a7cbef02f88cd9419c2cb7069` |
| Both before trees | `577821cea9c892d1d180c283de40f3aea44d5bad` |
| Local test source | `0452d2c8b312c2c5ce458e4efc7596c24f36ebda` |
| Earlier emulator | `2a1cb5a6253e144043c34988a1dae815ec994c2e` |
| Feature head | `29e0b76209a311d5b15dd057cb813b08dac37052` |
| Proposed merge under test | `bb9813bab84a4024af4bbe368f1b92e68d0eb220` |
| Feature and proposed merge trees | `9d787ea9ad14cd55a06780c4674d9a92fafae20e` |
| Shared Android app tree on the local test, feature and proposed merge revisions | `79240ee3e3c0b63f306a44e411393bd9448a1606` |

[Commits](changes/commits.txt) · [File changes](changes/files.txt) · [Capture keys](visual/capture-index.json) · [Original deliverable checksums](original-SHA256SUMS.txt) · [CI artifact identities and hashes](ci/artifacts.json)

## Signing and retention

| APK | SHA-256 |
|---|---|
| [Locally verified test build](apk/verified.json) | `3de1a2d1e210e4bbe73a89c7aa45796477c3098a8cf7474499d76f71762c1d37` |
| [CI build manifest](ci/manifest-from-redacted-log.json) | `e53df38c2c2240f4ac165defad5d0f2f80a39790e75efe6597537a8416bb1e6c` |

The two builds used different temporary signing certificates. Neither can upgrade the field installation. No private binary destination was authorized in this public repository. This archive contains no APK, signing material or raw device logs. The original deliverable checksums identify the historic handoff. Use the [archive manifest](../../../../../../SHA256SUMS) for the preserved files. The large Actions bundles are indexed by ID and digest, not mirrored here.
