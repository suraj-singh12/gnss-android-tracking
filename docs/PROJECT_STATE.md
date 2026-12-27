# GNSS Android Tracking project state

## Live tracker · 27 December 2026

**Android visual review in progress** · [#150](https://github.com/suraj-singh12/gnss-android-tracking/issues/150) covers [Tracking and SOS](https://github.com/suraj-singh12/gnss-android-tracking/issues/151) and [setup and diagnostics](https://github.com/suraj-singh12/gnss-android-tracking/issues/152). The owner requested one autonomous Android pass on `feature/android-professional-ui` from `dev` `be57d9fb`, with visual approval before merge. This overrides the usual proposal pause and branch naming for this assignment. Preserve #119 and #125 behavior. PR checks use a temporary signer. Keep data-bearing phones on the trusted build.

**Implementation and engineering review** · [PR #149](https://github.com/suraj-singh12/gnss-android-tracking/pull/149) brought `main` into `dev` with tree `577821cea9c892d1d180c283de40f3aea44d5bad`, identical to the [emulator baseline](https://github.com/suraj-singh12/gnss-android-tracking/actions/runs/51629352614). The Android candidate groups position and delivery, puts faults ahead of the tracking control, and simplifies configuration and diagnostics. [Acceptance notes](ui-acceptance.md) cover observed problems, corrections and the six-profile audit (252 captures, zero findings). See [#150](https://github.com/suraj-singh12/gnss-android-tracking/issues/150) and its linked PR for final SHA, qualification outcome and artifact identity. Keep the PR open until the owner accepts that revision visually. Hardware and trusted upgrade acceptance remain separate. No release or deployment is part of this pass.

**PR validation** · [Draft #153](https://github.com/suraj-singh12/gnss-android-tracking/pull/153) at `0452d2c8` passed 341 standalone Android tests and 39 real Android-to-Command tests locally. The local rerun used the first Java compilation tier after a HotSpot C2 crash in a Robolectric SQLite method. Lint had zero errors and 141 warnings (142 on the base). [CI for that source](https://github.com/suraj-singh12/gnss-android-tracking/actions/runs/52061120851) passed Android and emulator checks, then stopped at the Markdown contract. The documentation follow-up uses file links and leaves Android sources unchanged. Require green **GNSS qualification** for the latest proposed merge on #153. The owner retains visual and hardware acceptance.

## Previous checkpoint · 24 December 2026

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
