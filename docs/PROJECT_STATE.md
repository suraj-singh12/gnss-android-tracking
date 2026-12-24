# GNSS Android Tracking project state

## 24 December 2026 · stable documentation baseline

Reviewed [main at 268160d3](https://github.com/suraj-singh12/gnss-android-tracking/commit/268160d3f9375ed03e694d0eff09c06e02fae6ac) against the committed implementation. [v2.0.0](https://github.com/suraj-singh12/gnss-android-tracking/releases/tag/v2.0.0) is a published **pre-release** at that commit, also preserved on `release/v2.0.0`. Android versionCode is 4. The listing includes the APK, three Command binaries, manifest and checksums. This audit checked the tag and listing only. It adds no download, installation or field evidence. Keep `d78ef85e` as the historical operator-accepted reference.

| At review | Scope |
|---|---|
| Development | [PR #136](https://github.com/suraj-singh12/gnss-android-tracking/pull/136) landed at `1fdf3a3d`. Its map changes were outside the published 2.0.0 tree. |
| Preparation | [PR #139](https://github.com/suraj-singh12/gnss-android-tracking/pull/139) proposed 2.1.0. Check its live result before drawing conclusions about release or acceptance. |
| Field evidence | Keep [physical and endurance checks](https://github.com/suraj-singh12/gnss-android-tracking/issues/7), [Windows fleet](https://github.com/suraj-singh12/gnss-android-tracking/issues/23) and [map reliability](https://github.com/suraj-singh12/gnss-android-tracking/issues/124) separate from software qualification. |
| Next integration | The reviewed dev base was 26 commits ahead of main. Carry the guides into the next separately approved full promotion. Recheck the final diff and publication status first. |

The [security policy](../SECURITY.md) lists 1.1.x support. Confirm coverage with the maintainer before assuming it extends to newer pre-releases.

[Handoff](project-handoff.md) · [Operating procedure](SOP.md) · [Owner guides](../user-docs/README.md)
