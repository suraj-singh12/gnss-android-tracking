# Command map flicker, issue #121

Baseline `76cabab69ff4aa6dca8432d2856127bd0d5eda6a`, verified against GitHub `dev` before branching. The pull request identifies the exact candidate head. The production changes are in `command/web/app.js` and `command/web/enhanced.js`. The new Chromium regression uses the existing Go fixture writers, with an opt-in two-chunk case for the legacy fixture.

## F1 — Reproduced in controlled Chromium tests

- **Legacy radius map.** Every camera refresh could replace the applied vector set with the accumulating result after the first chunk read. With both chunks already displayed and the second local response delayed, the first publish removed the second chunk until its response arrived. Keeping the existing applied set until the next set is ready eliminated the disappearance in an isolated run with the same delay. The fix keeps the previous vectors, terrain, and evidence references together during a warm refresh. A cold view still displays validated vectors progressively.
- **Enhanced.** Command moved the SVG during the input handler, then an independent animation-frame loop moved the MapLibre camera. MapLibre queued its paint from that callback. The SVG could move one rendering opportunity ahead of the background, even with an unchanged style and cached tiles. Moving camera application into the SVG draw path eliminated measured drift in the isolation run. The candidate also synchronizes canvas dimensions to the SVG viewport and scopes camera updates to the active revision.
- **Both modes.** Drag used the original pointer-down coordinates with the current zoom scale. Changing zoom mid-drag reapplied movement that had already happened. The deterministic browser case measured a 16 CSS px camera move after a 1 px pointer move at baseline. Applying each pointer delta at its current scale reduced that move to 1 CSS px.

**Field report status — NOT REPRODUCED on the original setup.** The operator clip, browser/OS, GPU, map and layer configuration were unavailable. The controlled failures establish three concrete mechanisms and do not identify which combination occurred on the operator machine.

## F2 — Before and after on the same fixtures

| Mode | Before | After | Browser traces |
| --- | --- | --- | --- |
| Legacy | [Recording](legacy-before.mp4) | [Recording](legacy-after.mp4) | [Before](legacy-before.trace.json.gz) · [After](legacy-after.trace.json.gz) |
| Enhanced | [Recording](enhanced-before.mp4) | [Recording](enhanced-after.mp4) | [Before](enhanced-before.trace.json.gz) · [After](enhanced-after.trace.json.gz) |

Headless Chromium 156.0.8078.79 on Debian 13 x86-64, AMD EPYC Cloud host and ANGLE SwiftShader software WebGL. Viewport 1280 × 860 CSS px. The recordings are 25 fps. Separate Chromium traces retain compositor draws and input dispatch around the gesture markers. Use [the measurements](measurements.json) for frame samples, mutation counts, request outcomes and phase timings.

The workload used production Command on loopback, three synthetic GNSS parties, active recording and concurrent location receipt during the combined gesture. Legacy used the two-chunk hill/void fixture with hillshade and contours enabled. The second vector response was delayed by 450 ms to widen the existing intermediate-publish window. Enhanced used [the admitted Format 2 fixture](enhanced-render-fixture.gmap.zip), revision `d85ecc017820587ff3235e8212027f03`, with default layers. There were four expected requests for fixture tiles absent from the enhanced package in each run.

Starting from the settled map, replay three alternating zoom-in/zoom-out cycles of three 60-unit wheel inputs per direction. Drag continuously with up to 150 px of horizontal displacement and 90 px of vertical displacement. Then combine drag with eight alternating small wheel inputs and post the next fix. Both recordings and traces use the same gesture sequence. The legacy fault injection is used after the initial two-chunk view has loaded.

| Measurement | Legacy before → after | Enhanced before → after |
| --- | ---: | ---: |
| Samples with only one of two vectors | 250/368 → 0/424 | — |
| Overlay-to-last-rendered-camera error above 2 CSS px | — | 88/405 → 0/460 |
| Maximum enhanced displacement | — | 90.77 CSS px → <0.000001 CSS px |
| SVG history group removals | 127 → 108 | 105 → 106 |
| MapLibre style replacements | — | 0 → 0 |
| Browser frame interval p50 | 16.7 → 16.7 ms | 16.7 → 16.7 ms |
| Browser frame interval p95 | 100.1 → 116.6 ms | 83.4 → 66.7 ms |
| Sampled intervals above 25 ms | 130/367 → 132/423 | 138/404 → 108/459 |
| Input timestamp to end of handler p95 | 145.6 → 151.8 ms | 111.0 → 70.3 ms |

No live marker was absent in the sampled windows. The enhanced candidate waited four initial samples for qualified tracks, which also occurred in a baseline trace repetition. Once tracks first appeared, neither recording lost its track layer. The interval counts are browser scheduling proxies. Compositor traces include idle periods and were collected under shared-host load. Tail timings vary across replays and do not qualify physical frame pacing or establish a general speedup.

## F3 — Regression and operational checks

**PASS on the Linux Chromium runner**

- Focused real Command regression. Both tests failed at the baseline and passed on the candidate. It covers a held legacy chunk, wheel during drag, enhanced alignment during wheel and pan, a 540 px viewport, and enhanced hillshade toggling. Run `node --test test-tools/integration/command-map-rendering.cjs` with `GNSS_COMMAND_BINARY` set. The test uses Go and Playwright. `GNSS_GO`, `GNSS_PLAYWRIGHT_MODULE` and `GNSS_CHROMIUM` can select installed tools.
- Existing Command V5.14 workspace and accessibility, SOS dashboard, radius map/terrain, map-mode isolation, saved Recording Playback, and Travel Back browser suites. Existing map parser, terrain, enhanced style and historical availability logic tests passed.
- Enhanced operational smoke with no devices, first load and warm reload, incoming GNSS and SOS during pan/zoom, recording and saved playback, and return from Travel Back. The SOS toast appeared in 1,241 ms from posting the fixture. Saved playback made seven requests to the recorded revision after LIVE switched to a different revision. Zero external requests. [Run results](enhanced-operations.json).

**NOT RUN on physical hardware.** This environment has no accelerated display GPU, operator macOS or Windows machine, physical trackpad or field phones. The PR shows the separate CI and native runner status.

## F4 — Review and field retest

Replay the linked clips and inspect the measurements and traces alongside the code diff. In the next operator session, record the OS/browser/GPU, map revision, layer state and a 60 fps or faster screen capture. Repeat the two launch modes with the original map and track state, including sustained dragging, wheel or trackpad direction changes, coverage edges and incoming GNSS. Compare the marker-to-background timing and distinguish missing geography at coverage edges from loss of already visible data.
