# Issue 113 map data and acquisition

**Review status** · Engineering accepted and final standard integrated CI passed. D2 is accepted with the documented geographic limitation. The qualified option for the Senegal–Gambia demonstration is a coherent combined extract. Separately published Geofabrik extracts still require proof of a shared snapshot and compliance with the current resource limits. Issue #113 remains open and PR #116 remains a draft. [Issue #113](https://github.com/suraj-singh12/gnss-android-tracking/issues/113) · [Draft PR #116](https://github.com/suraj-singh12/gnss-android-tracking/pull/116)

The final standard workflow passed on `7e45efc769a8b1ba85a5649741a0e224f81c8df6`. The preceding delivery head was `5ae6629d2539f18a32168113c228b240e05659cf`. The fix changed a Command README link to point to this report without a relative section anchor. The cache fix and native qualification were executed at `c8285861499c67366fad9e3875881dc4b732cb96`, tree `6ad76f3e9530907c7f9bf52e998ddb39d620c23e`. Independent elevation extraction ran at `44e7be6ad17656906c316ef4ae8edbc62f27edc8`. Application code matches the qualified native candidate, so the recorded native and live-provider evidence applies to the tested head. [Final standard CI](https://github.com/suraj-singh12/gnss-android-tracking/actions/runs/48464845478) · [Native qualification](https://github.com/suraj-singh12/gnss-android-tracking/actions/runs/48433169179) · [Independent elevation verification](https://github.com/suraj-singh12/gnss-android-tracking/actions/runs/48434352686)

The remote `dev` parent was `ced2d004eaf04a967e0ffca6d142dd8856fd9688`. The original clean checkout and remote `main` were `3e2d5f6fa149853431abf9b0917eecc8951c5e3c`, with merge base `b882d42537267aef70d56ee43ec1728a5c920124`. All three copies of `AGENTS.md` matched. The measurements were captured at clean `33bcc5b066387bc3408502b8eb40eeed77471268`, tree `2d3a89b540e73046a3156fc75c447cd6f2b225e8`. Candidate `c04f5afc83149809d834306f21ab11467091cddb`, tree `8458da6deda520c35e76a77a27a4df127649bc66`, adds a regression for a diagonal gap introduced by a neighbouring PBF header bound. The follow-up evidence commit connects the focused tests to the existing native runner workflow using its already authenticated pack.

The Linux x64 Command executable SHA-256 is `20680b4587ab87d6d7e1d3eeb15958930efa7be654df72f016101da582681151` at `c04f5af`. The earlier smoke binary SHA-256 is `79842b7571d20faf60e11f3c39bb72feba7156c72279641a718ab4c7c3a67b28` at `33bcc5b`. Go 1.24.7 embedded `vcs.modified=false` in both. The official preparation pack v1.1.0 SHA-256 is `28d9f63c912c5b651174c02ea42dbbdefd05f496032365289a65ebd18ab3958d`. Native executables reported GDAL 3.13.3 and Osmium 1.19.1. The Linux smoke test installed the same digest-verified archive through the configured loopback replay of the downloaded release bytes. [Pack release](https://github.com/suraj-singh12/gnss-android-tracking/releases/tag/preparation-pack-v1.1.0) · [Linux native smoke](linux-native-smoke.json) · [Machine measurements](measurements.json)

## Requirement results

| ID | Status | Evidence and remaining scope |
| --- | --- | --- |
| D1 · Elevation provider | **PASS · Retain Skadi** | Authenticated Linux x64, Windows x64 and macOS ARM64 packs extracted live GLO-30. An independent decoder matched all 96 values and verified sample centres, the Greenwich seam, aligned quality masks and missing coverage. |
| D2 · Geographic completeness | **ACCEPTED WITH LIMITATION** | The production planner and native pipeline built 157 validated tiles near the Senegal–Gambia border from one coherent extract. Separately published pairs require a shared snapshot and must fit the existing resource limits. None of the five audited pairs met both conditions. |
| D3 · Efficient acquisition | **PASS** | Live ESA native window and full reference produced identical crop bytes and tile hashes. Cold reads used 786,432 of 88,835,880 body bytes. Restart, legacy reuse and bad-cache regressions passed. |
| D4 · Numeric elevation | **PASS** | EGM96 native int16 at 1, 5, 10 and 20 km, with exact nodes, seam and nodata checks, a Format 2 round trip and pinned binary delivery. Wider grids require a supporting Command version. |
| D5 · Download contract | **PASS** | Delivery CI passed deterministic acquisition and recovery, both-mode browser checks and offline restart. The affected cache and approval ledger race regressions also passed. |
| D6 · Isolation and stored evidence | **PASS** | Existing Format 1 and Format 2 import/export, saved map and terrain pins, historical playback and wide-grid round trips passed the affected regression suite. |
| D7 · Platform behavior | **PASS** | Linux x64, Windows x64 and macOS ARM64 executed the authenticated packs, the focused follow-up fixtures and live GLO-30 samples. |
| D8 · Operational preservation | **PASS for software** | Delivery CI passed the hosted Android-to-Command bridge, durable synchronization, authenticated controls under load, SOS, offline maps, browser checks and Android emulator capture. Earlier local verification passed 38 Room-to-Command cases. Physical acceptance is outside this result. |

## A–B · Impact and provider qualification

| Requirement | Owner and change | Protected contract and verification |
| --- | --- | --- |
| Regional source coverage | `map_prepare_regions.go`, `map_prepare_footprints.go` and `map_prepare_pair.go`. Share selection, validate the polygon union, compare snapshot identity and assemble geometry before clipping. | Legacy source owners and z14 tiling stay in place. Exercise a crossing way, relation, hole, declared-PBF gap and snapshot conflicts. |
| Raster acquisition | `map_prepare_raster.go`, `acquireWorldCover` and `map_transfer.go`. Expose one validated object to native GDAL through a loopback range adapter and retain checksummed blocks. | Ledger, cancellation, finite ranges and full fallback admission apply. Compare native windows and MVT-independent raster products with the full-source reference. |
| Elevation | `assembleElevationGrid`, `terrain.go`, Format 2 package validation and `Terrain.decodeGTerr`. Read native rows directly into the existing GTERR001 frame. | EGM96 metres, native sample centres, voids, package round trip, and old pins and JSON readers. |
| Consent and publication | `beginPreparationTransfer`, managed pack download, `publishPreparedMap` and the existing browser flow. Preserve one durable ledger per area and retire staging on commit. | One approval, one progress display, Retry on failure, durable success in My Maps and no active-map change. |

The anonymous AWS Public Data Copernicus DEM 2021 distribution returned live COGs for Gangtok (27.3389, 88.6065), Delhi (28.6139, 77.2090), Andorra (42.5063, 1.5218), the Dead Sea and both sides of the Greenwich meridian. The Cloud proxy denied the same addresses with zero provider bytes. GitHub-hosted runners supplied the positive evidence. The distribution is a digital surface model in metres with an EGM2008 vertical reference and published coverage exclusions. The sampled GeoTIFF headers declare WGS 84 horizontal coordinates and pixel-is-point. They hold Float32 data and advertise no embedded nodata tag, unit string or mask. The publisher lists separate editing, filling, height-error and water-body masks. Missing coverage is separate from a valid zero-height sample.

| Sample | Native dimensions | Sample range, metres | Body bytes per native runner |
| --- | ---: | ---: | ---: |
| Gangtok | 3,600 × 3,600 | 1497.819 to 1531.575 | 3,145,728 |
| Delhi | 3,600 × 3,600 | 213.120 to 214.175 | 3,145,728 |
| Andorra | 3,600 × 3,600 | 1001.755 to 1030.385 | 3,145,728 |
| Dead Sea | 3,600 × 3,600 | −427 | 2,097,152 |
| English Channel, west | 2,400 × 3,600 | 0 | 1,099,087 |
| English Channel, east | 2,400 × 3,600 | 0 | 3,145,728 |

Index and geographic reads agreed on 16 native sample centres and values per source. All three platforms saw the same object versions and exact heights, with coordinate differences up to 2.17×10⁻¹⁹ degrees. Gangtok, Delhi, Andorra and the Dead Sea have one arcsecond spacing in both axes. The Channel tiles have 1.5 arcseconds longitude and one arcsecond latitude. Native decoding uses the declared grid. [Raw native samples](glo30-native-samples.json) · [Distribution raster documentation](https://copernicus-dem-30m.s3.amazonaws.com/readme.html)

The independent TIFF decoder recovered the same 96 heights and their cell centres directly from the pinned source byte ranges. No height conversion or resampling was applied. At latitude 50.77°, the last western sample centre sits at −0.0004166666666667318° and the first eastern centre at 0°. Their separation is one native longitudinal step, and both elevations are 0 m. The aligned eastern Channel water-body mask identifies ocean at the sampled cells. The Gangtok editing, filling, height-error and water-body masks share the elevation grid. The height-error mask declares −32767 as nodata and reported 0.512–1.282 m for the sampled cells. That mask contains the publisher's estimates. The omitted Atlantic tile `N00_00_W030_00` returned HTTP 404, and no elevation was synthesized. The independent probe consumed 20,980,288 response-body bytes. [Object identities, masks, reference checks and transfer counts](live-provider-qualification.json)

The publisher's Gangtok XML identifies the metre-based vertical reference as `WGS 84 Geoid EGM08` for `COP-DEM_GLO-30-DGED`. The public DEM 2021 distribution was usable without an account or a paid service. Its licence PDF had SHA-256 `32049914c37f14e7d53b48d13d74a49e77c030236e2acc7a0df426f9344feba2`. The required source notice is “© DLR e.V. 2010-2014 and © Airbus Defence and Space GmbH 2014-2018 provided under COPERNICUS by the European Union and ESA; all rights reserved.” The licence requires corresponding attribution for adapted products. [Publisher tile metadata](https://copernicus-dem-30m.s3.amazonaws.com/Copernicus_DSM_COG_10_N27_00_E088_00_DEM/Copernicus_DSM_10_N27_00_E088_00.xml) · [Distribution licence](https://copernicus-dem-30m.s3.amazonaws.com/Copernicus_DSM_COG_10_N27_00_E088_00_DEM/INFO/eula_F.pdf) · [Copernicus citation guidance](https://dataspace.copernicus.eu/explore-data/data-collections/copernicus-contributing-missions/collections-description/COP-DEM)

**Disposition · Retain Skadi after completed qualification.** GLO-30 passed bounded access, metadata, processing and attribution checks. The trial establishes source extraction correctness and reported quality values. It offers no comparative survey-accuracy evidence or coverage benefit that justifies replacing the existing EGM96 path with an EGM2008 surface model and supporting its coverage exclusions and Float32 values in stored maps. Enhanced display and numeric elevation continue to use the existing Skadi path.

## C · Regional coverage and vector limits

The planner compares verified source reuse and remaining bytes, with deterministic ordering and at most 12 examined candidates. It preserves the single-source path when a cheaper pair's coherence cannot be known before spending the transfer allowance. A pair uses at most 64 MiB of input PBF and a bounded expanded object stream. Both inputs must identify the same positive sequence and timestamp on the same replication stream. Exactly identical objects deduplicate. Conflicting versions/content, explicit deletions, incompatible headers and unresolved references stop publication. Missing IDs cannot establish deletion. The full pair is assembled before clipping because a crossing way may have both endpoints outside the extraction rectangle.

The native fixture crossed longitude `0°` for the `[-0.2, -0.2, 0.2, 0.2]` rectangle and its 0.02° halo. Its source variants declared sequence `42` for one common synthetic stream. A conflicting fixture declared `43` and was refused. The original road endpoints were ±0.7° and the resulting road reached both ±0.22° outer edges. The full water relation survived across the seam and the existing native MVT/geometry gate admitted 220 tiles. The Delaware fixture establishes only a historical header. [Geometry trace](boundary-fixture.geojson) · [Fixture rendering](regional-boundary-fixture.png) · [Retained publisher header](retained-geofabrik-header.json)

The live audit used at most 65,536 bytes per initial PBF header. All five footprint unions cover their test rectangle and processing halo. Every pair had distinct publisher replication streams. Timestamp equality in four pairs did not make their dataset-scoped sequence numbers comparable. The two small pairs fit 64 MiB as published. Neither can be loaded as a pair under the production snapshot policy. Three pairs also exceeded the compressed-source limit.

| Live pair | Combined object bytes | Within 64 MiB | Replication sequences |
| --- | ---: | --- | --- |
| Guyana and Suriname | 37,159,088 | Yes | 1665 and 3938 |
| Suriname and French Guiana | 35,947,333 | Yes | 3938 and 4998 |
| Rwanda and Burundi | 116,083,178 | No | 3721 and 3628 |
| Djibouti and Somalia | 172,033,568 | No | 3720 and 4985 |
| Andorra and Catalonia | 278,858,552 | No | 4992 and 1891 |

The production planner selected the single Senegal and Gambia archive `senegal-and-gambia-261209.osm.pbf` for `[-15.630, 13.560, -15.583, 13.615]` near the Farafenni border crossing. The coherent source used 105,750,031 bytes, within both the 160 MiB qualification limit and the existing single-source cap. The native crop, classifier, MVT and geometry verifier admitted 157 tiles, including road and boundary bands. This is the bounded alternative where an acceptable combined source exists. A real pair needs publisher evidence that both extracts derive from one snapshot and fit the current resource bounds. [Object identities, header metadata, bounds and tile set digest](live-provider-qualification.json)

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

The live Sikkim source was `ESA_WorldCover_10m_2021_v200_N27E087_Map.tif`, strong ETag `"285e9a49ae74b6eb8b88508fafe3a6f8-11"`. GDAL verified EPSG:4326, a 36,000 × 36,000 grid at 1/12,000°, Byte categories and declared nodata `0`. The 473 × 449 native crop retained its geotransform exactly against a full-source crop and contained classes 10, 30, 40, 50, 60 and 80. This particular window contained zero nodata pixels. The source nodata declaration and the fixture's zero-class handling cover different evidence. The cold object transfer was **786,432 bytes**, down from one **88,835,880-byte** full reference (**99.11%** fewer application response-body bytes). The warm crop used zero publisher body bytes. Native crop bytes and final tile set commitments matched exactly. [Live raster identities, class counts, transforms and checksums](live-provider-qualification.json)

The fault tests exercise correct and malformed 206, ignored Range with HTTP 200, 416, missing and changed validators, redirect refusal, truncated or interrupted reads, corrupt cached blocks, cancellation and a local cache write failure. The last case uses a path that cannot hold a cache directory. The estimate includes plausible range-plus-full fallback transfer for an incomplete cache and identifies unknown sizes through the existing experience.

Complete offline windows are decoded from blocks bound to a retained object identity. The current estimate verifies the actual crop through the bundled tools so missing or corrupt blocks do not count as complete. Previously cached full TIFFs use their known filename and inspected grid, full-band decode and a recorded local SHA-256. Their original publisher validator remains unknown. Range blocks produced by earlier draft builds lack a reversible identity record. One successful online crop can reuse and associate those blocks if the current publisher validator and size match, after which the complete coverage is available offline. The focused tests verify byte-identical output and zero external requests across restart, legacy cache reuse, corrupt and missing blocks, and rejected damaged legacy TIFFs.

## E · Native numeric envelope

| Radius at 59.5°N, 10°E | Native grid | GTERR001 bytes |
| --- | ---: | ---: |
| 1 km | 131 × 69 | 18,340 |
| 5 km | 639 × 327 | 418,169 |
| 10 km | 1,275 × 651 | 1,660,314 |
| 20 km | 2,547 × 1,297 | 6,607,157 |

The 20 km fixture crossed both a source-tile seam and the old column boundary. Signed metre values and `−32768` nodata matched the source exactly. Browser interpolation around a separate synthetic 2,048-column seam was within 0.000001 m of the analytic result. Payload generation uses row reads and one compact output buffer. The unchanged 4,194,304-sample total governs coverage with the geographic halo, so supported radii depend on latitude. Before publishing a newer wide map, Command now checks the grid and pins the same GTERR001 bytes the browser consumes. Existing Format 1 and Format 2 packages, recorded terrain references and historical playback keep their formats and data. Newly exported wide grids require a Command version with expanded-dimension support. Earlier binaries with the 2,048-per-axis guard reject those grids. The layout, total sample budget and native spacing are preserved. The full numeric test peaked at 112,652 KiB RSS and 94,765,056 allocated fixture bytes, which includes the original HGT files, package round trip, SQLite and response pinning. [Raw numeric results](measurements.json)

## F · Regression and handoff

The initial standard run at `5ae6629` passed the map software and emulator jobs. The integrated job timed out in Android’s `SosTriggerParityTest.successNotPickedUpWithinTheWindowIsDroppedNotReplayedLater`. The targeted test passed locally. The isolated retry passed Android tests, lint and build, then failed `TestMarkdownLinksAndLayout` on the Command README link. The direct file link corrected the regression, and the test-tools race suite and vet passed locally. [Initial standard CI](https://github.com/suraj-singh12/gnss-android-tracking/actions/runs/48459852296) · [Initial integrated job](https://github.com/suraj-singh12/gnss-android-tracking/actions/runs/48459852296/job/148857185258) · [Isolated retry](https://github.com/suraj-singh12/gnss-android-tracking/actions/runs/48459852296/job/148866005383)

All four standard jobs passed at `7e45efc`. The integrated job completed the Go, protocol and documentation checks, Android tests, lint and debug build, durable synchronization, authenticated control and SOS load tests, Android-to-Command bridge, portable Command builds, browser and offline checks, and artifact revision verification. The standard DEM smoke job passed with its configured non-blocking warnings for the online radius and map cases. Its acquisition and offline restart checks passed. GitHub skipped the special provider qualification jobs, so this report reuses their existing results. [Final workflow](https://github.com/suraj-singh12/gnss-android-tracking/actions/runs/48464845478) · [Integrated job](https://github.com/suraj-singh12/gnss-android-tracking/actions/runs/48464845478/job/148874149744) · [Map software gate](https://github.com/suraj-singh12/gnss-android-tracking/actions/runs/48464845478/job/148874149585) · [Android emulator](https://github.com/suraj-singh12/gnss-android-tracking/actions/runs/48464845478/job/148874149752) · [DEM smoke job](https://github.com/suraj-singh12/gnss-android-tracking/actions/runs/48464845478/job/148874149219)

The operator accepted the qualified combined-source option and the observed limitation for independently published pairs. The shared-snapshot policy and resource limits still apply to every pair. Issue #114 remains gated on operator-reviewed integration of #113. [Issue #114](https://github.com/suraj-singh12/gnss-android-tracking/issues/114) · [Issue #115](https://github.com/suraj-singh12/gnss-android-tracking/issues/115)
