# Issue #111 consolidated acceptance report

- **PR:** #112 (`devX/issue-111-map-isolation` → `dev`), not merged.
- **Head:** `14c32bc643c9df91b76c9abe577a67c2171fd8cf`. **Parent:** `dev` `8717e238eb636cbe93e69a98f785dec2030efe62` (unchanged).
- **Legacy reference:** v1.1.1 `3e2d5f6`.
- **Approved design:** `../PROPOSAL.md` and its addendum (operator approval and final decisions, 9 Dec 2026).
- **CI on the head:** [CI 48236586557](https://github.com/suraj-singh12/gnss-android-tracking/actions/runs/48236586557) and [Native Command acceptance 48236586453](https://github.com/suraj-singh12/gnss-android-tracking/actions/runs/48236586453), all jobs green.

## Evidence

The real-provider runs used a real Command binary and real Chromium against live
providers: Nominatim, OSM Standard tiles, Overpass, Geofabrik, Skadi, ESA WorldCover
and the official preparation-pack release.

- The area is Connaught Place, New Delhi: 1 km, then a 2 km map around the same centre.
- The runs were on a Linux sandbox with a shared link of about 0.6 MB/s.
- **Not tested:** macOS, Windows, a physical field network.

The `e2e-*/` folders each hold screenshots and `metrics.json`. `videos/` holds the
recordings at 4× speed.

| Run | What it shows |
|---|---|
| `e2e-legacy` (head build) | Default launch with normal providers. The 1 km map finishes over Overpass. The 2 km map then met a real Overpass failure and fell back to the regional extract, which the legacy engine refused. |
| `e2e-legacy-real-outage` (head build) | Default launch during a real Overpass outage: the extract is downloaded, the operator stops it, Retry resumes it, and the legacy engine refuses it. |
| `e2e-legacy-regional` | Default launch with Overpass refused by a local proxy (`overpass-outage-proxy.cjs`). Sequence: Stop, Retry (resume), a second Retry while Overpass is still down, Overpass back, Retry completes. Then the 2 km map. |
| `e2e-enhanced` | `-enhanced-map` launch with no tools installed. Sequence: tools and data under one approval, Stop mid-extract, Retry, finished, then the 2 km map from cache. |

Two runs used the build just before the head: `e2e-legacy-regional` and `e2e-enhanced`
ran on `845d358` plus the Retry/kept-bytes fix. The only later changes are these:
- The size label now reads "about 431 MB" instead of "≈ 431 MB". The bundled font has no ≈ glyph, so the screenshots show "431 MB".
- Preview tiles and estimates now load only while Maps & Layers is open (see FIX-2).

The other evidence:
- `before-after/` compares dev `8717e23` with the branch, in both modes. The legacy rows include a real 1 km acquisition.
- `flow-suite/` holds screenshots from `getmap-flow.cjs`, a deterministic suite that runs in CI.
- `legacy-differential/` compares the branch with v1.1.1.

## Measured transfer and reuse

| Measurement | Legacy | Enhanced |
|---|---|---|
| Regional extract (Northern Zone): bytes before Stop | 42,790,402 | 42,171,906 |
| Bytes added by Retry | 183,033,553 | 183,652,049 |
| **Extract total over Stop and Retry** | **225,823,955** | **225,823,955** |
| Terrain (Skadi tile) | 6,002,775 | 6,002,775 |
| Land cover | — | 91,078,639 (estimate 125.8 MB) |
| Preparation tools (linux-x64) | — | 66,773,553, once |
| Second Retry while Overpass still down | 0 bytes, 5.1 s (kept extract reused) | — |
| Recovery Retry once Overpass is back | 1,978,829 bytes (Overpass) | — |
| Nearby 2 km map | DEM reused, 0 terrain bytes; vectors 6,220,993 over Overpass | **0 bytes**, 57 s, all parts from verified cache |
| Approval prompts | 0 | 0 |
| Page errors | 0 | 0 |

Both engines report the same extract total, 225,823,955 bytes, after an interruption
and a Retry. No byte of the extract was downloaded twice.

## Requirements

### The six improvements, in both modes

| # | Requirement | Legacy | Enhanced | Evidence |
|---|---|---|---|---|
| 1 | Place search and manual coordinates | **PASS** | **PASS** | Real Nominatim, 3 results as rows (`e2e-*/02`). Coordinate formats in `getmap-flow.cjs` and `map-mode-isolation.cjs`. Coordinates never reach the provider. |
| 2 | Geographic preview from the approved OSM source | **PASS** | **PASS** | Real OSM tiles, visible viewport only: 12 tiles for 1 km, 6 more for 2 km (`e2e-*/03`). Offline fallback states the reason (`flow-suite/*preview-offline.png`). No tile or estimate traffic while the dialog is closed (asserted). |
| 3 | One upfront approval with the estimated total, no later prompt | **PASS** | **PASS** | `Download map · up to 238 MB` / `· 431 MB` (`e2e-*/04`). The ledger allowance is 1,000,000,000 bytes. 0 dialogs in every run. Exceeding the estimate continues without a prompt (`flow-suite/getmap-enhanced-over-estimate.png`). A lost approval response produces Retry, not a prompt (`map-acquisition-deterministic.cjs` in CI). |
| 4 | One progress bar from real bytes, honest estimates | **PASS** | **PASS** | Segments are filled from ledger bytes: legacy per layer, enhanced per part. Retry counts the kept bytes ("41 MB kept from before"). Processing steps show no percentage. Land cover came in under its estimate (91 of 126 MB) and was shown as received. |
| 5 | Switch to My Maps, "Map download finished", active map unchanged | **PASS** | **PASS** | `e2e-*/finished-my-maps.png`. `active_unchanged: true` in every finished run. The new row is tagged **New**. |
| 6 | Plain failure, Retry reuses verified data without another approval | **PASS** | **PASS** | Stop and Retry resume byte-exactly (table above). A second Retry downloads 0 bytes. A Retry within the 10 s Overpass spacing waits instead of failing. Changing the area discards the Retry. |

### Architecture protection

| Requirement | Result | Evidence |
|---|---|---|
| Legacy engine stays the default; enhanced only with `-enhanced-map` | **PASS** | `map-mode-isolation.cjs`. The enhanced endpoints return 403 in the default launch (`TestEnhancedWorkflowGatedInDefaultMode`). |
| Installing preparation tools never enables enhanced mode | **PASS** | Default launch with a valid pack installed: legacy flow, no enhanced calls (isolation suite). Mode follows the launch option only. |
| Both acquisition pipelines and both map formats preserved | **PASS** | The legacy chunk jobs and Format 1, and enhanced prepare and Format 2, are unchanged in structure. The only engine changes are resumable regional transfer, per-part progress and Retry routing. |
| Legacy terrain controls kept; enhanced terrain toggle removed | **PASS** | `getmap-flow.cjs` asserts visibility in each mode. Legacy terrain is acquired in the e2e runs. |
| Existing maps, import/export, recording, playback, Travel Back, terrain inspection | **PASS** | These suites pass locally and in CI: ui-dashboard, map-download-ui, map-radius-ui, recording-foundation, recording-playback, travel-back, playback-clips, history-dashboard, control-ui, sos-dashboard, menu-actions and command-v514-workspace. The deterministic suite checks DEM alignment, offline restart and terrain inspection. |
| Security, integrity, storage, resource limits, cancellation | **PASS** | Details below. |
| Shared UI without combining the architectures | **PASS** | `command/web/getmap.js` presents both modes. The Go engines stay separate. |
| Enhanced maps never deleted or converted in default mode | **PASS** | Isolation suite across restarts. |

Security, integrity, storage, resource-limit and cancellation detail:
- The 1 GB per-map ceiling, 3 GB disk admission and 1 GB source limit are unchanged.
- A resume requires a publisher validator (If-Range), and a changed object restarts.
- A 90 s stall watchdog applies, with a 55 min transfer ceiling.
- Partial files are cleaned up after 7 days.
- The tools fingerprint is checked over the whole resumed file.
- The preview CSP allows images from the configured tile origin only.
- Stop cancels the transfer and keeps the verified part.
- Go tests cover all of the above.

### Original consolidated requirements

| Requirement | Result | Note |
|---|---|---|
| Actual running-application evidence | **PASS** | Four real-provider runs (see Evidence). |
| Before/after screenshots | **PASS** | `before-after/`. |
| End-to-end videos | **PASS** | `videos/`, 4× speed. Real-time WebM recordings are not committed (size). |
| Measured cache reuse | **PASS** | Measured transfer and reuse table. |
| Mode-switching tests | **PASS** | `map-mode-isolation.cjs`: default → enhanced → default → enhanced across restarts, with a pack installed and an enhanced map stored. |
| Legacy differential for unaffected screens | **PASS** | Import, import completion, My Maps and Display are pixel-identical to v1.1.1, with the same element IDs, text and `/local` calls. Get a Map differs only where the approved changes apply (`legacy-differential/`). |
| macOS connection documentation | **PASS** | `command/README.md` "macOS: letting phones reach Command". |
| Final CI | **PASS** | Runs 48236586557 and 48236586453 on the head. |
| Physical device / native macOS / Windows / field acceptance | **BLOCKED** | Not available in this environment. CI cross-builds and the Linux sandbox are not native or field evidence. |

### Fixes from acceptance findings

- **FIX-1:** The real legacy run showed the regional extract could never finish on a
  slow link: it had a five-minute limit, the partial download was discarded, and each
  Retry downloaded it again (774 MB in four attempts in the first measurement). The
  transfer is now resumable in both engines.
- **FIX-2:** The deterministic CI suite found 8 OSM tile requests during offline LIVE
  use. Tiles and estimates now load only while the dialog is open, and this is asserted.
- **FIX-3:** A Retry within the 10 s Overpass spacing failed. It now waits once.
- **FIX-4:** After a budget refusal, Retry skipped Overpass permanently. It now tries
  Overpass first and keeps the refused extract.
- **FIX-5:** The preparation-tools partial download was deleted on failure. It is now
  kept for resume.

### Known limitations (honest results, not defects in this PR)

- **Legacy engine capacity.** The legacy crop index refuses the Northern Zone extract
  (226 MB) on its 512 MiB / 8 MiB partition budget. With Overpass unavailable, legacy
  maps of central Delhi wait for Overpass. The UI says so, and the kept extract is not
  downloaded again. The enhanced engine handles the same extract. The limit is
  preserved as required.
- **Overpass reliability.** Overpass was unreliable during testing: real HTTP 502
  responses, and 35 s for a small query. This is why the legacy figure is shown as an
  upper bound ("up to").
- **Browser reload.** Reloading the page during a legacy download stops it; the client
  drives the chunk loop. After reload, Retry resumes the same job. An enhanced
  preparation continues on the server, and the page re-attaches to it.
- **Flaky Android test.** One earlier CI run failed `SosActivityTest` (Android). This
  branch does not touch Android, and the test is known to be flaky. It passed on the
  head.
