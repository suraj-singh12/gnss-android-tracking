# GNSS Android Tracking

[Owner guides](user-docs/README.md) · [Handoff](docs/project-handoff.md) · [Operating procedure](docs/SOP.md) · [Project state](docs/PROJECT_STATE.md)

[![CI](https://github.com/suraj-singh12/gnss-android-tracking/actions/workflows/ci.yml/badge.svg)](https://github.com/suraj-singh12/gnss-android-tracking/actions/workflows/ci.yml)
[![License: GPL-3.0-only](https://img.shields.io/badge/license-GPL--3.0--only-blue.svg)](LICENSE)

Offline-first team tracking for places with no internet and no cellular network.

Android phones measure GNSS positions, store them durably and send them over a local
Wi-Fi network to **GNSS Command**, a portable desktop application on one laptop. Command
stores every observation before acknowledging it, decides which fixes are credible,
builds tracks and travelled distance, raises SOS alerts and shows everything on a local
map with saved terrain. Field operation needs no internet, SIM, cloud service or online
map: the map and terrain for an area are downloaded once, before deployment.

**Current source version:** 2.1.0, open source under GPL-3.0-only.
Published downloads are listed under [Releases](https://github.com/suraj-singh12/gnss-android-tracking/releases).
A source version is not a published or field-qualified release until its matched assets and acceptance evidence are available.

## What's new in 2.1.0

- Faster, more reliable Get a Map: vector-first maps, no total download deadline, resumable transfers and no re-approval when an estimate grows. Enhanced maps gain contours and stronger hillshade; Legacy and Enhanced coverage can be shown on request.
- Android is unchanged apart from the version (2.1.0, versionCode 5).

### Earlier: 2.0.0

- Eight-character secure phone enrollment with recovery of interrupted authorization.
- Authenticated SOS operator acknowledgement on the originating phone, persistent SOS banner, stable Sync now and a readable Command alert cue/history.
- Default Legacy offline maps plus opt-in Enhanced MapLibre cartography, Format 2 packages, terrain and land cover, with immutable recording/playback map references.
- Vector-first map availability, recoverable background acquisition and targeted retries; map pan/zoom and operator-facing precision fixes.
- Additional native-platform, bridge, browser and map reliability tests. See [Changelog](CHANGELOG.md) and the limitations below.

## Demo

[![GNSS Field Tracking demo: mountain search and rescue near Arinsal, Andorra](docs/media/demo-poster.jpg)](docs/media/demo.mp4)

A simulated mountain search-and-rescue near Arinsal, Andorra (3 min; Command and phone
side by side): offline map and terrain, phone setup, four teams on the map, a team
leaving Wi-Fi range, an SOS from the phone acknowledged by the operator, and replay of
the saved operation. It was recorded on Linux with an Android emulator, simulated GNSS
and three simulated phones; it is not physical field evidence.

## Why it matters

Most tracking tools assume a phone signal or an internet connection. Disasters, mountains,
forests, mines and remote sites often have neither. This project keeps a team visible
using only the phones, one laptop and a local Wi-Fi network:

- **Nothing is silently lost.** Each phone saves a fix before sending it, and a fix counts
  as delivered only after Command has stored it and acknowledged it.
- **Old data is never shown as live.** A team that leaves Wi-Fi range keeps its last known
  position, clearly marked as old; gaps are never counted as distance travelled.
- **SOS is separate from receipt.** An emergency stays open on Command until an operator
  acknowledges it.
- **Operations can be replayed.** Saved recordings are immutable and can be played back
  later.

## Use cases

| Use | How it helps |
| --- | --- |
| Disaster response | Coordinate rescue teams after earthquakes, floods or storms when mobile networks are down |
| Search and rescue | See every search team live, receive SOS with location and notice teams that lose contact |
| Remote field operations | Track crews in forestry, mining, utilities, pipelines or border areas without coverage |
| Scientific research | Record survey routes for geology, ecology, glaciology or archaeology and replay them later |
| Training and debriefs | Replay exercises and real operations to review decisions and timing |
| Events and expeditions | Follow marshals, trail runners or expedition teams across large outdoor areas |

## Components

| Directory | Responsibility |
| --- | --- |
| [android/](android/README.md) | Kotlin Android app: GNSS collection, Room durability, tracking service, reliable sender, SOS |
| [command/](command/README.md) | Portable Go Command app: durable receipt/ACK, SQLite history, quality, recording, maps, dashboard |
| [protocol/](protocol/protocol-v1.md) | Versioned Android ↔ Command wire contract and shared fixtures |
| [test-tools/](test-tools/README.md) | Phone simulator, mock receiver, contract tests and browser/bridge integration suites |
| [docs/](docs/architecture.md) | Architecture, design system, UI acceptance and approved designs |

The two applications communicate only through [Protocol v1](protocol/protocol-v1.md).
Android owns measurement, local durability and transmission. Command owns receipt,
interpretation, recording, horizontal travelled distance and presentation.

```text
Android: GNSS → foreground tracking service → Room (stored before send) → single Sender
         → local Wi-Fi → POST :8080/api/v1/messages
Command: validate → SQLite commit (before ACK, deduplicated) → quality policy → tracks,
         recordings, SOS → local dashboard http://127.0.0.1:8081
```

## Download

Each release publishes CI assets built from one commit preserved on its `release/vX.Y.Z` branch:

| Asset | Platform |
| --- | --- |
| `GNSS-Tracker-debug.apk` | Android 8.0 (API 26) or newer, debuggable build signed with the permanent field key (from 1.1.0) |
| `GNSS-Command-macos-arm64` | macOS on Apple silicon, unsigned |
| `GNSS-Command-windows-x64.exe` | Windows x64, unsigned |
| `GNSS-Command-linux-x64` | Linux x64 |
| `manifest.json`, `SHA256SUMS` | Source revision, build details and checksums |

Verify downloads with `sha256sum -c SHA256SUMS` (or `shasum -a 256 -c` on macOS).

## Quick start

1. **Command:** run the binary for your laptop (on macOS/Linux, `chmod +x` it first). Open
   `http://127.0.0.1:8081` in a browser on the laptop. Allow inbound TCP port 8080 in the
   laptop firewall on the trusted field LAN (macOS steps and connection checks:
   "macOS: letting phones reach Command" in [command/README.md](command/README.md)).
2. **Android:** install the APK, then in **Settings** set the party ID/name and the Command
   base URL, e.g. `http://192.168.1.10:8080` (the laptop's LAN address). Grant precise
   location and notifications, then tap **Start Tracking**.
3. Parties appear in Command's Parties panel as observations arrive.

Command flags and storage locations are in the [Command guide](command/README.md).
Legacy maps remain the default; use `-enhanced-map` explicitly to try Enhanced maps.
For remote phone controls, enroll using the eight-character code from Phone controls → Enrollment and approve both ends. See the Android and Command guides.
For a first real phone → Command run, follow [device acceptance](android/DEVICE-ACCEPTANCE.md).

## Build and test from source

Requirements: Go 1.26.12 (see `command/go.mod`), JDK 17, Android SDK platform 35, build-tools 35.0.0 and NDK 28.2.13676358 for Android pairing JNI.

```sh
(cd android && ./gradlew testDebugUnitTest lintDebug assembleDebug --console=plain)
(cd command && go test -race ./... && go vet ./...)
(cd test-tools && go test -race ./... && go vet ./...)
test-tools/integration/run.sh --console=plain   # real Android Room/Sender → Command bridge
```

Browser suites (Playwright) are described in [integration tests](test-tools/integration/README.md).
GitHub Actions qualifies proposed PR integrations and explicitly requested release candidates.
See the Build and release verification section.

## Documentation

- [Architecture](docs/architecture.md): authorities, data flow, recording, quality, SOS, maps
- [Protocol v1](protocol/protocol-v1.md): normative wire contract
- [Android guide](android/README.md) and [Android UI development](android/UI-DEVELOPMENT.md)
- [Command guide](command/README.md)
- [Design system](docs/design-system.md), [UI acceptance](docs/ui-acceptance.md),
  [UI preservation matrix](docs/ui-preservation-matrix.md)
- [Project handoff](docs/project-handoff.md): full state and planning context
- [Changelog](CHANGELOG.md), [security policy](SECURITY.md) and [third-party notices](THIRD_PARTY_NOTICES.md)
- [Agent and contributor rules](AGENTS.md)

The published interfaces follow the approved designs: Command V5.14 (mode picker, Parties,
map, Details, recording/playback rail, centred windows) and Android v3 (Tracking,
Settings, Diagnostics). The [Android review candidate](docs/design-system.md) keeps these destinations and awaits owner acceptance.

## Branches and contributions

Latest remote `dev` → issue-specific `devX` → reviewed PR into `dev` → integrated
qualification → owner-approved `dev`-to-`main` promotion PR → `release/vX.Y.Z` →
exact-revision qualification → immutable `vX.Y.Z` tag → verified GitHub release.

Fetch and verify the latest remote `dev` before creating an issue branch. Feature
PRs target `dev`. Prepare versions and release documentation in `dev` before
promotion. Main represents the approved baseline. Reconcile release-only
corrections into `dev` before further development. See [AGENTS.md](AGENTS.md).

`release-1.0.0` preserves the pre-2.0 snapshot (`3e2d5f6`, Android 1.1.1).
`release-2.0.0` is the compatibility alias for 2.0.0 (2.1.0 uses `release/v2.1.0`). Use `release/vX.Y.Z` for new
releases. `integration/combined-upgrades` is a historical ref.

## Build and release verification

- Require the GitHub Actions `GNSS qualification` check on PRs into `dev` and
  `main`. Use strict branch protection so the check covers the current base.
  Promotion reuses qualification only when the proposed merge tree exactly matches
  a verified dev integration. Otherwise it runs the full suite.
- From the GitHub Actions tab, the owner runs **Publish GNSS pre-release** on
  `main`, entering `X.Y.Z`, `release/vX.Y.Z` and the branch’s full commit SHA.
  The workflow validates the candidate and reuses exact, retained release-branch
  qualification when available. Otherwise it qualifies the candidate itself.
- Release qualification checks Android unit tests, lint, the emulator tour and the
  actual Android-to-Command bridge, plus Command race tests, vet, browser,
  operational and deterministic map regressions. Native smoke and preparation-pack
  compatibility run on Linux x64, Windows x64 and macOS ARM64 using the exact
  Command binaries staged for publication. Live provider results appear separately
  in the workflow summary. The optional preparation pack has its own workflow.
- The publication job verifies the permanent field signing certificate, Android
  version and app ID, source metadata, and the six staged files. It checks draft
  downloads before publication and downloads the published files again. Re-dispatch
  with the same candidate to recover a draft or verify an existing release.
- Recovery after a partial publication (#146): re-run the failed jobs or re-dispatch
  the same candidate. `.github/release/publish.py` reads releases by ID and waits up
  to 75 seconds for GitHub's release listing to catch up, so it never creates a second
  draft for a listing that lags. It resumes the single draft only when tag, target,
  title and notes match the verified manifest's run and attempt. It removes uploads
  that never completed and uploads only missing files. It stops without writing if it
  finds duplicate releases, changed notes, extra files or a completed file whose bytes
  differ. Inspect such a draft before deleting it. Release tags are protected, so a
  tag is never moved or deleted. A published release is only verified.

## Known limitations

2.1.0 follows the software-qualified pre-release process. Physical field acceptance remains open. See the GitHub release for exact-revision qualification evidence. Outstanding checks include:

- Physical macOS and Windows Command use, including the sustained 20+1 phone Windows run ([#23](https://github.com/suraj-singh12/gnss-android-tracking/issues/23))
- Physical Android field acceptance: GNSS accuracy, Doze/OEM behaviour, multi-day offline
  sync, enrollment, alerts and SOS volume key ([#7](https://github.com/suraj-singh12/gnss-android-tracking/issues/7))
- Physical SOS speaker output on the Command laptop
- Live map-provider downloads and exact reported physical extraction failure; the `dem-provider` CI job reports provider refusals and limits as warnings. Enhanced cached-source processing can delay basic fallback, and Enhanced Retry of a partial basic map has not demonstrated completing missing chunks ([#124](https://github.com/suraj-singh12/gnss-android-tracking/issues/124)).
- Enhanced map mode remains opt-in. Alternative prebuilt-vector acquisition is research, not a shipped feature. Track physical acceptance in [#115](https://github.com/suraj-singh12/gnss-android-tracking/issues/115) and [#125](https://github.com/suraj-singh12/gnss-android-tracking/issues/125).
- Command builds are unsigned; there is no installer. Android 1.0.0 used a temporary key, so it must be
  synced and uninstalled once before installing 1.1.0; later versions update in place

Physical-key SOS works only while the Android app is in the foreground; locked-screen
activation is unsupported.

## License

Copyright (C) 2026 suraj-singh12. Licensed under the
[GNU General Public License v3.0 only](LICENSE) (SPDX: `GPL-3.0-only`). You may use, study,
share and modify it; distributed modified versions must also be GPL-3.0-only with source.
Third-party components keep their own licences; see
[third-party notices](THIRD_PARTY_NOTICES.md). Releases v1.0.0 and v1.1.0 were published
under the earlier proprietary licence; v1.1.1 and later are GPL-3.0-only.
