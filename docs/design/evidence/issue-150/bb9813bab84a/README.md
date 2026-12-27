# GNSS Android · Field UI review

[PR #153](https://github.com/suraj-singh12/gnss-android-tracking/pull/153) · [Design #150](https://github.com/suraj-singh12/gnss-android-tracking/issues/150) · [Tracking #151](https://github.com/suraj-singh12/gnss-android-tracking/issues/151) · [Setup #152](https://github.com/suraj-singh12/gnss-android-tracking/issues/152) · [CI run 52064108805](https://github.com/suraj-singh12/gnss-android-tracking/actions/runs/52064108805)

**448 matched pairs · 35 highlights · 3,019 distinct PNGs**
27 December 2026 · Proposed merge `bb9813bab84a` · Software checks passed · Operator review pending

| Tracking before | Tracking after | Settings before | Settings after |
|:--:|:--:|:--:|:--:|
| <a href="screenshots/before/visual-qa/day-360x800-1.0/tracking-active.png"><img src="screenshots/before/visual-qa/day-360x800-1.0/tracking-active.png" width="173" alt="tracking-active original"></a> | <a href="screenshots/merge-render/visual-qa/day-360x800-1.0/tracking-active.png"><img src="screenshots/merge-render/visual-qa/day-360x800-1.0/tracking-active.png" width="173" alt="tracking-active revised"></a> | <a href="screenshots/before/visual-qa/day-360x800-1.0/settings.png"><img src="screenshots/before/visual-qa/day-360x800-1.0/settings.png" width="173" alt="settings original"></a> | <a href="screenshots/merge-render/visual-qa/day-360x800-1.0/settings.png"><img src="screenshots/merge-render/visual-qa/day-360x800-1.0/settings.png" width="173" alt="settings revised"></a> |

The active 360 × 800 example puts **Sync now** within the initial viewport. Compare the age of the fix with GNSS accuracy. A reachable receiver can still have an outstanding observation. For an emergency, follow the separate transitions from local save to Command receipt and operator acknowledgement.

## Choose a view

| Collection | Browse on GitHub | Open after extracting the ZIP |
|---|---|---|
| 35 selected comparisons | [Highlights by workflow](highlights/README.md) | [highlights.html](highlights.html) |
| 448 comparisons | [All workflows](comparison/README.md) | [comparison.html](comparison.html) |
| Native and emulator PNGs | [Original screenshots](screenshots/README.md) | [Source inventory](screenshots/inventory.tsv) |
| Software verification | [Qualification record](qualification/README.md) | [Build identity](qualification/apk/verified.json) |

[Download highlights ZIP](https://github.com/suraj-singh12/gnss-android-tracking/archive/d4240abcf540e73adcd614d1f3dc76577454f487.zip) · [Download full gallery ZIP](https://github.com/suraj-singh12/gnss-android-tracking/archive/ea828f9d82764b9af10601347ee2e613a33a1807.zip)

Extract the complete ZIP before opening an HTML file. Leave the screenshots beside the gallery. Both the original pixels and the comparison controls work offline. Select either image to enlarge it. Use the profile and screen menus or the arrow keys. GitHub displays HTML as source.

For the original standalone HTML, run `python3 rebuild.py` in this directory with Python 3.9 or later. It uses the same PNGs, verifies the original SHA-256 and writes a portable file for each included gallery. No server or package installation is required. The catalog stores repeated images once.

## How to read the evidence

- **Before** uses [dev be57d9fb](https://github.com/suraj-singh12/gnss-android-tracking/commit/be57d9fb629afc2aaf479830c3d1ae4cde30cae2). The [earlier emulator tour](https://github.com/suraj-singh12/gnss-android-tracking/actions/runs/51629352614) used `e81680655f8ac47a7cbef02f88cd9419c2cb7069` with an identical Git tree.
- **After** uses [PR head 29e0b762](https://github.com/suraj-singh12/gnss-android-tracking/commit/29e0b76209a311d5b15dd057cb813b08dac37052) and [proposed merge bb9813ba](https://github.com/suraj-singh12/gnss-android-tracking/commit/bb9813bab84a4024af4bbe368f1b92e68d0eb220) with identical trees. Supplemental tests used [0452d2c8](https://github.com/suraj-singh12/gnss-android-tracking/commit/0452d2c8b312c2c5ce458e4efc7596c24f36ebda), before a documentation correction. All three have identical Android application and test trees.
- The Android 14 emulator ran Day and Night tours at normal and 150% text. Android API 35 native View tests use synthetic records. Protected pairing screens use those fixtures. No handset, satellite reception, outdoor visibility, battery endurance or upgrade acceptance is inferred.
- The full set includes five original scroll-end views with no separate revised end view because the shorter pages fit. Highlights are a subset. Time, synthetic identities and available storage may differ between executions.

[Check file integrity](../../../../../SHA256SUMS) from the extracted root with `sha256sum -c SHA256SUMS`. The original test APK was kept out of public Git. This public archive contains no installers or raw logs.
