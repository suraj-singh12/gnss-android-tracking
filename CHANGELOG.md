# Changelog

All notable changes to this project are recorded here. Versions follow
[Semantic Versioning](https://semver.org/).

## [Unreleased]

### Release engineering
- Publication recovery (#146): a retry after a partial publication resumes the single matching draft and never duplicates it while GitHub's release listing lags. It refuses changed notes, files or duplicate releases and cites the attempt that built the verified files. The 2.1.0 release and its assets are unchanged.

## [2.1.0] — 2026-12-24 (pre-release)

### Command
- Map acquisition reliability (#124, PR #136): the basic vector route runs beside the regional download, completed chunks are not refetched, cooldown waits follow the provider's real spacing, and approved downloads continue without re-asking when the estimate grows.
- Regional and terrain transfers have no total deadline. A stall watchdog (90 s without data), operator Stop and a 6 h job ceiling bound them. Disk space is rechecked during transfers.
- Enhanced map: contours, stronger multidirectional hillshade, edge feathering, an opt-in "Show downloaded coverage" toggle, and a subtle dashed coverage circle in Legacy. Empty height cells (-32768 m) no longer distort terrain.
- Added a regression test that fails if a total download deadline returns (#138).

### Android
- `versionName` 2.1.0, `versionCode` 5. Application ID and permanent field-key signing policy unchanged. No Android feature changes.

### Qualification and limitations
- Owner physically confirmed Enhanced 1 km and 5 km downloads, Legacy downloads and the final map appearance on the macOS Command. Android phones, Windows Command, live-provider acceptance of the latest changes, Enhanced 20 km (about 1.8 GB), sustained 20+1 fleet runs and field endurance remain open (#7, #23, #115, #124, #125, #137). No field-stable claim is made.

## [2.0.0] — 2026-12-13 (pre-release)

### Android
- Secure eight-character Command enrollment, explicit approval at both ends, and interrupted pairing recovery (#118).
- Authenticated SOS operator notices and event-specific persistent SOS banner; dedicated success feedback and return to Tracking (#87, #91, #125).
- Stable readiness refresh, permanently mounted Sync now, and Command alert cue with durable read/history behavior (#119, #125).
- Android `versionName` 2.0.0, `versionCode` 4; application ID and permanent field-key signing policy unchanged.

### Command
- Optional Enhanced MapLibre rendering, detailed vector cartography, terrain/land-cover products and validated Format 2 packages; Legacy remains the default (#93–#99).
- Enhanced Recording, Playback and Travel Back preserve immutable map revisions and recorded availability. Existing Format 1 maps/recordings remain supported.
- Unified Get a Map, bounded transfer consent, resumable native preparation and source acquisition, explicit progress and failure details (#111, #113, #114, #118).
- Command-owned background acquisition, early usable vector maps, independent basic fallback and targeted layer retries (#124).
- Pan/zoom stability in both modes and readable GNSS measurement formatting (#121, #125).

### Qualification and limitations
- Merged #126 and #127, then promoted `dev` through PR #128. Their separate software/native checks passed; #127's emulator retry passed. The release uses exact-source CI and matched artifacts. The GitHub release links to that qualification evidence.
- Physical handset/LAN, native desktop field use, original native-pack extraction failure, live-provider acquisition and fleet/endurance acceptance remain open (#115, #124, #125, #7, #23). Fixture timings are not live download guarantees. Cached-source processing may delay fallback; partial Enhanced basic-map completion is not established. Alternative vector acquisition is not implemented.
- Use the permanent field signer for eligible in-place Android upgrades; verify signer and back up/drain data before updating. Command binaries are unsigned, and no installer or field-stable claim is made.

## [1.1.1] — 2026-11-24 (pre-release)

### Changed
- Licence: the project is now open source under the GNU General Public License v3.0
  only (`GPL-3.0-only`), replacing the proprietary licence (#81). v1.0.0 and v1.1.0
  keep the licence they shipped with.
- Added `THIRD_PARTY_NOTICES.md` listing bundled dependencies and their licences, all
  GPL-3.0-compatible.
- README: demo video, why it matters and use cases.
- Android `versionName` 1.1.1, `versionCode` 3. No product behaviour change.

## [1.1.0] — 2026-11-24 (pre-release)

[Release assets](https://github.com/suraj-singh12/gnss-android-tracking/releases/tag/v1.1.0)
were built by CI from `release/v1.1.0` at `e9221d6`.

### Android (GNSS Tracker 1.1.0, versionCode 2)
- Tracking home: Needs attention row, Position tiles (Fix, Accuracy, Last fix, Battery)
  and one Delivery card; Sync now only while data waits (#78).
- Settings: grouped rows with values; Tracking policy owns the segmented interval,
  Storage and In effect; Command access Identity, Evidence and Change access groups (#73).
- Advanced logs: grouped selectable rows with Copy per section (#73).
- Settings/Diagnostics margin fixes and shorter text (#78).

### CI
- APKs from `main`, `dev` and `release/**` are signed with a permanent field key, so
  later versions install over 1.1.0 (#75).
- Live map-provider checks (`dem-provider`) warn instead of fail (#73).

### Upgrading
- 1.0.0 used a temporary key: sync each phone, uninstall 1.0.0 once, then install 1.1.0.

### Known limitations
- Native macOS and Windows runtime, physical Android field behaviour and live map
  provider downloads are not yet verified.
- The APK is a debuggable build; Command binaries are unsigned and have no installer.

## [1.0.0] — 2026-11-23 (pre-release)

First release of the offline-first GNSS field-tracking system.
[Release assets](https://github.com/suraj-singh12/gnss-android-tracking/releases/tag/v1.0.0)
were built by CI from `release/v1.0.0` at `f08f8c3`.

### Android (GNSS Tracker 1.0.0)
- Native `LocationManager` GNSS collection in a foreground tracking service.
- Room storage before send, a single reliable sender with idempotent retries and
  Wi-Fi-bound LAN transport.
- Optional adaptive GNSS persistence, SOS with physical-key activation, Command alerts
  and authenticated Command control.
- v3 interface: Tracking, Settings and Diagnostics.

### Command
- Protocol v1 receiver that commits to SQLite before ACK, with duplicate detection.
- Quality policy, chronological tracks and horizontal travelled distance.
- Recording windows with pause, resume, stop, save and discard; saved-recording
  library and read-only playback; Travel Back reconstruction from retained originals.
- SOS receipt with separate operator acknowledgement, phone alerts and phone controls.
- Offline vector maps and terrain with custom-radius acquisition.
- V5.14 workspace: mode picker, Parties, map, Details, recording/playback rail and
  centred windows.

### Known limitations
- Native macOS and Windows runtime, physical Android field behaviour and live map
  provider downloads are not yet verified.
- The APK is debug-signed; Command binaries are unsigned and have no installer.
