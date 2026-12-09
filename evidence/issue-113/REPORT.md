# Issue 113 map data and acquisition

**Review status** · Draft. The Linux fixtures demonstrate a compatible regional seam, a smaller WorldCover-shaped acquisition and native numeric coverage beyond the old axis limit. The live-provider and platform gates below control readiness. [Issue #113](https://github.com/suraj-singh12/gnss-android-tracking/issues/113)

The remote `dev` parent was `ced2d004eaf04a967e0ffca6d142dd8856fd9688`. The original clean checkout and remote `main` were `3e2d5f6fa149853431abf9b0917eecc8951c5e3c`, with merge base `b882d42537267aef70d56ee43ec1728a5c920124`. All three copies of `AGENTS.md` matched. The measurements were captured at clean `33bcc5b066387bc3408502b8eb40eeed77471268`, tree `2d3a89b540e73046a3156fc75c447cd6f2b225e8`. Candidate `c04f5afc83149809d834306f21ab11467091cddb`, tree `8458da6deda520c35e76a77a27a4df127649bc66`, adds a regression for a diagonal gap introduced by a neighbouring PBF header bound. The follow-up evidence commit connects the focused tests to the existing native runner workflow using its already authenticated pack.

The Linux x64 Command executable SHA-256 is `20680b4587ab87d6d7e1d3eeb15958930efa7be654df72f016101da582681151` at `c04f5af`. The earlier smoke binary SHA-256 is `79842b7571d20faf60e11f3c39bb72feba7156c72279641a718ab4c7c3a67b28` at `33bcc5b`. Go 1.24.7 embedded `vcs.modified=false` in both. The official preparation pack v1.1.0 SHA-256 is `28d9f63c912c5b651174c02ea42dbbdefd05f496032365289a65ebd18ab3958d`. Native executables reported GDAL 3.13.3 and Osmium 1.19.1. The Linux smoke test installed the same digest-verified archive through the configured loopback replay of the downloaded release bytes. [Pack release](https://github.com/suraj-singh12/gnss-android-tracking/releases/tag/preparation-pack-v1.1.0) · [Linux native smoke](linux-native-smoke.json) · [Machine measurements](measurements.json)

## Requirement results

| ID | Status | Evidence and remaining scope |
| --- | --- | --- |
| D1 · Elevation provider | **BLOCKED** | CONNECT 403 before any object bytes for Gangtok, Delhi or Andorra. GLO-30 is unqualified and Skadi remains in use. |
| D2 · Geographic completeness | **BLOCKED** | Polygon union, source bounds, holes, duplicate conflicts, incompatible snapshots and the full seam geometry validate on Linux fixtures. A live catalogue boundary with a qualified common snapshot still needs evidence. |
| D3 · Efficient acquisition | **BLOCKED** | The official Linux GDAL pack produced identical native windows and identical land-cover tiles from fixture ranges and a full local source. Live ESA transfer, grid metadata and category/mask comparison were blocked by provider access. |
| D4 · Numeric elevation | **PASS** | EGM96 native int16 fixture at 1, 5, 10 and 20 km. Exact source nodes, a seam and nodata, interpolation across the former limit, Format 2 export/import and the pinned binary HTTP response. |
| D5 · Download contract | **PASS** | Existing both-mode browser flows and deterministic Retry suite, plus a persisted per-area enhanced ledger test that rejects resetting the approval after restart. |
| D6 · Isolation and stored evidence | **PASS** | Real Command mode-isolation run, Format 1 and Format 2 package checks, enhanced playback and pinned terrain checks. |
| D7 · Platform behavior | **PASS at the reviewed head** | Linux x64, Windows x64 and macOS ARM64 executed the authenticated preparation packs and passed the focused fixtures. |
| D8 · Operational preservation | **PASS for software at the reviewed head** | Go race and vet, both-mode browser flows, recording playback, Travel Back, controls, SOS, and 38 local Room-to-Command cases passed. Hosted integrated CI passed. |

## A–B · Impact and provider qualification

| Requirement | Owner and change | Protected contract and verification |
| --- | --- | --- |
| Regional source coverage | `map_prepare_regions.go`, `map_prepare_footprints.go` and `map_prepare_pair.go`. Share selection, validate the polygon union, compare snapshot identity and assemble geometry before clipping. | Legacy source owners and z14 tiling stay in place. Exercise a crossing way, relation, hole, declared-PBF gap and snapshot conflicts. |
| Raster acquisition | `map_prepare_raster.go`, `acquireWorldCover` and `map_transfer.go`. Expose one validated object to native GDAL through a loopback range adapter and retain checksummed blocks. | Ledger, cancellation, finite ranges and full fallback admission apply. Compare native windows and MVT-independent raster products with the full-source reference. |
| Elevation | `assembleElevationGrid`, `terrain.go`, Format 2 package validation and `Terrain.decodeGTerr`. Read native rows directly into the existing GTERR001 frame. | EGM96 metres, native sample centres, voids, package round trip, and old pins and JSON readers. |
| Consent and publication | `beginPreparationTransfer`, managed pack download, `publishPreparedMap` and the existing browser flow. Preserve one durable ledger per area and retire staging on commit. | One approval, one progress display, Retry on failure, durable success in My Maps and no active-map change. |

The AWS Public Data GLO-30 distribution is the intended public, no-account source. The requested objects came from the documented COG distribution and cover the candidate coordinates for Gangtok (27.3389, 88.6065), Delhi (28.6139, 77.2090) and Andorra (42.5063, 1.5218). The requests used a 4,096-byte range. The environment delivered no provider bodies, so release identity, availability, per-file geotransform, nodata, masks, actual sample values, seams, coastline behavior, native processing cost and citation could not be verified on those objects here. Documentation describes a metre-based digital surface model referenced to EGM2008, with exclusions in the public distribution. No surveyed ground-accuracy or cross-datum comparison was established. **Disposition · qualification blocked/incomplete.** Skadi EGM96 remains the active compatible path. [Exact endpoints and raw outcomes](provider-probes.json) · [AWS Open Data](https://registry.opendata.aws/copernicus-dem/) · [Copernicus product, licence and citation](https://dataspace.copernicus.eu/explore-data/data-collections/copernicus-contributing-missions/collections-description/COP-DEM)

## C · Regional coverage and vector limits

The planner compares verified source reuse and remaining bytes, with deterministic ordering and at most 12 examined candidates. It preserves the single-source path when a cheaper pair's coherence cannot be known before spending the transfer allowance. A pair uses at most 64 MiB of input PBF and a bounded expanded object stream. Both inputs must identify the same positive sequence and timestamp on the same replication stream. Exactly identical objects deduplicate. Conflicting versions/content, explicit deletions, incompatible headers and unresolved references stop publication. Missing IDs cannot establish deletion. The full pair is assembled before clipping because a crossing way may have both endpoints outside the extraction rectangle.

The native fixture crossed longitude `0°` for the `[-0.2, -0.2, 0.2, 0.2]` rectangle and its 0.02° halo. Its source variants declared sequence `42` for one common synthetic stream. A conflicting fixture declared `43` and was refused. The original road endpoints were ±0.7° and the resulting road reached both ±0.22° outer edges. The full water relation survived across the seam and the existing native MVT/geometry gate admitted 220 tiles. The retained Delaware publisher sample contains a timestamp but lacks a replication base URL and sequence, so it cannot qualify a pair. The Cloud proxy denied the live catalogue read. [Geometry trace](boundary-fixture.geojson) · [Fixture rendering](regional-boundary-fixture.png) · [Retained publisher header](retained-geofabrik-header.json)

A publisher's ordinary PBF byte ranges do not encode a geographic subset. The existing Overpass path supplies ways and cannot prove enhanced relations and feature parity. Enhanced acquisition keeps the bounded regional path independent of Overpass.

## D · Range and transfer measurements

The fixture uses WorldCover's 3° tile shape, 1/12,000° grid, byte class band and zero nodata. The processing window keeps the map's 0.01° halo plus two source pixels. The transport binds every 256 KiB block to the publisher URL, strong ETag, size and offset, and verifies the retained block hash. Full-body fallback can use only the original allowance and at most 300 MiB per object. A partly acquired object carries a checksum for its materialized window. It has no whole-object checksum claim.

| Fixture run | New application body bytes | Verified block bytes reused | Compressed native crop |
| --- | ---: | ---: | ---: |
| Cold, full source 9,266,898 bytes | 1,310,720 | 0 | 45,146 |
| Warm, same area | 0 | 1,310,720 | 45,146 |
| Nearby, 0.012° east | 0 | 1,310,720 | 45,163 |
| Interrupted | 262,144 | 0 | No published crop |
| Resumed | 1,048,576 | 262,144 | 45,146 |

Cold acquisition reduced measured body bytes by **85.9%** against the full local-source reference. Interrupted plus resumed bytes equalled cold bytes. The capture includes an HTTP error after one block and records the body bytes actually consumed, separate from unmeasured wire traffic. Native crop bytes matched exactly, and the two land-cover tile sets had the same digest `c9984c4f795762877d24eb45bb063ff3548a295eeef0fb42d4c2e0e2661f3206`. Linux fixture peak RSS was 106,856 KiB for one process and peak allocated fixture disk was 14,790,656 bytes. These measurements include the local validation reference and test overhead. [Raw cases and timings](measurements.json) · [Categorical fixture output](worldcover-fixture-window.png)

The fault tests exercise correct and malformed 206, ignored Range with HTTP 200, 416, missing and changed validators, redirect refusal, truncated or interrupted reads, corrupt cached blocks, cancellation and a local cache write failure. The last case uses a path that cannot hold a cache directory. Physical disk exhaustion and live WorldCover fallback transfer have not been exercised. The estimate includes plausible range-plus-full fallback transfer and identifies unknown sizes through the existing experience. It does not forecast per-window range reuse before the publisher metadata arrives.

Complete offline windows are decoded from blocks bound to a retained object identity. The current estimate verifies the actual crop through the bundled tools so missing or corrupt blocks do not count as complete. Previously cached full TIFFs use their known filename and inspected grid, full-band decode and a recorded local SHA-256. Their original publisher validator remains unknown. Range blocks produced by earlier draft builds lack a reversible identity record. One successful online crop can reuse and associate those blocks if the current publisher validator and size match, after which the complete coverage is available offline. The focused tests verify byte-identical output and zero external requests across restart, legacy cache reuse, corrupt and missing blocks, and rejected damaged legacy TIFFs.

## E · Native numeric envelope

| Radius at 59.5°N, 10°E | Native grid | GTERR001 bytes |
| --- | ---: | ---: |
| 1 km | 131 × 69 | 18,340 |
| 5 km | 639 × 327 | 418,169 |
| 10 km | 1,275 × 651 | 1,660,314 |
| 20 km | 2,547 × 1,297 | 6,607,157 |

The 20 km fixture crossed both a source-tile seam and the old column boundary. Signed metre values and `−32768` nodata matched the source exactly. Browser interpolation around a separate synthetic 2,048-column seam was within 0.000001 m of the analytic result. Payload generation uses row reads and one compact output buffer. The unchanged 4,194,304-sample total governs coverage with the geographic halo, so supported radii depend on latitude. Before publishing a newer wide map, Command now checks the grid and pins the same GTERR001 bytes the browser consumes. Existing maps and recording pins are readable in the current reader. Earlier binaries with the old axis guard will reject a newly exported grid that crosses it. The full numeric test peaked at 112,652 KiB RSS and 94,765,056 allocated fixture bytes, which includes the original HGT files, package round trip, SQLite and response pinning. [Raw numeric results](measurements.json)

## F · Regression and handoff

Regression results accompany the PR. The affected code uses the currently approved acquisition UI, GDAL geometry repair and immutable package/storage paths. The default build refuses enhanced acquisition and pack setup. Saved maps remain portable through normal import and export. The deterministic offline restart uses retained terrain and source fixtures and records external browser requests separately.

Keep #114 gated on operator-reviewed integration of #113. Its resource profile should use the actual candidate and source identities, including failed and resumed range transfers, preparation memory and disk, and operational latency during active acquisition. The live Geofabrik and WorldCover checks and the GLO-30 qualification decision remain with #113. No combined candidate or physical handoff has started. [Issue #114](https://github.com/suraj-singh12/gnss-android-tracking/issues/114) · [Issue #115](https://github.com/suraj-singh12/gnss-android-tracking/issues/115)
