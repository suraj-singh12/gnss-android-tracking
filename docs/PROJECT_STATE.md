# GNSS Android Tracking project state

## Evidence checkpoint · 27 December 2026

[Android #150](https://github.com/suraj-singh12/gnss-android-tracking/issues/150) · [Draft PR #153](https://github.com/suraj-singh12/gnss-android-tracking/pull/153) · [Permanent archive](https://github.com/suraj-singh12/gnss-android-tracking/tree/68efc9271d400c80b88cdf9bbb3c40b2789335df/docs/design/evidence/issue-150/bb9813bab84a) · [Qualification record](https://github.com/suraj-singh12/gnss-android-tracking/tree/68efc9271d400c80b88cdf9bbb3c40b2789335df/docs/design/evidence/issue-150/bb9813bab84a/qualification) · [Checksums](https://github.com/suraj-singh12/gnss-android-tracking/blob/68efc9271d400c80b88cdf9bbb3c40b2789335df/SHA256SUMS)

The review compares `be57d9fb` with feature head `29e0b762`. The proposed merge `bb9813ba` has the same tree as the feature head. [CI attempt 2](https://github.com/suraj-singh12/gnss-android-tracking/actions/runs/52064108805/attempts/2) passed after a Night 360 × 800 assertion failed on attempt 1. The underlying cause remains unresolved. The 341 standalone and 39 real Android-to-Command cases passed. Lint reported zero errors and 141 warnings.

The dedicated evidence branch preserves 448 matched comparisons, 35 highlights, original captures, qualification records and both attempts. The protected pairing images, a recording and the failed CI frame were unavailable. No private binary destination was authorized. Only APK identity and hashes are public. The owner must review this exact visual result before integration. No deployment, physical acceptance, merge or publication has occurred for this work.

**Archive verified · 27 December 2026** · A fresh GitHub checkout of `evidence/issue-150-android-professional-ui` at `68efc9271d400c80b88cdf9bbb3c40b2789335df` verified 3,414 manifest entries, 3,019 distinct PNGs and 7,511 local links. All three GitHub ZIPs matched their manifests. The offline browser test resolved requests solely from checkout files and decoded 901 images in the full viewer and 70 in highlights. Both reconstructed standalone HTML files matched the original bytes. [Highlights ZIP](https://github.com/suraj-singh12/gnss-android-tracking/archive/d4240abcf540e73adcd614d1f3dc76577454f487.zip) · [Full viewer ZIP](https://github.com/suraj-singh12/gnss-android-tracking/archive/ea828f9d82764b9af10601347ee2e613a33a1807.zip) · [Complete evidence ZIP](https://github.com/suraj-singh12/gnss-android-tracking/archive/68efc9271d400c80b88cdf9bbb3c40b2789335df.zip)

[Tracker #144](https://github.com/suraj-singh12/gnss-android-tracking/issues/144) carries the permanent retention requirement in [agent instructions](../AGENTS.md) and the [SOP](SOP.md). Keep this documentation change separate from the qualified Android head.

## Live tracker · 24 December 2026

**Published** · [v2.1.0](https://github.com/suraj-singh12/gnss-android-tracking/releases/tag/v2.1.0) is a software-qualified pre-release. [PR #142](https://github.com/suraj-singh12/gnss-android-tracking/pull/142) promoted `bbe541dc` to [691c00ca](https://github.com/suraj-singh12/gnss-android-tracking/commit/691c00ca2e5815d77aa6ab4bf93a94b86bb0746b). Main, the release branch and tag matched at publication. [Qualification attempt 1](https://github.com/suraj-singh12/gnss-android-tracking/actions/runs/51576671415/attempts/1) covers that source. The listing contains the Android APK (code 5), three Command builds, manifest and checksums. This review verified refs and the listing only. Installation and field acceptance remain open.

**Publication retry · on `main`, software-checked only** · Attempt 1 of the publication run failed in the `publish` job after it had created tag `v2.1.0` and a draft. GitHub's release listing did not yet show the new draft, so `publish.py` read it as missing. The owner re-ran the failed job; [attempt 2](https://github.com/suraj-singh12/gnss-android-tracking/actions/runs/51576671415/attempts/2) uploaded, verified and published the six files. [Issue #146](https://github.com/suraj-singh12/gnss-android-tracking/issues/146) records the cause and the fix. The publish step now reads releases by ID and waits up to 75 seconds for the listing. It never duplicates a draft. It resumes a draft only when the draft matches the verified evidence and stops without writing on duplicate releases or changed notes or files. Release notes now cite the attempt that built the verified files. `test_gate.py` simulates each partial state with a lagging listing. A read-only run of the new code against the live v2.1.0 listing downloaded and matched all six files and made no writes. No release was created or changed. The next owner-dispatched publication is the first live use. Until then the fix is software-checked only.

**Integration ledger · 24 December 2026 (completed)**

| Step | Result | Evidence |
|---|---|---|
| Reconcile `main` into `dev` | [PR #145](https://github.com/suraj-singh12/gnss-android-tracking/pull/145) (#144, live tracker) merged at `f1ce9875`. Its head contained `main` `691c00ca`. | [Run 51594756023](https://github.com/suraj-singh12/gnss-android-tracking/actions/runs/51594756023), attempt 6 green. Attempts 1–5 failed only because no hosted macOS arm64 runner was acquired. |
| Publication fix into `dev` | [PR #147](https://github.com/suraj-singh12/gnss-android-tracking/pull/147) (#146) merged at `dbd305dd`. The landed tree `e15118cb` equals the tested merge revision `bf53fa9c`. | [Run 51621062227](https://github.com/suraj-singh12/gnss-android-tracking/actions/runs/51621062227), attempt 1 green. The release gate ran 22 tests. |
| Promote to `main` | [PR #148](https://github.com/suraj-singh12/gnss-android-tracking/pull/148) merged at `16d97677`. | [Run 51629039055](https://github.com/suraj-singh12/gnss-android-tracking/actions/runs/51629039055) reused the PR #147 evidence for the identical tree. |
| Reconcile `main` into `dev` again | The PR carrying this entry. Its head contains `main` `16d97677`. | Its own **GNSS qualification** run. |

`v2.1.0`, `release/v2.1.0` and the tag still point to `691c00ca`. No release, tag or asset changed. The application source on `main` equals v2.1.0; only release tooling and documentation changed. Risk: hosted macOS arm64 capacity can block the required gate for hours. Re-run the failed jobs; do not remove the macOS check.

### Decisions and priorities

- **Settled** · Keep offline recording authoritative, commit before acknowledging and preserve gaps. Transport success cannot establish a credible fix or human SOS response. See [architecture](architecture.md) and the [system map](../user-docs/SYSTEM_MAP.md).
- **Next, release engineering** · Use the next owner-dispatched publication as the first live check of the #146 recovery path. Record its run, attempts and any retry in this tracker.
- **Next, operator** · Follow [device acceptance](../android/DEVICE-ACCEPTANCE.md) with the matched build. Record device, OS, hashes, GNSS accuracy, permissions, background endurance, disconnect and replay, enrollment, alerts and physical SOS input and speaker output. Preserve failures and unresolved observations.
- **Blocked on physical evidence** · Require a sustained Windows 20+1 run with live and SOS responsiveness. Retain the map and provider gaps below, including larger-area planning [#137](https://github.com/suraj-singh12/gnss-android-tracking/issues/137). Owner acceptance is separate. Review [#115](https://github.com/suraj-singh12/gnss-android-tracking/issues/115) and [#125](https://github.com/suraj-singh12/gnss-android-tracking/issues/125) before closing work.

### Work ledger · preparation and prior evidence

Release line 2.1.0 (Android versionCode 5, [issue #138](https://github.com/suraj-singh12/gnss-android-tracking/issues/138)). [PR #139](https://github.com/suraj-singh12/gnss-android-tracking/pull/139) merged into `dev` at `64aaadd0` (CI run 51522983027, attempt 4 green). It sets version 2.1.0 and adds the D4 regression test `map_transfer_deadline_test.go`: no total download deadline, 90 s stall watchdog, 6 h job ceiling. The owner guides ([PR #141](https://github.com/suraj-singh12/gnss-android-tracking/pull/141), issue #140) landed with [PR #143](https://github.com/suraj-singh12/gnss-android-tracking/pull/143), which also updated the preparation record. Read the GitHub release for the final SHAs, assets and checksums.

[v2.0.0](https://github.com/suraj-singh12/gnss-android-tracking/releases/tag/v2.0.0) stays a published **pre-release** at former main `268160d3` (versionCode 4, also on `release/v2.0.0`). Keep `d78ef85e` as the historical operator-accepted reference.

| Scope | State |
|---|---|
| Included in 2.1.0 | [PR #136](https://github.com/suraj-singh12/gnss-android-tracking/pull/136) map acquisition reliability and final map corrections. Android changes only the version. |
| Qualified by software | CI: Android tests, emulator tour, Command race tests, browser and map suites, native smoke on Linux, Windows and macOS runners. |
| Confirmed by the owner | Enhanced 1 km and 5 km downloads, Legacy downloads and final map appearance on macOS Command. |
| Still open | Android phone field acceptance, Windows Command on hardware, live-provider runs of the latest changes, Enhanced 20 km (about 1.8 GB, not run locally), 20+1 fleet endurance. See [#7](https://github.com/suraj-singh12/gnss-android-tracking/issues/7), [#23](https://github.com/suraj-singh12/gnss-android-tracking/issues/23), [#124](https://github.com/suraj-singh12/gnss-android-tracking/issues/124). |

Nothing here is field-stable until the owner accepts it. The [security policy](../SECURITY.md) lists 1.1.x support. Confirm coverage with the maintainer before assuming it extends to newer pre-releases.

[Handoff](project-handoff.md) · [Operating procedure](SOP.md) · [Owner guides](../user-docs/README.md)
