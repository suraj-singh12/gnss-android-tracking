# Legacy differential: default launch vs v1.1.1

`legacy-diff.cjs` drives the same Get a Map flow in headless Chromium at 1280×860 on three
builds with fresh data:

- `v1.1.1/`: binary built from `main` v1.1.1 `3e2d5f6`, the pre-enhancement baseline.
- `branch-default/`: this branch, default launch (no `-enhanced-map`).
- `branch-default-with-pack/`: this branch, default launch, with a structurally valid
  preparation pack installed in the data directory.

The steps are:
1. Open Get a Map.
2. Search with a stubbed provider and select a result.
3. Enter `28.6139, 77.2090` and preview the 5 km circle.
4. Turn terrain on.
5. Open Import.
6. Import a GeoJSON file.
7. Open My Maps.
8. Open Display.

At each step the script records the visible dialog element IDs, the visible text and the
`/local/*` requests.

## Result

- **Pixels:** all 8 steps on both branch builds are pixel-identical to v1.1.1 (0 pixels differ
  by more than 24 on any channel).
- **Elements and text:** identical.
- **Requests:** identical, apart from the added read-only
  `GET /local/enhanced-map-capability` and the random map IDs.

Before this branch, `dev` with a pack installed showed the enhanced fold and called
`/local/map-prepare-estimate` instead of `/local/map-plan` at preview. A legacy-path label had
also changed from "Download map" to "Download Map" in #98. Both are now restored.

The other operational suites still pass on this branch: ui-dashboard, map-download-ui,
map-radius-ui, recording-playback, travel-back, playback-clips and menu-actions. They cover
LIVE, recording, playback, Travel Back and inspection.
