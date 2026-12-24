# GNSS Android Tracking project state

## 24 December 2026 · v2.1.0 release preparation

Release line 2.1.0 (Android versionCode 5, [issue #138](https://github.com/suraj-singh12/gnss-android-tracking/issues/138)). [PR #139](https://github.com/suraj-singh12/gnss-android-tracking/pull/139) merged into `dev` at `64aaadd0` (CI run 51522983027, attempt 4 green). It sets version 2.1.0 and adds the D4 regression test `map_transfer_deadline_test.go`: no total download deadline, 90 s stall watchdog, 6 h job ceiling. The owner guides ([PR #141](https://github.com/suraj-singh12/gnss-android-tracking/pull/141), issue #140) are carried into the same promotion unchanged. Promotion and publication follow the release cycle. Read the GitHub release for the final SHAs, assets and checksums.

[v2.0.0](https://github.com/suraj-singh12/gnss-android-tracking/releases/tag/v2.0.0) stays a published **pre-release** at `main` `268160d3` (versionCode 4, also on `release/v2.0.0`). Keep `d78ef85e` as the historical operator-accepted reference.

| Scope | State |
|---|---|
| Included in 2.1.0 | [PR #136](https://github.com/suraj-singh12/gnss-android-tracking/pull/136) map acquisition reliability and final map corrections. Android changes only the version. |
| Qualified by software | CI: Android tests, emulator tour, Command race tests, browser and map suites, native smoke on Linux, Windows and macOS runners. |
| Confirmed by the owner | Enhanced 1 km and 5 km downloads, Legacy downloads and final map appearance on macOS Command. |
| Still open | Android phone field acceptance, Windows Command on hardware, live-provider runs of the latest changes, Enhanced 20 km (about 1.8 GB, not run locally), 20+1 fleet endurance. See [#7](https://github.com/suraj-singh12/gnss-android-tracking/issues/7), [#23](https://github.com/suraj-singh12/gnss-android-tracking/issues/23), [#124](https://github.com/suraj-singh12/gnss-android-tracking/issues/124). |

Nothing here is field-stable until the owner accepts it. The [security policy](../SECURITY.md) lists 1.1.x support. Confirm coverage with the maintainer before assuming it extends to newer pre-releases.

[Handoff](project-handoff.md) · [Operating procedure](SOP.md) · [Owner guides](../user-docs/README.md)
