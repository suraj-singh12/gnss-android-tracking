# Issue #111 consolidated acceptance report

- **PR:** #112 (`devX/issue-111-map-isolation` → `dev`), not merged.
- **Final tested head:** `d94e0d24781b35c3e050191dc10dd4f14f4baa8c`. **Parent:** `dev` `8717e238eb636cbe93e69a98f785dec2030efe62` (unchanged).
- **Accepted in principle** at `14c32bc`. `d94e0d2` adds the bounded final correction (see "Final correction" below) and nothing else.
- **Legacy reference:** v1.1.1 `3e2d5f6`.
- **Approved design:** `../PROPOSAL.md` and its addendum (operator approval and final decisions, 9 Dec 2026).
- **CI on the final head:** [CI 48256428254](https://github.com/suraj-singh12/gnss-android-tracking/actions/runs/48256428254) (integrated, android-emulator-ui, dem-provider, map-software-acceptance) and [Native Command acceptance 48256428239](https://github.com/suraj-singh12/gnss-android-tracking/actions/runs/48256428239) (Linux, macOS ARM64, Windows x64 runners), all green.
- CI on `14c32bc`: [CI 48236586557](https://github.com/suraj-singh12/gnss-android-tracking/actions/runs/48236586557) and [Native 48236586453](https://github.com/suraj-singh12/gnss-android-tracking/actions/runs/48236586453), green.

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
| 3 | One upfront approval with the estimated total, no later prompt | **PASS** | **PASS** | Final wording: `Download map · about 194 MB` (legacy) / `· about 316 MB` (enhanced) for Gangtok 5 km (`gangtok-*/03`). The earlier Delhi screenshots show the superseded wording `up to 238 MB` / `431 MB`. The ledger allowance is 1,000,000,000 bytes. 0 dialogs in every run. Exceeding the estimate continues without a prompt (`flow-suite/getmap-enhanced-over-estimate.png`). A lost approval response produces Retry, not a prompt (`map-acquisition-deterministic.cjs` in CI). |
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

## Final correction (`d94e0d2`)

### 1. Resumable transfer: invalidation and validators

The review of `map_resume.go` and its callers (the legacy regional fallback, the
enhanced regional extract and the tools download) found three defects:

- **An inconsistent 206 kept the prefix.** The error said the partial download was
  discarded, but the file and its record stayed. Every Retry then sent the same Range
  request and failed the same way, so the map could never recover.
- **HTTP 416 had the same effect.** It was reported as an error and the prefix was
  kept.
- **Weak ETags were mishandled.** A weak ETag (`W/"…"`) without Last-Modified led to
  `If-Range: ""` being sent and the prefix being kept. Last-Modified was used without
  checking that it is a strong validator.

Corrections:
- **Invalidation.** The partial file and its record are deleted when the publisher
  returns a 206 that does not continue the prefix exactly (start, total,
  Content-Length, final URL, or a different strong ETag) or an HTTP 416. The next
  Retry downloads the object from the start. The tools download also discards its
  partial on HTTP 416.
- **Validators (RFC 9110 §13.1.5).**
  - A strong ETag is used for If-Range.
  - A weak ETag is never sent. Because the client then has an entity tag, it does not
    fall back to the date either, so the prefix is not resumable.
  - With no ETag, Last-Modified is used only if it is at least one second before the
    response Date.
  - With no usable validator, no record is written and an interrupted prefix is
    discarded.
- **Real publishers are unaffected.** Geofabrik sends a strong ETag
  (`"d75ccd3-662281de216bc"`), and the GitHub release asset sends
  `"0x8DF4DC05D9430DC"`, so resume still works for both.

New regression tests:
- `TestPartialRecordIfRangeValidator`: 10 validator cases.
- `TestResumableFetchInconsistentRangeInvalidatesAndRetryRecovers`: wrong start,
  wrong total, length disagreeing with the range, different ETag, malformed
  Content-Range and 416. Each checks that both files are deleted and that the next
  attempt recovers the exact object.
- `TestResumableFetchValidatorRules`: weak ETag, weak ETag with Last-Modified, strong
  Last-Modified, and Last-Modified equal to Date. It asserts the Range/If-Range of
  the second request and that no weak tag is ever sent.
- `TestLegacyRegionalFallbackRecoversFromInconsistentRange`: the legacy caller fails
  twice, leaves no partial file, and Retry completes.
- `TestPackDownloadRangeNotSatisfiableDiscardsPartial`.

A mutation check confirms the tests catch the defect: removing the invalidation makes
5 of the 6 inconsistent-range cases fail.

### 2. Legacy download-size estimate

**Before:** the size card said "up to N MB", computed as the larger of the Overpass
read caps and the regional extract. That understated a real case, an Overpass attempt
followed by the regional fallback in the same download, and called a non-guaranteed
figure an upper bound.

**Now** (`/local/map-estimate`):
- The estimate is the **sum** of three parts:
  - the Overpass attempt for each area not yet on this Command, at the 20 MiB per-area
    read cap;
  - the remainder of the regional extract that is downloaded if Overpass fails;
  - uncached terrain tiles at their observed average.
- The card is titled *Estimated download* and lists Overpass and the regional
  fallback separately. It says the figure is an estimate, not a limit, and that a
  Retry tries Overpass again. The button reads `Download map · about N MB`. A
  non-guaranteed figure is never called an upper bound, and `getmap-flow.cjs` asserts
  this.
- **Single approval and hard limits are unchanged.**
  - The single approval and the 1 GB per-map ledger, which spans all retries, stay as
    they were.
  - So do the 1 GB source limit and the 3 GB disk admission.
  - A legacy estimate above 1 GB is not refused, because Overpass normally needs far
    less. The card says the download would stop at the limit and keep the verified
    areas.
  - If the regional extract alone is above the source limit, the card says the map can
    only be completed while Overpass is available.
- The disk note now says regional processing *requires* 3 GB free. That is the
  admission check, not an estimate.
- `TestLegacyEstimateSumsOverpassAttemptsAndRegionalFallback` asserts the sum, the
  parts and reuse: a cached area estimates 0 bytes.
- The enhanced card already summed its parts. Its figure is now also labelled "about".

### 3. Gangtok: place search and geographic preview, both modes

Run on the final build `d94e0d2` with real Command and Chromium, live Nominatim and
OSM tiles. No acquisition was started (`gangtok.cjs`, `gangtok-report.json`,
`gangtok-*/`, `videos/gangtok-*.mp4`).

| | Legacy | Enhanced |
|---|---|---|
| Search "Gangtok" (Enter) | 2 real results as rows: *Gangtok, Gangtok subdivision, Gangtok, Sikkim, 737101, India* and *Gangtok, Sikkim, India* | same |
| Centre from the first result | 27.3290460, 88.6122673 | same |
| Preview, 5 km | online OSM map, area drawn to scale, scale bar, attribution, "Preview only" label; 8 tiles | same |
| Preview follows 10 km | redrawn, label "10 km radius"; 24 tiles over both views | same |
| Size card, 5 km | *Estimated download · about 194 MB*: Overpass 4 areas 84 MB + North-Eastern Zone extract 110 MB | *Download size · about 316 MB*: tools 67 + extract 110 + terrain 13 + land cover 126 MB |
| Acquisition requests | 0 | 0 |
| Dialogs, page errors | 0, 0 | 0, 0 |

### 4. Regressions on `d94e0d2`

- **Go:** `go test -race ./...` and `go vet` pass for command and test-tools.
- **Browser suites, all pass:** getmap-flow, map-mode-isolation, map-radius-ui,
  map-download-ui, ui-dashboard, command-v514-workspace and
  map-acquisition-deterministic.
- **Node unit tests:** 13/13 pass.
- **CI:** final runs on the final head are listed at the top of this report.
- **Not repeated:** the real-provider acquisition runs, as instructed. Their measured
  results stand: the engines' transfer paths for publishers with strong ETags are
  unchanged.

### Known limitations (honest results, not defects in this PR)

- **Legacy engine capacity.** The legacy crop index refuses the Northern Zone extract
  (226 MB) on its 512 MiB / 8 MiB partition budget. With Overpass unavailable, legacy
  maps of central Delhi wait for Overpass. The UI says so, and the kept extract is not
  downloaded again. The enhanced engine handles the same extract. The limit is
  preserved as required.
- **Overpass reliability.** Overpass was unreliable during testing: real HTTP 502
  responses, and 35 s for a small query. This is why the legacy estimate counts an
  Overpass attempt and the regional fallback together.
- **Browser reload.** Reloading the page during a legacy download stops it; the client
  drives the chunk loop. After reload, Retry resumes the same job. An enhanced
  preparation continues on the server, and the page re-attaches to it.
- **Flaky Android test.** One earlier CI run failed `SosActivityTest` (Android). This
  branch does not touch Android, and the test is known to be flaky. It passed on the
  head.
