# Issue #98 acceptance evidence

Prepared Ljubljana 20 km-radius enhanced offline map and acceptance evidence for issue #98 / PR #104.

## Portable map artifact

- `ljubljana-20km.gmap.zip` — portable Format 2 map package, 34,927,266 bytes.
  Contents measured during acceptance: vector.mbtiles 19.7 MB, dem.mbtiles 12.8 MB,
  landcover.mbtiles 1.7 MB, terrain.gterrain 4.8 MB, manifest.json.

## Rendered evidence

- `ev-overview.png` — overview-scale enhanced offline rendering in Command.
- `vis2-fit.png` — street-level rendering with live party positions.
- `ev-terrain.png` — deeper terrain/detail zoom.
- `rec6-playback.png` — recorded enhanced-cartography playback evidence using the prepared map.

## Preparation-pack release verification

Release: https://github.com/suraj-singh12/gnss-android-tracking/releases/tag/preparation-pack-v1.1.0

Exact qualified CI run: https://github.com/suraj-singh12/gnss-android-tracking/actions/runs/46200618904
Qualified source commit: `0f630f1a9209fb01f4fa043585c32e30ad3b622c`

Published download URLs were fetched and matched the compiled-in trust anchors exactly:

- linux-x64: 66,773,553 bytes, sha256 `28d9f63c912c5b651174c02ea42dbbdefd05f496032365289a65ebd18ab3958d`
- windows-x64: 61,208,564 bytes, sha256 `58d53bd0e0eee52bf2176a173762546ce6430ef2eec2eddf092b2fd25214b6bc`
- macos-arm64: 47,680,381 bytes, sha256 `c00725072439c54ae40032a7ed7bd2c0499462ac03e7b55bd0d803cc5e303a19`

Managed acquisition was then exercised through Command using the official GitHub release location
(no `GNSS_PREP_PACK_MIRROR`): 66,773,553 / 66,773,553 bytes received, digest verification and
installation completed, active linux-x64 pack v1.1.0 validated with 307 files / 184,801,912 bytes.
The installed `gnss-mvt-repair` executable ran and `ogr2ogr --version` reported GDAL 3.13.3.

## Final CI before merge

PR #104 head `af8bf61d03b930e50ffc13fa3038822e0394d8bb`: integrated, android-emulator-ui,
map-software-acceptance, dem-provider and Devin Review all passed.

Merge into dev: `a7783683d7d6f65e112b8f1a576394d1fed92b72`.
