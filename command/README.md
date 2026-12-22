# Command

One Go application for macOS, Windows and Linux: LAN Protocol v1 receiver,
local SQLite, deterministic recording/track engine, and embedded offline dashboard.
Field operators need only the executable and a browser already on their laptop.
No Node, Python, Docker, external WebAssembly runtime or database service is needed.

## Custom-radius maps

Tracked in [#28](https://github.com/suraj-singh12/gnss-android-tracking/issues/28).

In **Maps & Layers → Get a Map**, choose a centre by exact WGS84 coordinates,
existing place search, or **Pick centre on current map**. Enter any finite positive
radius in metres or kilometres; the value is preserved. The old rectangle controls
remain an explicitly selected compatibility option. Preview is local and displays
an ellipsoidal WGS84 geodesic circle, centre, radius, conservative geographic/source
envelope, source tile count and resource bounds. The circle is not a Mercator pixel
circle. Before a plan exists the preview shows a labelled *Map preview* empty state;
a failed or unsupported plan shows its reason instead of a blank canvas. Longitude wraps at the antimeridian. A request reaching the poles or outside
Web Mercator coverage receives a specific refusal, without truncation.

### Get a Map experience (both map modes, #111)

The same Get a Map flow serves the default (legacy, Format 1) launch and the
`-enhanced-map` (Format 2) launch; only the acquisition pipeline behind it differs.

1. **Location.** Place search (Enter or **Search**) lists results as rows; choosing one
   sets the centre. Coordinates typed in the same field (`28.6139, 77.2090`,
   `28.6139° N, 77.2090° E`, `40.7128 N; 74.0060 W`) set it directly and never reach
   the search provider. Failures and empty results say so and offer coordinates.
2. **Geographic preview.** Changing the centre or radius redraws the planned geodesic
   boundary to scale on OpenStreetMap Standard tiles, fetched by the browser for the
   visible viewport only, with attribution and a "Preview only" label: the tiles are
   never stored, prefetched or part of the download ([OSMF Tile Usage
   Policy](https://operations.osmfoundation.org/policies/tiles/)). Launch with
   `-map-preview-tiles <https URL template>` to use another source, or
   `-map-preview-tiles ""` to turn the online preview off. Without internet (or with
   it off) the boundary stays on the grid with an explanation.
3. **One approval.** The size card shows the estimated total and its parts. Legacy
   (`/local/map-estimate`) adds the Overpass attempt for each area not yet on this
   Command (at most 20 MiB read per area), the regional extract downloaded when
   Overpass fails (only its remainder if part is kept), and unique uncached terrain
   sources at their observed average or the remaining bytes of a validator-bound
   partial. Because an Overpass attempt can be followed by the
   regional fallback in the same download, the figure is their sum. It is labelled an
   estimate, not a limit: Overpass usually sends far less and a Retry tries Overpass
   again. An estimate above 1 GB is not refused in legacy mode; the card says the
   download would stop at the limit. Enhanced (`/local/map-prepare-estimate`) shows
   the one-time preparation tools, regional extract, terrain and land cover not yet
   cached. **Download map · N MB** is the only
   approval: the dashboard sets the map's transfer allowance to the 1 GB per-map
   ceiling, so a download that needs more than estimated continues without another
   prompt and stops only at the hard limit. Disk admission, integrity checks and
   cancellation are unchanged.
4. **Progress.** One segmented bar from bytes the job ledger actually received:
   green done, orange active, grey waiting. Processing steps without byte counts show
   no percentage. Prior attempts stay in the cumulative total. A retained compressed
   prefix is shown separately as unverified, and verified local data shows as already
   on this Command.
5. **Completion** opens **My Maps** with *Map download finished* and the new map tagged
   **New**. The active map is not changed; selecting the new row uses it. Source voids
   or absent products are stated as a coverage limitation.
6. **Failure** stays on Get a Map with the plain cause, technical detail folded away and
   **Retry**. Retry continues the unchanged acquisition with the same approval: legacy
   reuses every completed chunk and resumes an interrupted regional extract; enhanced
   reuses the verified cache, resumes the extract and resumes the tools download.
   In both modes, elevation resumes if Skadi still serves the same representation.
   Changing the area discards the Retry. A legacy job keeps its partial row in My Maps
   until Retry completes it; nothing incomplete is reported as finished.

The terrain toggle is shown in legacy mode only; enhanced maps always include terrain
and land cover. Installing preparation tools never switches the mode.

### Vector-first delivery, Command-owned background work and recovery (#124)

Both Legacy and Enhanced modes prioritize delivering a verified, offline-usable basic
vector map before optional elevation, land cover or richer enrichment gates availability:

- **Command-owned background acquisition:** Legacy jobs run inside Command via
  `POST /local/maps/{id}/acquire`, `GET /local/maps/{id}/acquire-status`,
  `POST /local/maps/{id}/acquire-cancel` and `GET /local/map-acquisition-active`
  (with chunk-level compatibility retained). Enhanced jobs continue to run in Command
  via `/local/map-prepare*`. Closing or reloading the browser does not stop active work.
  The dashboard follows the active Command job in either mode first. A fresh
  dashboard with no active worker considers the latest job per enabled mode.
  It offers Resume for a paused job or Retry for a cancelled or recoverable
  failed job, preferring the more recent eligible job. A completion supersedes
  earlier attempts in its own mode only. On restart, Command rechecks interrupted Legacy vector
  coverage against saved chunks even if the last progress update was lost.
- **Durable restart recovery:** Active and failed job states are persisted in
  `offline_map_jobs`. On Command restart (`SweepPrepJobRows`), interrupted jobs are
  marked `paused` (`paused_on_restart: true`) with all verified outputs preserved; the
  dashboard reattaches and offers **Resume** / **Retry** under the same 1 GB cumulative
  transfer ledger.
- **Vector-first readiness & independent basic fallback:** In both modes, the first
  verified basic chunk makes **Open map** available. Partial readiness shows
  verified and planned counts. Subsequent commits update the open radius map
  without switching maps or moving the camera. In Legacy mode, terrain failures keep verified
  vectors usable. Retry skips every valid chunk. In Enhanced mode, Command prioritizes reusing
  any existing verified basic vector geography for the requested circle without overwriting
  saved maps; when regional data must download, or when regional catalog/planning, cached-source
  extraction or Enhanced preparation fails, Command runs a bounded, sequential (concurrency 1),
  spacing-compliant (10 s) Overpass basic-vector route (up to 25 chunks covering representative
  1, 5 and 10 km circles, 25 s per-chunk timeout, 6 min total cap) under the same cumulative
  1 GB transfer ledger. Partial chunk completion is labelled truthfully as partial basic
  coverage (`basic_coverage: "partial"` with ready/total counts) and kept distinct from
  Enhanced readiness (`enhanced_ready`). A larger plan such as the 49-chunk
  20 km Sikkim case remains outside the 25-chunk quick route. If the optional
  basic preview reaches the library quota, Command keeps committed areas and
  records `basic_preview_error`. Enhanced preparation continues under its own
  admission checks. Disk and database errors still stop preparation. Legacy and the
  regional path retain their own limits. Verified Enhanced MVT vectors publish atomically
  before terrain and land cover; optional terrain/land-cover failures preserve the published
  vector revision and allow stage-aware Retry without re-running vector extraction. Published
  revisions remain immutable so active operator views and historical pins keep their exact
  assets. My Maps shows one current row for new revisions owned by a preparation job.
  An independently saved Legacy map or import stays separate, even at the same location.
  Retry checks stored tile bytes and keeps valid products when another layer is damaged.
- **Truthful extraction diagnostics:** Native tool failures preserve exit status,
  termination reason, elapsed time, pack version, source SHA-256 and bounded stderr tail
  in expandable **Technical details**. Streaming crops compact large identifiers before
  native processing. Enhanced can combine up to three compatible regional extracts
  covering the full processing envelope within the shared 1 GB limit. A known gap or
  oversized plan is shown during estimation. Conflicting objects or snapshots stop
  publication and leave earlier verified coverage available.

Legacy reuses verified chunks and indexed sources, then tries bounded Overpass (OSM
ways only) and independent Skadi/HGT terrain. A valid empty OSM response is sparse
coverage. Missing `elements`, incomplete remarks, malformed geometry, timeouts and
HTTP errors are failures. After an upstream Overpass failure, Command looks for a
covering Geofabrik polygon. If none fits, two indexed extracts can cover a boundary
chunk when their footprints, actual extents and publication evidence agree. Gaps stay
visible. Other independent areas continue, and Retry targets missing or invalid areas.
Public providers have no SLA. HTTP 429/503 Retry-After extends the local cooldown; explicit
retry is required. Skadi retains the existing bounded three-attempt transient retry,
CRC/size checks and network/processing deadlines. Provider outages do not erase assets.

The existing SQLite `offline_maps` row owns the request. Additive
`offline_map_chunks` child rows contain validated GeoJSON and unchanged GTERR001
native crops; legacy `offline_terrain` maps/imports remain supported. Each 240-arc-second
chunk plus sample halo fits the existing 257² decoder. Regions may use more than four
source tiles; the four-tile bound applies only to an individual halo crop. Cells are
never upsampled. Source bounds, EGM96 datum, 1-arc-second native spacing, attribution,
hashes and actual transfer attempts remain in each saved DEM's metadata/evidence.
The horizontal CRS is WGS84; source resolution/accuracy varies and is not survey grade.
Retain OSM ODbL and the complete Skadi multi-source notice when redistributing.

Budgets are explicit: 2,048 plan chunks, 256 MiB total chunk assets, 20 MiB/100,000
coordinates per vector chunk, 257² samples per terrain crop, four verified full HGT
source files (about 99 MiB) in `<database>.map-cache`, up to four compressed
partial files (26 MiB each, with seven-day retention), and a 128 MiB free-disk reserve
plus 40 MiB working allowance before each acquisition. A large envelope exceeding
plan/DEM storage bounds is refused with the actual chunk count; there is no preset
radius substitution. Source transfer sizes are unknown until observed; the preview
shows per-chunk source-request upper bounds (including possible cache eviction), not invented sizes or ETAs. The disposable cache validates
SHA-256 and HGT byte count before reuse; validated map products remain in SQLite.
Keep the SQLite DB/backups private and on a writable local filesystem. Removing the
disposable source cache while Command is stopped cannot remove saved map products.

One network/decode/save task runs at a time. Network and raster work hold no receiver
mutex. Each SQLite asset/evidence update is a short atomic transaction with a five-second
context. Cancel aborts the active request; completed chunks remain usable. **Retry Missing** retries missing
work, including after restart or lost responses. Identical centre/radius requests
resolve to one deterministic saved-map identity. Selecting additional terrain products
updates that entry; validated native DEM samples are reused without provider calls. Completed chunks are immutable on
retry. An interrupted request is not labelled complete; a failed replacement cannot
replace earlier validated assets. A physical full disk may prevent even error evidence
from being saved; existing SQLite transactions retain earlier data.

**Save source & coverage manifest** exposes requested geometry separately from actual
vector/DEM chunk envelopes, errors, attempts, timestamps, bytes, source metadata and
valid/void cell counts. Cell counts include sampling halos and are not percentages
of the circle. No geographic percentage is invented from sparse OSM features or DEM
samples. Unsupported DEM latitude chunks remain explicit gaps while vectors operate.
Contours/hillshade require valid cell neighborhoods and successful browser processing;
the Layers controls and rendering warnings report their availability independently.
Source acquired does not prove that a product rendered successfully.

Offline reopening reads only stored assets. The same geographic renderer positions
vectors, DEM, contours, hillshade and original GNSS/SOS. Coverage outlines show the
requested circle and acquired/missing chunk envelopes. Adjacent visible DEM chunks
share contour levels and clip sampling halos at their authoritative core bounds.
Void neighborhoods stay transparent. Saved vectors load progressively across every
intersecting chunk, sharing a 100,000-coordinate viewport budget. Lines retain source
vertices with roughly one-pixel overview spacing; polygon rings remain exact. Features
that cannot fit a chunk's fair share are explicitly reported as deferred; zooming in
restores detail. A ninth intersecting chunk no longer blanks the entire map. DEM
processing retains an independent eight-grid bound and an explicit overview warning.
Changing the viewport cancels superseded local reads. Pan/zoom loads other stored chunks locally. Each raw chunk remains accessible
through `/local/maps/{id}/chunks/{key}?layer=vector` or `layer=terrain`; adding
`format=gterrain` to terrain exports the existing binary format. **Export Map** produces a standalone `.gmap.zip` for both custom-radius and legacy maps, including verified vectors, GTERR001 DEM, deterministic compatible terrain derivation, provenance and missing-layer disclosure. No recording package is created here.

### Automatic sources, transfer consent and recovery

The main Map & Layers dialog shows the active map/completeness and three choices:
**Get a Map**, **Import**, **My Maps**. Selecting the existing
Saved Maps selector activates the map. Retry Missing, Export and confirmed Delete
use that same selection. There is no Reuse button. Legacy rectangles/GeoJSON/DEM
and provider details remain in disclosures; the Layers toolbar keeps visibility
independent of availability. Selecting a partial map in My Maps uses its durably
committed data; **Stop download** stops the current request and retains every verified asset.

The logical-job transfer ledger is an additive `offline_map_transfers` child of the existing map library and
survives browser loss, retries and Command restart. It reserves at most 32 KiB
before each body read; a crash can conservatively overcharge one read. Measured
received body bytes and reserved/approved bytes are separate. These are application
response-body measurements, excluding protocol overhead and transport/socket
read-ahead; they are not a wire-level meter. Budgeted preparation uses HTTP/1, a
4 KiB HTTP read buffer and a requested 128 KiB socket receive buffer (OS effective
size/accounting can differ; Linux commonly doubles this to 256 KiB per connection), disables automatic decompression and connection reuse,
and avoids unaccounted HTTP/2 stream-window buffering. Native wire-level limits
remain part of field acceptance. Unverified redirects are refused. Regional latest-file redirects are limited to
two authenticated publisher download hosts with the same dataset path/identity
(or its dated snapshot); the same cumulative gate applies on every hop. No response
is drained past consent. The API still announces a **cumulative** required allowance
(HTTP 409) when a job's allowance is too small; the dashboard approves the 1 GB ceiling
once when the operator presses Download map, so it never needs to escalate. Unknown
lengths stop at the approved cap. Progress percentages weigh only parts with an
estimate and say when actual bytes exceed it; there is no ETA. Legacy online previews are limited to 5 MB; use the primary radius path for
larger approved acquisition. Subsequent legacy DEM uses the same saved-map ledger,
including its recorded vector source bytes. Source-attempt history retains the latest
64 records across retry/restart, with an explicit omitted-record count for older history.

Geofabrik discovery caches a hash/address-validated index for 24 hours. One regional
plan is attempted per unresolved chunk. Failures remain available for Retry Missing.
Approved regional retry resumes the verified catalog/publisher path without another
Overpass attempt or redundant allowance approval. Local Overpass cooldown is never
classified as an upstream failure that selects a regional fallback. Budgeted Overpass
uses a 45-second query budget and 70-second HTTP deadline to allow provider queueing;
legacy synchronous preview keeps its 20/25-second budgets.
Regional download is resumable: an interrupted extract keeps its received part
(`regional-<id>.partial`, with the publisher's validators) and Retry continues with
an HTTP Range request guarded by If-Range. Only a strong validator is used (RFC 9110
§13.1.5): a strong ETag, or, when the publisher sends no ETag, a Last-Modified at
least one second before the response Date. A weak ETag is never sent and makes the
prefix non-resumable. A changed publisher object restarts from zero. A 206 response
that does not continue the prefix exactly (start, total, length, URL or ETag) and an
HTTP 416 discard the partial file, so the next Retry downloads the object again. A transfer receiving nothing
for 90 seconds stops; the whole transfer is bounded at 55 minutes. Abandoned partial
files are removed after seven days. A non-success publisher response sets a one-minute
cooldown, extended by Retry-After. Overpass retains its ten-second cooldown; Skadi retains
three bounded attempts and its independent six-minute/processing limits. Chunk
requests have a 60-minute deadline (to fit a slow regional transfer; Stop cancels at
any time) and import indexing a ten-minute deadline. These extensions apply only
to local preparation routes, not GNSS ingestion. Regional transfer/indexing requires
3 GB free-space admission, at most 1 GB total source input, eight verified source
revisions and 512 MiB supported-way geometry. Full-source indexing retains its
five-million-node limit. Selected-area extraction instead uses bounded compact disk
partitions: 24 bytes/node, 512 MiB aggregate disk, 8 MiB/partition, at most 32 open
writers and 512 cached 3 KiB lookup pages (1.5 MiB). Sorting/lookup never loads the whole source
into RAM. Arbitrary node order, duplicates and original references are validated;
ways crossing the crop with both endpoints outside remain represented. Only intersecting
original way geometry is retained in SQLite, with distinct crop identity/coverage.
Feasible enclosing native cells support nearby verified reuse. Infeasible operations
remain errors rather than relaxed limits. A source is published only after both bounded passes validate
its nodes and selected-way references. Its checksum/revision and source scope remain
in the acquired chunks. Different source snapshots are disclosed per chunk, not
claimed as a coherent global OSM revision. Existing maps are never evicted.

### Import Map and standalone portability (format 1)

Import supports existing GeoJSON and terrain, local `.osm.pbf`, and `.gmap.zip`.
PBF offers **Selected area** or **Entire file · if feasible**. Initially, selected
area uses Get a Map's current centre/radius; explicit import edits are preserved.
**Use map centre** can instead choose the current geographic viewport. Full
coverage means the file's declared supported non-wrapping extent, bounded to 2,048
chunks; unsupported larger extents require a crop. The importer supports the same
tagged-way scope as Overpass, including sparse/dense nodes and referenced ways;
relations, routing, history/change PBF and unsupported compression are rejected or
explicitly outside its feature scope. It does not assert publisher completeness
from feature density. Validated source geometry and maps still use the existing
Command SQLite file. Full-source node batches yield the receiver writer every 256
rows; crop-node work uses disposable compact disk partitions outside that writer.
Coverage is admitted before indexing. Source manifests publish only after validation;
failed imports cannot replace saved geography. Temporary work older than the bounded
ten-minute job lifetime plus a one-minute grace is swept on subsequent preparation.
Verified HGT, catalog manifests and SQLite map assets are excluded from that cleanup.
Geographic extraction and progressive viewport loading use the existing GeoJSON
chunks and renderer.
PBF block sizes are bounded to 32 MiB encoded / 16 MiB expanded. Tagged ways
with fewer than two nodes cannot form lines/polygons: their present references
are still validated, and their omitted count/reason is retained in source provenance.
Large blocks yield individual way writes; each way remains capped at 100,000 nodes. Importing a local
file performs no network transfer. Verified indexed datasets are reused automatically.

The ZIP contains `manifest.json` with `format: GNSS-Command-map`, `version: 1`,
`name`, the canonical saved `map` request/coverage, `partial`, attribution/derivation
notes and `assets` (`path`, `sha256`, `bytes`, chunk/layer and original evidence).
Assets are `chunks/<key>.vector`, `chunks/<key>.terrain`, or legacy
`terrain.gterrain`; a legacy vector is embedded in `map`. Missing chunks/layers
remain missing. GTERR001 plus the compatible built-in Horn hillshade/marching-square
contour algorithms regenerate selected terrain locally. OSM ODbL and complete Skadi
attribution travel with the package. There are no source-cache regional datasets,
GNSS originals, recordings, credentials or phone controls in this format.

Import validates every declared entry/CRC/hash, version, geometry/terrain, canonical
plan and missing-layer disclosure before publication. It rejects traversal, symlinks,
duplicate/undeclared/missing entries, unsupported formats, oversized entries/archives
and bombs. Limits: 256 MiB expanded assets, 20 MiB per chunk, 2 MiB manifest. Staging
is local and bounded; failed publication rolls back atomically. Portable imports start a fresh 5 MB network allowance; they never inherit another
installation’s approval or charge its historical source bytes as new transfer.
Original source evidence remains provenance. Identical portable
imports resolve to the same map identity and cannot overwrite existing maps. Package
checksums establish byte integrity, **not creator authenticity**. This is operational
map portability; #38 owns frozen map revisions inside evidence recordings.

Issue #28 acceptance evidence is recorded in `docs/ui-acceptance.md`. Linux cross-builds
and synthetic browser surfaces are not native macOS/Windows or real-provider acceptance.


## Enhanced offline map rendering (controlled review)

Enhanced (`version=2`) `.gmap.zip` packages carry typed tile products (vector, DEM,
landcover, terrain). Their interactive rendering in the LIVE dashboard is restricted
to controlled review: launch Command with `-enhanced-map` to enable it. Without the
flag nothing changes — the legacy experience is byte-for-byte the default, and
enhanced packages can still be imported, exported and deleted but not activated.

With the flag, activating an enhanced map from the existing Maps dialog renders
vendored offline MapLibre cartography beneath the unchanged operational overlays
(positions, tracks, accuracy, SOS, selection, labels). The existing camera controls,
keyboard contract, zoom range, day/night appearance and legacy/blank modes are
unchanged; the Layers menu gains enhanced-labels (default on) and hillshade switches
only while an enhanced map is active. All tiles, fonts and logic are embedded or
served from the same loopback origin — no network access occurs. Incomplete
coverage, tile loading and WebGL failure are disclosed in the existing status
surface; WebGL failure falls back to the exact legacy blank-canvas experience.

Recordings made while the enhanced map is active reconstruct the recorded
cartography in playback and Travel Back: frames pin the immutable map revision
and carry the exact style evidence, camera and bounded availability record, so
playback re-renders the real interactive map beneath the frozen operational
evidence. Geography that was unavailable during capture stays absent in playback
even when tiles exist locally; deletion of a referenced map revision is refused
while any recording or Travel Back session references it. Legacy recordings
replay exactly as before.

## Build and run

Development uses Go 1.26.12, pinned in command/go.mod. From `command`:

```sh
go build -o party-tracker ./cmd/party-tracker
./party-tracker
```

On Windows build/run `party-tracker.exe`. Open `http://127.0.0.1:8081` on the laptop.
Phones POST to `http://<laptop-LAN-address>:8080/api/v1/messages`. Allow that port
in the laptop firewall on the trusted field LAN. Use flags to change either bind:

```sh
./party-tracker -ingest-listen :8080 -dashboard-listen 127.0.0.1:8081 -db /path/to/command.sqlite
```

### macOS: letting phones reach Command

Phones connect to the laptop on TCP port 8080. The dashboard on 8081 stays on
loopback and is never exposed. Keep the macOS firewall on; allow only Command.

1. **Allow incoming connections.** When the macOS firewall is on, the first
   launch shows "Do you want the application … to accept incoming network
   connections?". Choose **Allow**. If you chose Deny earlier, open System
   Settings → Network → Firewall → Options, find the Command binary and set it
   to **Allow incoming connections** (add it with **+** if it is not listed).
   **Block all incoming connections** must be off, because it overrides
   per-app permission. A replaced or rebuilt binary is a new application to
   macOS and can be asked about again; remove the old entry and allow the new
   one.
2. **Find the LAN address.** System Settings → Wi-Fi → Details shows the IP
   address, or run `ipconfig getifaddr en0` (Wi-Fi is usually `en0`). The
   phone's Command base URL is `http://<that address>:8080`, for example
   `http://192.168.1.10:8080`. The address can change when the laptop rejoins
   the network; check it again after a router or hotspot change.
3. **Check Command, then the network.**
   - On the laptop: `curl -i http://127.0.0.1:8080/api/v1/messages`. A
     `405` reply with `"error":"method_not_allowed"` means Command is
     listening.
   - On the phone, in its browser, open
     `http://<laptop address>:8080/api/v1/messages`. The same JSON reply
     (`"message":"use POST"`) means the Wi-Fi path and the firewall are fine.

| Symptom | Where the fault is |
| --- | --- |
| Laptop `curl` fails, or Command exits with "address already in use" | Command is not listening. Another program may hold the port: `lsof -nP -iTCP:8080 -sTCP:LISTEN`. Stop it or start Command with `-ingest-listen :<other port>` and use that port on the phones. |
| Laptop `curl` works, phone browser times out or cannot connect | Network or firewall. Confirm both are on the same Wi-Fi (not a guest network, which often blocks device-to-device traffic), no VPN is active on either device, the firewall entry for Command says Allow, and the address is current. |
| Phone browser shows the JSON reply, but the app reports send failures | The app configuration, not the network. Check the base URL in the app: `http://`, the LAN address, port 8080, and no path, localhost or dashboard port. |
| The app sends, but its reports are rejected | Command received them. The rejection reason is shown in Command's access evidence. |

`-db` defaults to `os.UserConfigDir()/party-tracker/command.sqlite`, so paths follow
OS conventions. The dashboard/control listener defaults to loopback. The LAN
listener exposes only phone ingestion. V1 assumes a trusted isolated LAN, with no
phone authentication or TLS; keep controls local. All assets are embedded and
make no internet requests. Normal operation needs no shell scripts.

SQLite driver: **github.com/ncruces/go-sqlite3 v0.28.0**, with its embedded SQLite
WebAssembly binary and pure-Go wazero runtime. Everything is inside the executable;
CGO and installed native libraries are unnecessary. This dependency is pinned in
`go.mod`/`go.sum`. The original modernc download was inaccessible in the validation
environment; the selected driver passed native tests and the documented build matrix.

## Persistence and responsibilities

`internal/core/protocol.go` validates Protocol v1 and its authorized optional native-history metadata, including required nullable
fields, duplicate keys, actual integers, ranges and additive-field compatibility.
Exact wire-key selection precedes typed decoding, so case-variant additive fields
cannot shadow known fields. Canonical known content defines retry equality, including numeric spelling
normalization; original wire bytes are retained separately. SQLite uniqueness covers
both `(device_id,message_id)` and `(device_id,sequence)`. WAL + `synchronous=FULL`
commits original raw content, identity, first receipt, device/contact state and pending projection work before ACK. Conflicts never overwrite. Duplicate ACKs return the original
receipt and current desired config; retries update last contact but add no track edge.

SQLite retains immutable raw envelope/wire data, identity indexes, configuration,
recording windows and field evidence. Atomic individual/batch ingestion commits raw
and projection work before ACK. Projection failure does not revoke receipt. A separate
worker resumes accepted-anchor checkpoints, revisits affected suffixes after late
history and regenerates caches after restart. Policy edits reprocess the full current
recording. Pending/error indicators prevent a failed projection appearing synchronized.

Live measurement ordering uses `(observed_at,envelope_sequence,message_id)`; health, labels
and config echoes use `(captured_at,sequence,message_id)`. Status without a fix
preserves the location. A newer poor/stale measurement is labelled honestly as such.
Live source quality/freshness is independent of recording movement/speed/window
acceptance; a fresh marker appears even with no recording or incomplete backlog.
Poor accuracy, stale-at-capture and clock anomalies remain explicitly unavailable. Location age includes elapsed wall time and capture age; backlog is never fresh just
because it arrived now. Device colours/line styles are assigned once and persisted,
independent of health (palette/styles cycle for arbitrary device counts).

Desired config has a persisted authority UUID and monotonic per-device version.
Set and explicit-null Clear each increment version. ACK always carries the current
complete snapshot. Convergence compares all desired fields with the newest captured
Android echo. Delivery/application may wait until the next request/ACK exchange.

## Concrete quality policy (revision 1 defaults)

| Setting                                       | Default   |
| --------------------------------------------- | --------- |
| Minimum forward / backward movement floors    | 2 m / 2 m |
| Maximum horizontal accuracy                   | 25 m      |
| Maximum fix age at capture                    | 30 s      |
| UTC versus monotonic capture-age tolerance    | 5 s       |
| Maximum uncertainty-adjusted horizontal speed | 12 m/s    |
| Maximum time gap from last accepted point     | 120 s     |
| Uncertainty multiplier                        | 1         |

Unknown accuracy is invalid for track derivation. A fix is clock-anomalous if
`abs((captured_at-observed_at)-fix_age_ms/1000) > clock_tolerance_s`. Captures more
than the tolerance into the future relative to original receipt are also invalid.
Backlog duration alone never invalidates historical freshness.

Each candidate compares with the **last accepted** point. Implausible speed means
`max(0, geographic_displacement - accuracy_previous - accuracy_candidate) / dt`
exceeds the speed limit. Reported GNSS speed/bearing are telemetry, not authority.
A quality rejection keeps the credible anchor for subsequent speed checks, then
opens a reasoned subsegment at the next credible point. A gap greater than 120 s
also opens a subsegment. Neither case adds a distance connector. Consequently the
policy conservatively undercounts movement through unknown/invalid intervals.

Significant displacement must be at least
`max(direction_floor, uncertainty_multiplier * hypot(previous_accuracy, candidate_accuracy))`.
For two 3 m accuracy fixes, the effective floor is about 4.24 m, not 2 m.
Direction is the displacement from oldest to newest in a rolling window of up to
four accepted points, established after three accepted points and a net displacement
at least the larger floor. The cosine of the candidate/recent geographic heading difference
above 0.5 is forward; below
-0.5 is backward. Otherwise/no established direction uses the larger floor.
This only selects a movement floor; turns, lateral geometry and reversals remain
free. Direction resets at subsegment boundaries; no smoothing or invented positions.

Settings are explicit in the secondary dashboard form and local API, validated as
finite positive values up to 86400 (uncertainty multiplier must be at least 1).
An explicit quality edit rebuilds the **full current recording** from retained raw
observations under a new revision. It updates closed and active windows; Start/Stop/
Resume boundaries remain. Existing policy-only windows are merged on that edit.
This intentionally replaces the former frozen-window policy after Issue #4 field
acceptance findings; it does not resurrect cleared recordings. Decisions record rejection
reasons and revision; accepted points include segment UUID, boundary reason and
unrounded cumulative distance. Subsegment UUIDs are deterministically generated by
Command from its window/device/first-candidate ownership, never supplied by Android.

## Recording and drawing

Start creates a Command UUID recording and half-open observation-time window.
Stop closes `[start,stop)` but continues ingestion and live status. Backlog measured
inside that closed window still rebuilds it. Resume opens a new window in the same
recording, adding its distances without a connector. Devices join dynamically;
first accepted points add zero. Clear requires explicit UI confirmation and retires
the current recording, dropping derived results while preserving raw/device/config
state. Retired windows never participate in rebuilds or later recordings.
Only location messages enter tracks; SOS fixes remain alert telemetry and never enter tracks.

Distance is horizontal haversine with radius **6,371,008.8 m**, wrapped longitude
deltas, no altitude component and no edge rounding. The backend retains its original local metric projection for derived views. The
Issue #6 renderer projects original WGS84 coordinates to Web Mercator for both blank
and offline GeoJSON modes, north up. Pan/zoom persists through polling; Fit/Focus
are explicit actions. Projection never influences acceptance or travelled distance.
See [map format and alignment inspection](../docs/design-system.md).

The canvas dominates the page. Dynamic device cards show totals, independent contact
and GNSS conditions, last seen, location age, battery and reporting/config state.
Show/hide affects lines, markers and labels only. Display-dot interval (10..86400 s,
multiples of 10) selects first point then the first actual point crossing each elapsed
bucket; it never interpolates or changes lines/storage/distance. Point hover and
keyboard focus show device label, local time with timezone, cumulative distance and
accuracy. Polling is every 2 s; reconnect errors are visible. No frontend build step.

Contact policy uses the latest reported **effective** interval `I`: healthy through
`2*I+5 s`, delayed thereafter, contact lost after `4*I+10 s`. Wi-Fi telemetry does
not determine contact health. GNSS has its own quality/age indication.

## Local dashboard API

### Appearance, header, About and recording

The workspace follows the approved Command V5.14 layout (#66). The header holds the
identity, the mode picker, Maps / Records / Tools, Day/Night and SOS. The Parties panel
(search; All / Online / Attention), map, Details inspector and bottom rail sit below it.
Recording controls appear in Record mode, and in LIVE whenever a recording exists.
Panels become drawers at ≤1190 px (Details) and ≤800 px (Parties). The SOS audio switch
is in **SOS emergencies** (Tools → SOS sound opens it). Records, Tools, Maps & Layers,
SOS emergencies, Event history and Phone controls open as centred V5.14 windows with
tabs, a subtitle and a footer. The Day/Night control is an SVG sun/crescent icon, not a
text glyph.

Day/Night persists per browser. The header's **Command Connected/Disconnected** is
browser-to-local-server contact; **connected/total Parties** uses existing Android
contact policy. About identifies **Lt Suraj Singh**, **surajsingh5092@gmail.com**;
opening it never silences outstanding SOS. Start opens **Start Recording from**,
default **Current Time** on every opening. Confirm uses `from_now` or
`from_beginning`; Cancel/Escape is a no-op. From Beginning selects all retained
source sessions and works before any phone has connected; it does **not** require
`recording_session_available`. Server validation/errors remain authoritative.
Pause/Resume retains gap-safe recording distance; final Stop and immutable Save follow #27.

### Automatic terrain preparation and provider boundary

The current automatic provider is [AWS Open Data Terrain Tiles](https://registry.opendata.aws/terrain-tiles/)
(Mapzen/Tilezen), not Copernicus/OpenTopography. Public unsigned HTTPS GET requires
no AWS account, API key or paid subscription. Endpoint:
`https://elevation-tiles-prod.s3.amazonaws.com/skadi/{N|S}{lat}/{N|S}{lat}{E|W}{lon}.hgt.gz`.
This is tile-bounded acquisition: Command obtains only intersecting 1° tiles plus a
one-sample processing border (maximum four), then reuses the HGT crop/renderer.
The provider has no documented app-specific quota or availability SLA. HTTP
403/404/429/5xx, missing tiles and outages remain possible; there is no background
poller. Each tile has at most three attempts for transient transport failures and
HTTP 408/429/500/502/503/504. Backoff is 1 then 2 seconds; longer `Retry-After` up to
30 seconds is respected. Longer/invalid cooldowns stop automatic retries. Permanent
403/404/401/400, coverage, invalid gzip/CRC and invalid elevation errors are not
retried. TCP/TLS budgets are 10 seconds each, response headers 20 seconds, body
idle time 90 seconds and overall terrain acquisition 30 minutes. In-memory
decoding/cropping has a ten-second processing limit, SQLite save five seconds.
The extended response deadline applies only to terrain downloads; OSM, ingestion,
GNSS, SOS and recording deadlines are unchanged. Cancel aborts the actual request.
Compressed input is capped at 26 MiB and decoded input at 25,934,402 bytes; gzip CRC
is verified after a complete transfer, independently of network error reporting.

### Map & Layers workflow and download evidence

**Current Map** shows selection/layers and offers Blank Canvas. Display-dot interval,
Use All Observations, opacity, CRS/coverage and attribution remain in **Display &
geographic details**. **Download Map** follows Location → Area → Terrain → Preview →
Download: place search or exact centre coordinates, 500 m / 1 km / custom dimensions,
three optional terrain components, bounded OSM preview, then one save action.
**Saved Maps** lists selection, coverage and downloaded components. Import/manage
retains GeoJSON import/export/delete; terrain tools retain online retry, local HGT
or .gterrain import, preparation and export. Toolbar **Layers** changes visibility
only and shows not downloaded / downloaded hidden / downloaded visible, offline.

Download progress reports connecting, actual received bytes/time, processing,
saving and ready (no guessed percentage). Vectors save before terrain. Failures and
Cancel retain existing vectors/terrain and never create duplicate vectors on retry.
A complete validated acquisition that fails to save is kept in memory for up to
15 minutes, so a storage retry does not repeat it. Rendering retries reuse the
saved grid; quitting Command clears the unsaved bounded cache.

Open **Download diagnostics** to Copy diagnostics or Export download report without
developer tools. Reports include source revision, provider/dataset, centre/bounds/
metre dimensions, components, each attempt, observable connection/first-byte timing,
status/bytes, transfer, gzip decoding, terrain processing, SQLite save, elapsed time,
failure stage and outcome. `null` means unavailable, not zero. Browser generation
time/warnings are appended to the on-screen export when measured. The latest 20
backend reports persist in the existing field-evidence journal, including Cancel;
reopening a saved map restores its latest report. Existing diagnostics export also
includes these events. No authorization headers, keys or provider response bodies
are recorded. Connection time includes connection-pool/proxy/TLS establishment
where observable, not an asserted physical link measurement.

Mac field verification: enter **27.3739, 88.7618**, select **1 × 1 km** and all three
terrain options, Preview then Download. If it fails, export that map's download
report, including the attempt/stage timings. The previously verified defect was
misclassification of network read deadlines as corrupt gzip; the operator's slow
network/provider cause remains unverified. Codex Cloud provider CONNECT HTTP 403
is a separate access-policy blocker, not reproduction of the field timeout.

Both Get a Map modes stage compressed Skadi bytes on disk. The body idle
watchdog resets when bytes arrive. Enhanced preparation retains its own job deadline.
Retry reuses a prefix only when its URL, representation validator and exact range
match. A full response starts a replacement from zero and every read stays in the
original allowance. The complete gzip and native HGT shape must validate before
publishing a source for reuse. A 5 km acquisition can span nine local processing
areas yet need only one source, as at **27.37681, 88.77247**.

[Skadi format](https://github.com/tilezen/joerd/blob/master/docs/formats.md):
WGS84/EPSG:4326, EGM96 integer metre heights, north-first rows, big-endian int16,
−32768 voids, gzip-compressed 3601² grid. Native 1 arc-second spacing is ~31 m N/S
(E/W narrows with latitude); [composite source resolution/accuracy varies](https://github.com/tilezen/joerd/blob/master/docs/data-sources.md).
Grid spacing is not surveyed accuracy or uniform bare-earth detail. No voids are
fabricated; an adjacent valid seam sample at the same geographic node may be used.
Automatic coverage is conservatively limited to 56°S–60°N. Legacy rectangle requests do not cross the antimeridian; custom-radius requests split it into geographic chunks.
Cross-tile stitching is supported automatically, not by manual multi-file upload.
A 500 m area still downloads full source tiles: the verified Mussoorie tile is
18,131,689 compressed bytes / 25,934,402 decoded bytes. Full tiles are not persisted.

The composite is **not** labelled wholly public domain. Its complete multi-source
[attribution/terms notice](https://github.com/tilezen/joerd/blob/master/docs/attribution.md),
provider, UTC acquisition timestamp, exact tile URLs and decoded SHA-256 hashes
are retained in terrain metadata/export and shown in Layers. Retain these notices
when redistributing. No EGM2008 conversion, mandatory credentials or paid dependency.

For the legacy rectangle option, select a location/coordinate **centre**, default 500×500 m, choose optional terrain,
Preview, then Download for Offline Use. Vectors commit first, independently of DEM
success. A terrain failure warns and retains vectors and any previous terrain.
Select that saved map, open **Acquire or import terrain for this saved map**, select
components and press **Download / retry selected terrain**; no duplicate vector map
is created. No manual HGT is needed. Unchecked terrain makes no DEM request.
Local HGT/`.gterrain` import remains available for legacy single-grid maps. Loopback-only same-origin JSON
`POST /local/maps/{id}/terrain-download` takes `components`; bounds come from the
saved map. Network I/O never holds the Store lock. Storage/schema/GTERR001 remain
compatible; optional provenance metadata is additive. The previous format limits
and independent OFF/ON layer behavior below are unchanged.

`dem-offline-acceptance.cjs` uses actual OSM and Skadi acquisition through the UI,
compares every saved node with independently decoded raw HGT, verifies rendered
hillshade pixel centres, contour geographic coordinates and pointer elevations,
then restarts Command with a dead provider proxy and blocks browser external requests.
A failed offline retry must retain byte-identical terrain. JSON/screenshots are
separate real-provider evidence, not fixture or survey/physical field acceptance.

#### Historical provider investigation (superseded by Skadi above)

Tracked in [PR #18](https://github.com/suraj-singh12/gnss-android-tracking/pull/18).

[Copernicus GLO-30 public](https://registry.opendata.aws/copernicus-dem/) supplies
30 m Cloud Optimized GeoTIFF tiles, no AWS account, under its
[licence](https://dataspace.copernicus.eu/explore-data/data-collections/copernicus-contributing-missions/collections-description/COP-DEM).
It is a surface model (including buildings/vegetation), EGM2008; public coverage has
exclusions. The bucket is not this app's small-area extraction API. OpenTopography
is a subset-service candidate, but eligibility, authentication/quotas/payment were
not verified. Actual endpoint requests here failed **proxy CONNECT HTTP 403**.
**At that baseline, automatic DEM acquisition was not implemented**. No credential, paid
service, unsupported COG decoder or terrain data was fabricated. CI separately
records reachability; a HEAD response is not successful DEM extraction.

The [official Copernicus licence/citation guidance](https://dataspace.copernicus.eu/explore-data/data-collections/copernicus-contributing-missions/collections-description/COP-DEM)
requires source notices for distribution and adapted products; it is not public
domain. A future GLO-30 adapter must retain that notice and EGM2008 metadata rather
than relabelling heights as the EGM96 supported by the current HGT path.

#### Enhanced preparation source and elevation limits (#113)

Enhanced preparation keeps Mapzen Skadi's composite EGM96 data. The bounded
GLO-30 qualification verified native access to EGM2008 surface heights and matched
96 source samples with an independent decoder. The sampled coverage, processing
and quality metadata did not establish a benefit that justifies changing the datum
and elevation path. [Provider qualification](../evidence/issue-113/REPORT.md)

The enhanced planner compares verified reusable Geofabrik sources and tests the footprint
against the map rectangle with a 0.02° halo. Two bounded extracts can be used
when their actual footprints and bounds cover the whole area, the headers
identify the same replication stream/sequence/time and object and reference
validation succeeds. Large or incompatible regional inputs can still prevent
preparation. The regional path remains independent of Overpass. The legacy
ways-only Overpass output does not meet the enhanced feature requirements.

WorldCover uses a 0.01° processing halo plus two native pixels and acquires
version-validated ranges when available. The bounded full-object fallback uses
the original map allowance. Classes are processed as categorical values and the
local crop retains native source pixels, georeferencing and nodata. The download
estimate includes potential fallback bytes. A complete cache can supply the
requested window and its estimate offline. Command checks the retained object
identity and every compressed block needed by the native crop. Older full-source
TIFFs are checked against the expected grid and decoded before their local
SHA-256 is recorded. Their provenance identifies a legacy local file with no
verified publisher version. Incomplete or corrupted cache coverage requires
bounded publisher acquisition. Provider sizes that cannot be estimated use the
existing unknown-estimate experience.

Enhanced preparation and estimate-time native validation share a single heavy
work slot. Native tools run with bounded diagnostics, memory and scratch space.
Stop and clean shutdown release the native process tree before the database
closes. A selected moving regional source is conditionally checked after 24
hours during the requested map action. Verified cached data remains reusable
when the check is unavailable. Equivalent preparations return the existing
saved map and record each successful operation in field evidence. See the
operational, cache and compatibility results. [Preparation reliability report](../evidence/issue-114/REPORT.md)

GTERR001 still stores a signed 16-bit integer metre per native one-arcsecond
sample, with `−32768` marking a void. The maximum remains 4,194,304 samples and
the same file-byte limit, including the one-sample numeric halo. A rectangular
grid can now exceed 2,048 columns or rows within that total. Unsupported sizes
fail explicitly when the elevation source is available. The shipped enhanced
reader and Format 2 validator accept existing grids. Earlier Command versions
with a fixed 2,048-per-axis guard will reject new grids beyond that axis limit.
The current reader and package round trip were tested at 2,547 × 1,297 samples
for a synthetic 20 km-radius request at 59.5°N. Refer to the qualification
report for coverage, precision, acquisition measurements and remaining gates.
[Issue #113 evidence](../evidence/issue-113/REPORT.md)

Supported fallback: operator-supplied **uncompressed SRTM HGT**, square 1201×1201
(3 arc sec, ~93 m north–south) or 3601×3601 (1 arc sec, ~31 m) signed int16 big-endian
metres. Filename `N28E077.hgt` is the southwest tile corner; first row is north.
WGS84 / EGM96; −32768 marks void. See [USGS specifications](https://www.usgs.gov/centers/eros/science/usgs-eros-archive-digital-elevation-shuttle-radar-topography-mission-srtm).
Obtain licensed real data separately through supported provider access; imported
provenance is operator-supplied, not authenticated. Heights estimate radar terrain/
surface, not receiver GNSS altitude or surveyed ground. Compressed/rectangular HGT,
cross-tile mosaics, GeoTIFF/DTED/NetCDF and arbitrary images are unsupported.
Extremely complex contours stop at a bounded segment limit with an explicit disabled
Contours control; the saved DEM, hillshade/elevation and export remain available.
Use a smaller map area rather than treating omitted contours as surveyed evidence.
Retain the original SRTM dataset citation and distributor terms when sharing a map.
[USGS copyright policy](https://www.usgs.gov/information-policies-and-instructions/copyrights-and-credits)
permits free use of USGS-produced public-domain data but does not waive rights in
third-party material; the importer cannot certify an arbitrary supplied file's licence.

Download an offline map still defaults to centre-based **500×500 m** OSM vectors,
optional 1 km or 100–2000 m custom bounds. Preview displays W/S/E/N requested bounds;
whole intersecting ways may extend outside. Existing natural/land-use features remain.
At the PR #18 baseline, optional terrain used one covering local HGT file. The
automatic path now described above requires no file. Local import remains under
**Acquire or import terrain for this saved map**. Validation/storage failures retain saved vectors
and earlier terrain. After a lost response, reopen the saved map to inspect its
persisted result; a network error cannot promise that a committed save was rolled back.

One cropped grid with one sample border is stored per map in additive
`offline_terrain`, in the **existing SQLite DB**. Old IDs/vector bytes and all tracking
data remain. Full tiles are not retained. Limits: one serialized preparation, HGT
25,934,402 bytes, JSON body 36 MiB, grid 257×257, metadata 8 KiB, package 1 MiB,
terrain library 16 MiB; existing vector limits 64 maps/256 MiB. Delete selected map
removes its terrain, not GNSS/recordings/SOS.

**Layers**, beside Focus selected, distinguishes unavailable/disabled, prepared OFF
and visible ON. Preparation resets visibility OFF; preferences persist per map/browser.
Toggling uses local data only, preserving view/selection. Stacking: Horn 3×3 NW/45°
hillshade; vectors; marching-square contours; history/provisional tracks; live markers;
SOS/controls. Voids remain transparent. Contour intervals follow relief/source spacing
with 1/2/5 rounding (minimum 5 m at 1 arc sec, 10 m at 3); at most 16,384 segments.
Contours are interpolated, not survey-grade. Elevation ON gives rounded metre
estimates at pointer/point inspection, with datum/spacing and unavailable/coverage
status. Bilinear interpolation does not fill nodata. No DEM affects GNSS or distance.

GeoJSON export remains unchanged, **excluding terrain**. **Save terrain file** exports
`.gterrain`: `GTERR001`, big-endian uint32 JSON metadata length, metadata without
raster values, then big-endian int16 samples (−32768 void). Re-import for a saved map
within that coverage; component flags/georeference/spacing/source/datum survive.
Visibility is separate. Export both files for portability. Raster is not GeoJSON.

Loopback-only local controls: `GET /local/maps/{id}/terrain`,
`GET /local/maps/{id}/terrain-file`, `POST /local/maps/{id}/terrain` (filename,
base64 data, selected components), `POST /local/maps/{id}/delete`. Same-origin JSON,
bounds/storage validation apply. None is available on phone ingestion.

Offline acceptance: prepare genuine DEM, stop Command, disconnect internet, restart
the same DB, select/toggle layers, inspect known coordinates in both themes. Fixtures
prove processing/storage/alignment contracts, **not provider extraction or surveyed
alignment**. Existing OSM provider availability remains an external dependency.

Loopback listener only by default; no CORS. Mutations require JSON and same-origin
browser requests. These are Command-local controls, never a second phone protocol.

| Endpoint                             | Purpose                                                                                                                                                                      |
| ------------------------------------ | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `GET /local/state?dot_interval_s=30` | Current recording, devices and projected geographic points                                                                                                                   |
| `POST /local/recording`              | Owner token/epoch headers; `action`: `start`, `pause`, `resume`, `stop`, `discard`; `mode`: `from_now` / `from_beginning` on Start. Discard requires confirmation; `clear` is its legacy API alias. See Recording foundation below for browser proof and snapshots. |
| `POST /local/override`               | `{ "device_id": UUID, "reporting_interval_override_s": 30 / null }`                                                                                                          |
| `POST /local/quality`                | Complete quality snapshot using the field names in `GET /local/state`                                                                                                        |

## Validation and boundaries

```sh
go test ./...
go vet ./...
go test -race ./...
CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 go build -o /tmp/party-tracker-darwin ./cmd/party-tracker
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -o /tmp/party-tracker.exe ./cmd/party-tracker
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o /tmp/party-tracker-linux ./cmd/party-tracker
```

Tests use temporary SQLite files, restart them, and invoke the real phone simulator
against in-process HTTP listeners. Also run `go test ./...` and `go vet ./...` from
`test-tools` for frozen contract and simulator checks. No binaries belong in git.

Limitations: retained raw data, derived arrays and full evidence export favor correctness over
large-history performance; long-duration field capacity is not yet established.
The Web Mercator display targets local areas; polar coordinates are clamped and
antimeridian-spanning offline datasets require splitting before import.
Cross-build success does not prove physical execution on macOS/Windows. The
[automated Android integration](../test-tools/integration/README.md) proves
application boundaries; [physical LAN acceptance](../android/DEVICE-ACCEPTANCE.md)
remains required. Issue #6 supplies the workspace and offline GeoJSON maps.
CI publishes unsigned Command binaries with each release; installers and production
signing remain separate. Issue #5 SOS behavior is documented below.
The Issue #4 Protocol v1 amendment permits reporting intervals of 5–86400 s in
5-second steps (default 10 s); Android/Command responsibilities are unchanged.

## Field evidence

Tracked in [#4](https://github.com/suraj-singh12/gnss-android-tracking/issues/4).

Use **Export diagnostics** on the local dashboard after testing (also
`GET /local/field-report`). It downloads one `gnss-field-report-<UTC>.zip` with
`manifest.json` and `field-report.json`; no external tooling is required. Export
is read-only, does not stop ingestion/recording, and is absent from the LAN phone
listener. Save this together with Android's **Export diagnostics** ZIP. No live
packet counting, stopwatch, SQLite inspection or failure-time ADB is required.

SQLite `raw` remains the unique-envelope truth; `field_evidence` adds transactionally
ordered metadata for stored/identical retry/conflicting attempts, offered ACK config,
pre/post live observation time, point count/distance, database-open boundaries,
configuration requests and recording/policy operations. Operation snapshots retain
recording IDs, windows/policies, accepted point identities/times/segments, participation
and distances before/after Discard (legacy Clear). Resume after Pause remains the same recording with another
window. Closed windows can reconcile late backlog; operation snapshots describe
what was known at that operation, while current recording evidence is reconciled.
Raw rows are not duplicated; evidence persists with the same DB through restart.
Existing DBs migrate additively; old raw rows count, but historical retry/operation
metadata is unavailable before recorder installation (explicitly marked legacy).
Evidence is retained with the operational DB, without automatic deletion/rotation.
Back up the DB while stopped; save each exported ZIP. Very large-history export
capacity remains Issue #7.

Counters mean: **Reports received** = unique raw envelopes; **Raw fixes** = distinct
per-device `observed_at` timestamps, matching the engine's repeated-observation
identity (not proof of valid GNSS); **Useful points** = current recording's accepted
points before display-dot filtering. Clear removes current useful points, not reports,
raw fixes, devices, configuration or persisted operation evidence.

Cadence uses median of up to seven positive unique **current-like receipt** gaps,
with at least three gaps required. A capture within the configured clock tolerance
of receipt is current-like; older captures are delayed/backlog, future captures
beyond tolerance are clock-anomalous. The receipt-time classification/tolerance are
persisted so later quality-policy changes do not reinterpret prior evidence.
Config/effective-interval changes and long
receipt gaps reset the sample window. These classes assume reasonably correct phone
and laptop clocks; they are timing evidence, not proof of physical Wi-Fi state.
Duplicate retries and delayed packets never enter live cadence. Receipt chronology follows durable commit ordinals (including equal or backwards
wall times), with the original HTTP ingress UTC retained separately. Legacy rows
have no arrival ordinal and cannot certify reconnect ordering. Receipt-gap recovery
includes first capture/observation time and subsequent older backlog identities;
ongoing gaps retain the last unique receipt and threshold boundary. Duplicate
attempt chronology remains available to distinguish contact from unique-report gaps.
Command never claims an exact Android queue depth.

Assessments are conservative and include evidence/reasons: current-first PASS requires a current-like first capture **and a fresh quality-valid
GNSS observation at receipt**. Fresh status alone is INCONCLUSIVE for position;
delayed first capture is FAIL, clock ambiguity INCONCLUSIVE; backlog live-state checks require recorded before/after timestamps;
config convergence requires the exact authority/version/value echo plus three live
receipt gaps within ±30% of effective interval (otherwise FAIL with enough samples,
INCONCLUSIVE without them). ACK offered records generation, **not phone receipt**;
the later config echo proves adoption. Restart dedupe PASS requires a pre-open-boundary
stored identity retried identically afterward, original receipt preserved, and unchanged
point count/distance during that retry. Pause/Resume checks reconciled first-point
cumulative distance against pre-window geometry; insufficient geometry is INCONCLUSIVE.
Phone queue drain is PASS only for an explicit recent zero-pending report with contiguous durable identities; missing/stale reports are INCONCLUSIVE. Correlate Android's cached timeline for the full outage/drain sequence.
No automatic verdict certifies GNSS hardware, screen-off continuity or the physical LAN.

Exports omit coordinates/altitude, Party labels, endpoint/IP/SSID, credentials, raw
payloads and SQLite contents. Device/message/recording UUIDs are included deliberately
for cross-event correlation; treat bundles as field evidence, not public telemetry.
Build both assets from the same clean final product SHA: Android records full Git HEAD;
Command uses Go's `vcs.revision`/`vcs.modified` build metadata. Use `go build` inside the
Git checkout with VCS stamping enabled; unknown revision is reported honestly if absent.
A temporary workflow-only APK branch must check out the frozen **product SHA** for the
build, so its workflow commit does not become the APK's reported source revision.

## SOS alerts and human acknowledgement

SOS reception works with Recording stopped, active, resumed or cleared. The persistent
**SOS emergencies** window (header SOS counter) identifies the Device/Party and specific event, original
activation time, first Command receipt, location and accuracy when supplied, GNSS
status and freshness at activation. Coordinates are an event observation, never a
promise of a current position. Missing, stale/last-known and clock-anomalous observations
are explicit. No SOS observation becomes a recording track point.

**Acknowledge this SOS** records the first human acknowledgement time durably for
that exact Device/event pair. It keeps the event and its first receipt timestamp;
repeated clicks/retries are idempotent. A duplicate phone packet cannot reset an
acknowledgement. Multiple independent events have separate controls/statuses.
Unacknowledged events remain prominent when a device loses contact, on browser
reload and after restarting Command with the same SQLite database. Recording Discard (legacy Clear)
retains all emergencies. There is no cancellation/delete control. Acknowledged
history remains visible and stored under existing indefinite raw/state retention.

The phone's transport ACK proves Command storage, not operator acknowledgement.
Command alone owns human acknowledgement. When the originating phone is enrolled in
**Phone controls**, the same acknowledgement transaction queues an authenticated
`sos_acknowledged` notice (Protocol v1 control extension, Issue #87; 30-day expiry,
never superseded or cancelled, not issuable manually). Each acknowledged card shows
one line about the phone: **Phone notice waiting for phone**, **Phone confirmed at
HH:MM** (the phone recorded it), **Phone not enrolled — cannot be notified**,
**Phone app too old (unsupported)**, or expired/revoked. Enrolling a phone later
queues notices for its earlier acknowledged events. Phone confirmation means the
phone recorded Command's acknowledgement; it does not prove the person read it. The
notice appears in Phone controls history as **SOS acknowledgement notice**.

In **SOS emergencies**, turn on the **Audible SOS alarm** switch, then check speaker volume. Browser
permissions may block playback until a user gesture, after suspension or on reload;
the panel explicitly shows blocked/unavailable audio. When enabled, a short audible
cue repeats every **one second** from one shared scheduler while any event is
unacknowledged. Multiple events do not create overlapping loops. Dismissing the
arrival notice, closing a window, filtering history and acknowledging only some
events do not silence remaining emergencies. The final durable operator ACK stops
the tone/timer immediately after the updated state is received. Refresh/restart
restores the pending condition from Command, but browser audio may need enabling again. Visible alerts
remain authoritative, including when the browser/network is unavailable. No internet
or external audio asset is used. Use keyboard Tab/Enter for each event's labelled
acknowledgement button; polling preserves that button and its captured identity.

**Events** opens a separate Event history window containing all retained SOS events,
including acknowledged events, and the latest 500 entries of the existing operation/
receipt journal. Expand an event for original occurrence, first receipt and operator
ACK details; full retained diagnostic evidence remains available through export.
**Locate event observation** focuses the event coordinates, not an inferred live
location. Arrival-notice dismissal never acknowledges an event.

### Offline map preparation and library

Map & layers offers exactly Blank canvas and Offline geographic map. Import
validated RFC 7946 WGS84 GeoJSON (20 MB / 100,000 coordinates), or expand **Download
an offline map** while online: search a place with Nominatim or enter a WGS84 center,
choose 500 × 500 m (default), 1 × 1 km, or bounded custom 100–2000 m dimensions,
Preview features/size, then **Download for Offline Use**. The preview fetches OSM
ways from Overpass, not tiles: roads/paths, buildings, waterways, natural features
and land use where available. Whole intersecting ways may extend beyond the
requested rectangle. Multipolygon relations and raster/GeoTIFF are explicitly
unsupported; use robust GeoJSON import for those vector features. Attribution is
retained; OSM data is © OpenStreetMap contributors, ODbL. Search is user-triggered,
limited to five results and at least one second between requests. Area preparation
has a ten-second cooldown, a 25-second provider query timeout and 20 MB response cap.
Provider failures leave saved maps intact. No public tile bulk download is used.

Imported/downloaded maps share an additive `offline_maps` table in the existing
Command SQLite file (64 maps / 256 MB maximum, no automatic deletion). Saved maps
can be selected and exported as GeoJSON, survive Command restart and need no
internet to display. Browser selection/mode preferences are presentation-only.
The same GeoMap WGS84/Web Mercator renderer serves both modes; map operations do
not modify observations, live/SOS coordinates, qualified distances or Recording.
Blank canvas remains available on invalid/missing maps. Direction arrows use only
fresh credible existing bearing/speed (≥0.5 m/s); stationary/unknown/stale fixes
remain neutral markers, never history-derived headings.

### SOS field-report interpretation

The existing **Export field-test report** ZIP captures durable SOS receipt/duplicate/
conflict evidence, original activation/first receipt, human acknowledgement and
restoration after database opening. SOS-specific export evidence uses the same
bounded opaque 16-hex event reference as Android; no event coordinates, Party labels
or raw envelopes are exported. Existing ordinary tracking evidence retains its
previous identifier correlation contract. SOS-only devices use opaque aggregate
keys rather than installation UUIDs. Use the operational alert view to map an
event UUID to its exported reference (first 16 hex characters of SHA-256 of the UUID).

For each event, automatic assessments cover **SOS saved locally**, **SOS preempted
backlog**, **SOS delivered after reconnect**, **SOS retries deduplicated**, **Operator
ACK persisted**, and **SOS survived restart**. Command marks the first three
INCONCLUSIVE because they require Android evidence. Dedupe PASS requires retained
stored + identical duplicate transitions with unchanged first receipt; ACK-persisted
PASS requires the same human acknowledgement timestamp restored at a later database
open; survival PASS requires stored + restoration evidence. A new event with no
restart/retry data remains INCONCLUSIVE. Evidence is automatic: no packet counting,
queue observation or failure-time SQLite inspection is required. Legacy SOS raw
records are upgraded to alerts; missing legacy evidence is never fabricated.

### Field reliability evidence (schema 2)

Reports include per-type unique/delayed counts, last unique receipt, current
projection decisions/reasons and policy. Every receipt contains a SHA-256
`report_reference` of its message UUID, matching Android's opaque `reference` in
SNAPSHOT_SAVED / REPORT_SEND_ATTEMPT / REPORT_ACK_ACCEPTED / REPORT_RETRY events.
Source quality/freshness and the original receipt timing class/clock tolerance
are persisted at ingestion; exported projection decisions use the current policy.
Status and live-location cadence samples are separate; when recent live GNSS is present, health reports and SOS do not enter its gaps. During no-fix reporting the status cadence is used. The recent cadence becomes unavailable if current-like receipts stop beyond
`2*effective_interval+5` seconds; a previous estimate is not current evidence.
Status/SOS insertion cannot create track candidates, so routine ingestion preserves
the existing derivation without unnecessarily rebuilding all GNSS history. Location ingestion schedules projection work after raw commit; policy/lifecycle changes
invalidate projection state for reconstruction.

Android may now send intermediate native observations behind a current report.
Receipt exports flag `nonadvancing_history` when capture time does not advance the
latest current-like capture. Such history, including packets within clock tolerance,
does not enter live cadence/config convergence sampling. Per-type delayed-history
counts include these inferred historical packets; timing classification remains
unchanged. Negotiated senders also report an explicit HTTP delivery role; historical transfers
do not enter live cadence even when their source timestamps are recent. Legacy callers
remain timing-inferred; ambiguous cases cannot prove physical cadence. Original measurement times remain available; native history reconstructs in original per-session observation order.

Live freshness is bounded to 30 seconds (or a stricter configured age). Increasing
historical quality age cannot refresh an old marker or certify reconnect freshness.

Source validity and fresh-GNSS-at-receipt evidence are frozen in the ingestion
transaction. Later quality changes cannot manufacture a current-first PASS. Older
DB receipts without this metadata report `unavailable_at_receipt` and remain
INCONCLUSIVE for that assertion; current projection decisions are exported separately.

## Final reliability controls

Every quality value also has an `enabled` switch (missing switches in older state mean
ON). Disabled forward/backward floors contribute zero, independently of uncertainty.
Live freshness remains mandatory and maximum-accuracy enablement controls its filter.
The default-OFF Use All Observations view is Unfiltered / Diagnostic and leaves qualified
distance/settings unchanged. History dots/lines are subdued; the live marker is distinct.

Start Recording accepts `mode: "from_now"` (default) or `"from_beginning"`.
From Beginning has no lower observation-time boundary for its initial window,
includes all retained received observations across every Android tracking session,
and can begin with zero known phones. The old API value `"session_beginning"`
remains an alias. From Now uses the persisted Command operator-time boundary and
excludes earlier measurements regardless of when they arrive. Pause closes the
active window resumably; final Stop cannot resume. Delayed qualifying history can
still be received and rebuilt inside closed windows without changing saved snapshots.
Resume after Pause creates a separate time-bounded segment of the same recording.
Discard (legacy Clear) retains original raw GNSS, saved snapshots, SOS, device identities and configuration.
A missing sequence or session gap never creates an invented distance connector.

The phone listener adds GET /api/v1/capabilities and POST /api/v1/history. Batch version 1
is atomic and durably ACKed; malformed/conflicting entries identify an index/observation.
The local dashboard reports contiguous received/processed prefixes and separately labeled,
timestamped phone queue state. A permanent protocol rejection is unresolved, not received;
a GNSS quality rejection is stored history. Exports include these distinctions and projection
state without copying coordinates, raw envelopes, databases or secrets.

Derived arrays remain cached in the same authoritative SQLite database. Issue #22's
versioned per-device chunks, bounded streaming reconstruction and independent LIVE/SOS
presentation are detailed below. Raw identities, recording/quality policy and durable
receipt remain independent of cache publication. Pending/error cannot certify
completion, and unknown phone inventory stays unknown.

History exports contain each identified Android session. `received_through` is an
actual contiguous identity prefix. `processed_through` additionally admits explicit
unresolved phone outcomes, never asserting receipt of those identities. Queue data
is a timestamped last report; disconnected/stale phone state is unknown. History
synchronization PASS requires a recent zero-pending report, no known collection loss,
contiguous receipt and completed projection. Projection-update evidence records
counts/distances after derivation; raw ACK evidence explicitly labels pending work.

Historical-only late joins and earlier Android sessions become eligible for From
Beginning as their original observations arrive. No current-session inventory or
fresh live fix is needed. The first From Beginning window accepts the full retained
observation history (before its Pause/Stop boundary); Resume after Pause starts at the new
Command-clock boundary. Source sessions, missing original sequences and recording
windows cannot share a distance connector. Successful qualified partial route sections
appear even beyond unresolved sequence gaps and are reconciled on later delivery.
Unfiltered / Diagnostic shows all received observations *inside the recording
boundaries*, independent of GNSS-quality acceptance. The dashboard requests raw
geometry only when that diagnostic layer is enabled, retaining the same map/terrain
renderer and geographic origin. No historical backlog becomes a fresh live marker.



### Correct historical reconstruction and acceptance

The receiver first persists each unique valid GNSS observation and its original
measurement/session/sequence in the existing SQLite raw store, then commits a durable
ACK. Reconstructing the recording and displaying its geographic points are separate
steps. The per-device dashboard distinguishes durable GNSS receipt, eligibility,
recording-boundary exclusions, projection pending/failed/complete, accepted and
rejected fixes, known missing identities, qualified route sections and drawing count.
A recent empty Android queue is not proof of complete historical reconstruction.

The tested October 2026 Android/Command field report used the **old**
`session_beginning` semantics; it received multi-session backlog but excluded five
later sessions of a phone from its active recording. This repair explicitly selects
all retained sessions for the first From Beginning window. The modern Issue #6
map-first UI, SOS, Day/Night, saved map library, automatic DEM, terrain layers,
downloader and associated tests remain preserved.

Historical ordering is the original per-session GNSS sequence, with session-start/ID
ordering between sessions; queued legacy history uses observed time and precedes
session-aware collection. Independent live ordering always uses observed time so
old measurements cannot move the current marker backward. Clock anomalies remain
explainable, and no automatic correction is performed.

Live freshness also requires capture-time fix age within 30 seconds and rejects measurements/captures more than five seconds in the future (a stricter enabled clock tolerance still applies). Disabling or enlarging historical age/clock rules cannot relax these current-position/evidence bounds.

### Short synthetic acceptance profile

The combined PR #12 five-device test retains 600 original one-second observations per
phone (3,000 total), sends current first, retries stored batches, interleaves 30
live retries and raises five no-fix SOS requests while recovery runs. On a cloud
workspace limited to two CPUs, alongside Android validation, without race instrumentation: mean envelope 980 B;
155 history requests; 3,041,865 B history bodies; 13,795 B request headers;
975,940 B ACK bodies; 14,725 B response headers. Catch-up ingestion took 42.13 s,
maximum live durable ACK 736 ms, maximum SOS durable ACK 221 ms, final projection
flush 1.72 s. SQLite allocation increased 23,498,752 B, including raw, indexes,
projection and evidence; it is not network traffic. Total heap allocation was
2,741,584,568 B, with 26,758,424 B retained at measurement. This short profile
exercises increasing recording size; it establishes neither battery consumption
nor the Issue #7 high-volume/endurance capacity. Run
`go test -v ./internal/core -run TestFiveDeviceShortBatchPerformance` to measure
on the intended laptop. Native one-second retention increases phone storage/IO
relative to interval-only snapshots; no automatic raw-data deletion is enabled.

## Operational interface

Tracked in [#6](https://github.com/suraj-singh12/gnss-android-tracking/issues/6).

See [UI setup and acceptance](../docs/ui-acceptance.md) and [shared design system](../docs/design-system.md) for the three-destination Android interface, Command workspace, recording/quality controls, protected SOS and exactly two offline canvas/map modes. The existing tracking and SOS engines remain authoritative.

## Bounded history receipt and presentation

Tracked in [#22](https://github.com/suraj-singh12/gnss-android-tracking/issues/22).

The default capability remains 65536 bytes/128 historical records. The bounded
`-history-batch-bytes` option permits the measured candidates 65536, 131072, 262144,
524288, 1048576 or 2097152; the record ceiling is max(128, bytes/512), capped at 4096.
The default was retained because larger requests did not establish a sustained fleet
throughput benefit and increased urgent-request exposure. Do not select the largest
candidate merely because it reduces request count. Older v1 clients remain valid.

Two HTTP history admission slots bound decoded request RAM independently of device
count. One historical waiter reaches the SQLite writer, allowing LIVE/SOS to contend
with one bounded history transaction instead of an entire fleet. Concurrent requests
for the same device are rejected with transient 429; there is no 20-device maximum.
Raw/identity/receipt/work still commit atomically under SQLite FULL before ACK.
Disk-full never earns an ACK. Long-reader WAL pressure above a 128 MiB budget attempts
a nonwaiting checkpoint; history-only 429 backpressure leaves urgent envelopes
eligible. `journal_size_limit=64 MiB` controls reuse after reset, not a hard bound
against external readers or a guarantee of available disk space.

`projection_state` now publishes generation pointers into the existing derived
cache's `projection_device_chunks`. Each value contains at most 512 points and
512 decisions; ordinal -1 is its bounded presentation preview. Ordinary updates
replace only the affected device, stage chunks in short transactions, then atomically
publish the pointer and metadata. Interrupted staging cannot replace the prior good
snapshot. Cleanup uses the *current* published pointers and bounded deletions.
Missing chunk manifests queue reconstruction from unchanged raw history on reopen.
Legacy monolithic/ordered-chunk caches migrate by streaming values before pointer
publication; the old cache stays published until that boundary. Older Command
binaries cannot interpret the new derived format: back up while stopped and rebuild
from raw with a supported version; binary downgrade is not certified.

The accepted-anchor `Derivation.Feed`, canonical chronology, quality policies,
recording windows and distances are unchanged. Small histories retain the existing
incremental checkpoints with an aggregate limit of 100000 cached candidates or 128 MiB
of encoded known envelopes. A device switches to streaming at 64 MiB of known
envelopes, retaining that decision while the process lives. These source-byte budgets
bound caching; decoded Go/SQLite overhead is additional and measured separately.
Above 20000 raw observations/device (scaled down by recording-window count),
reconstruction uses indexed keyset pages and the same derivation,
not full-history arrays. Readers close between pages. Consistent captured prefixes
can publish during continuous ingestion, while newer work remains explicitly pending.
A durable logical last-served counter gives queued devices fair projection turns,
independent of source/receiver clock jumps. A background turn handles one device; explicit inspection boundaries drain a finite
captured inventory. The expression index is checked against the canonical comparator.

Production dashboard reads use bounded query-only connections and deadlines.
`GET /local/live` independently refreshes contact, LIVE and SOS without history arrays.
`GET /local/state` preserves exact small views; large maps receive at most 2048
presentation points, fairly sampled across received devices. This is **presentation
only**, not the complete qualified route. Full distances remain derived from every
qualified original. The browser labels previews, bounds SVG work, independently polls
LIVE/SOS and rejects older receipt-state responses. Quality/recording transitions
clear stale presentation. No ACK or preview proves all history complete.

`GET /local/history?device_id=<uuid>&cursor=...` returns up to 512 full-resolution
points and decisions, pinned to a published generation. A generation or policy/window
change returns 409; restart inspection. `layer=raw` returns up to 16 original retained
envelopes with capture/measurement/receipt times, in original transport-sequence order.
The History dialog (map toolbar) shows both layers as tabs with structured, paginated
entries: qualified points with sequence, accuracy, segment changes and cumulative distance,
quality decisions (only non-accepted reasons are tagged Excluded), or original observations
with capture/receipt times and SOS/no-fix tags. The raw page JSON stays under **Page data**.
**Recording facts** opens one read-only sheet for live recording (refreshing while open),
saved playback and Travel Back. Folded raw sections show the live recording record
(**Recording state**), the Travel Back policy/projection/decision counts (**Diagnostics**)
or the saved recording's event journal (**Underlying facts**). Presentation evidence is
called confirmed only when capture health reports a confirmed display state. Raw diagnostic map
mode is bounded too; authoritative geometry and raw originals are never decimated
in SQLite. Queue reports retain freshness and unresolved-count distinctions.

Explicit diagnostic inspection can still materialize complete arrays in internal
`Snapshot`/`FieldReport` calls used by the oracle/tests; ordinary browser endpoints
never request those for large histories. Production ZIP export above 50000 raw rows
uses schema 3: bounded streamed receipts/events/qualified-decision NDJSON and a small
manifest/report. It explicitly leaves whole-corpus automated assessments INCONCLUSIVE;
it does not claim a PASS from a sample. Existing schema-2 small reports are preserved.
Export readers close between pages, maintain SOS redaction, and abort on cancellation,
cache-generation loss or write failure rather than return a valid truncated archive.
Clients consuming schema 3 must process its NDJSON files. Native platform runtime,
physical Android and dense-fleet capacity remain separate acceptance evidence.

Projection failure status is conditional on durable queued work. An idle reader
timeout cannot invent pending history. Startup detects older pending-without-work
state and enqueues the existing reconstruction worker; it does not claim completion
from an ACK or structurally valid cache alone. Original raw envelopes stay unchanged.

## Responsiveness and Windows acceptance

Tracked in [#23](https://github.com/suraj-singh12/gnss-android-tracking/issues/23).

Browser health is separate from phone contact. Successful `/local/live` polling
shows **Command Connected**; a failed LIVE request shows **Command LIVE/SOS
unavailable**, without modifying any phone's last contact or GNSS state. A history
read failure appears as a history-refresh error and cannot disconnect healthy
phones. Both polling paths have a four-second browser deadline and remain
independent. A history reply started before a newer LIVE read cannot replace its
contact/age metadata, including at equal receipt versions. Later history reads
still refresh age/contact if LIVE polling fails. Receipt ordering and the additive
`projection_version` prevent old recording geometry (including raw previews) from
crossing a recording/policy change.

Unchanged history/offline-map/terrain SVG nodes survive polling. Their cache key
includes bounded geometry, viewport/dimensions, party styles/labels, selection,
appearance and layer controls. Pan/zoom, selection and changed geometry invalidate
the key; LIVE and located-SOS markers refresh independently. This is a browser
presentation cache, not another projection or storage authority. Original data,
qualified distance and full-resolution inspection remain unchanged.

**Events → Export responsiveness timings** downloads a small JSON containing
backend and browser timings, even while SQLite is busy. Existing **Export
diagnostics** ZIPs retain their deterministic durable-evidence contract. The local-only
`GET /local/runtime-diagnostics` needs neither the ingestion mutex nor a SQLite
read. It includes build/OS/architecture, Go heap/system memory (not process RSS),
goroutines, writer connection-pool wait counters, active HTTP counts and the latest
observed projection-device backlog/time. Fixed stages cover HTTP duration/bytes/
failures, history admission/gate wait, application writer-mutex wait, receipt
transaction, commit and projection-device processing. Counts/totals/maxima cover
this process lifetime; p50/p95/p99 cover only the last 128 completed samples per
stage. Browser draw/render/fetch timings likewise retain at most 128 samples.
Nothing is persisted per request; counters reset on restart. No request content,
coordinates, identifiers, addresses, filenames, browser URL or error text is copied.

Stage durations overlap: receipt includes writer wait and transaction, transaction
includes SQLite execution/lock waiting and commit, and commit includes driver/OS
work. They do not isolate physical fsync, TCP/firewall time or Android ACK
application. `receipt_live` includes individual v1 requests (including legacy
history/status/SOS); the batch path is `receipt_history`. Backlog is the last
successful dashboard observation, not a guaranteed current queue depth. Use the
existing durable receipt/projection/SOS journal for identity/accounting evidence;
use Android diagnostics to distinguish sender/network delay. A slow stage alone
does not establish that the SQLite driver or Windows networking is defective.

Native acceptance is **BLOCKED / NOT TESTED** in the Linux implementation session.
Cross-compilation/Chromium is software evidence only. On a genuine Windows AMD64
laptop, use the exact PR-head workflow executable and checksum manifest:

1. Back up the existing SQLite database while Command is stopped. Keep the tested
   baseline executable. Run the candidate on a writable local disk, recording its
   exact SHA, Windows/browser versions, storage type and actual launch/database
   configuration privately. Retain defaults for source-run development too.
2. Start `.\GNSS-Command-windows-x64.exe` in PowerShell, open
   `http://127.0.0.1:8081`, and configure trusted-LAN phone ingestion on port 8080.
   Inspect normal Windows firewall permission/profile and LAN reachability; record
   any permission failure separately from application-contact failure. Do not
   infer phone contact from Wi-Fi presence. Use Task Manager/Resource Monitor or
   `Get-Process GNSS-Command-windows-x64 | Select CPU,WorkingSet64,PrivateMemorySize64,Handles`
   to record process CPU/RAM/handles alongside exported timings.
3. Run for **at least two hours**. Begin with a short 1/5-phone diagnostic interval,
   then sustain 20 real phones sending fresh data with a bounded retained backlog.
   Add phone 21 while history is outstanding; there is no configured fleet cap.
   Reuse #22's corpus/fixtures rather than generating multi-day dense history.
4. During backlog, exercise pan/zoom, party selection, history inspection, Stop/
   Resume and SOS plus operator ACK. Record Android activation/save/ACK evidence,
   Command first receipt and visible-alert times separately. Export timings at
   idle, backlog, any symptom and recovery; record observation counts and API
   bytes/latencies. Watch CPU/RAM, disk response and browser long tasks separately.
5. Take one phone offline, verify only its actual contact ages into loss, then
   rejoin and verify automatic fresh LIVE/SOS and immutable history recovery.
   Pause/resume history, retry duplicates, deliver delayed observations and restart
   Command. Compare retained identities, recording chronology, rejection reasons,
   gap-safe distance and SQLite integrity after shutdown. Refresh/disconnect only
   the browser and confirm it never changes phone contact authority.
6. Preserve two-hour start/end times, exports, any browser performance capture,
   counts/checksums, actual SOS latency and unexplained loss/freeze events. Mark
   failed/incomplete steps explicitly. Filesystem/antivirus interference, socket
   failures, firewall/profile changes and Wi-Fi/repeater handoff require native
   evidence; no such cause was established by the Linux tests. Repeat native
   launch/restart, offline maps, LIVE/SOS and controls on macOS ARM64 separately.

## Authenticated phone controls

Tracked in [#25](https://github.com/suraj-singh12/gnss-android-tracking/issues/25).

Use **Phone controls** in the toolbar or selected party detail. **This Command** displays
its persistent public authority UUID as **Command ID**; **Copy Command ID** copies only
that UUID. This read-only field is projected through existing loopback-protected
`GET /local/control`, never a new LAN endpoint or a presumed top-level `/local/state`
field. Per-phone **Enrollment** is distinct from **Authenticated contact evidence**:
the latter records an accepted authenticated phone request, not proof that Android
verified Command's response. Older than 30 seconds is labelled stale. Ordinary GNSS
uploads cannot establish either direction of authentication.

In **Phone controls → Enrollment**, create the one-time code. Enter its eight
characters in Android **Settings → Command access** at the saved Command
address. Approve the requesting phone in Command, then authorize on the phone.
For replacement, the old enrollment remains until the new one commits. A
lost response leaves **Check status** available on Android. Use **Revoke** for
a deliberately lost or retired phone. OPAQUE authenticates the pairing session
over the LAN, and the session encrypts the enrollment claim and credential.
Phone contact still needs a separate, successful authenticated exchange.
See the enrollment threat model in [the protocol](../protocol/protocol-v1.md).
Protect the private SQLite file and backups as credentials.

Select one party, check selected identities, or select all currently eligible phones.
Review operation, values, TTL and the frozen recipient list before issuing. Late
joins do not inherit earlier all-phone requests. Reporting interval/null default,
#24 adaptive ON/OFF, #22 Sync All and guarded Tracking Start/Stop share one durable
per-phone journal. Expand history for requested versus effective values, actual
attempt/result and errors. Automatic retries retain identity; **Review new request**
is a deliberate new instruction. Safe cancellation distinguishes queued cancellation
from uncertain already-sent work. Desired config or HTTP success never proves effect.
Recording/playback, map architecture and quality/distance controls are unchanged. Remote controls belong only to this live local application, never to
historical data objects. Native Windows/macOS execution remains separate from CI
cross-build evidence. See the normative protocol extension for trust/race limits.

### Phone alerts

Tracked in [#26](https://github.com/suraj-singh12/gnss-android-tracking/issues/26).

In the existing Phone controls choose **Phone alert**, Normal attention or Urgent
repeating, optional message, and one/selected/all eligible enrolled phones. Review
actual recipient IDs/count, payload and TTL before confirming. All freezes that
list; late joiners are excluded and there is no 20-phone cap. Eligibility comes from
fresh enrollment state even when the independent LIVE inventory is delayed; newly
enrolled phones remain visible by UUID. Issuance waits for recipient selection to
finish. Defaults: TTL 300 s;
urgent 60-second duration / 10-second repeats. TTL range 5–3600 s; urgent duration
5–120 s; cadence 5–30 s. Normal attempts once, notification available until expiry.

History distinguishes queued/offline, durable receipt, output attempted (heard/felt
unknown), OS blocked, human recipient ACK, expiry, failure/unknown, operator cancel
requested and Android cancellation confirmed. Expand to see request, timings,
expiry, effective result and authenticated result revision. An operator cannot
produce recipient ACK. Cancel after send/output stays pending while the phone is
offline; TTL/duration and local Stop remain phone-owned. Human ACK survives a late
Cancel, duplicate, restart or reconnect. Interrupted output is not automatically
replayed. Older phones report unsupported. These alerts share #25 security,
SQLite, transport and result custody and never acknowledge Android SOS or control
Command's SOS siren. Native Windows/macOS, real LAN fleet/endurance and actual
Android audio remain NOT TESTED until the deferred combined acceptance session.

### Map acquisition reliability acceptance

Tracked in [#28](https://github.com/suraj-singh12/gnss-android-tracking/issues/28) (follow-up).

`confirmed: true` confirms the area/resource preview; it does **not** increase the
5,000,000-byte default network allowance. The chunk API returns HTTP 409 with
`transfer_approval_required`, map/chunk/layer IDs and the durable transfer ledger
when consent is needed. Streaming/UI clients read the same manifest. Use the
existing `POST /local/maps/{id}/approve-transfer` with the exact displayed
**cumulative** `approved_bytes`, then retry that same missing chunk/job. Invalid or
insufficient approval leaves accounting unchanged. Repeating approval does not
add bytes. A rejected large regional file does not set the approval amount for a
later independent DEM source. Error-page sizes do not conceal actual HTTP errors.
The UI pauses at consent, shows exact bytes, and never reports complete while
selected chunk products are missing or have known void gaps.

Tests use `GNSS_CI_TRANSFER_BUDGET_BYTES` (default **5,000,000**, explicitly
**30,000,000 per logical map in CI**). This is an acceptance-driver ceiling, not a
production setting or bypass. Requests above it fail with the exact requested
bytes; the observed 50–228 MB regional fallbacks cannot be auto-approved. At most
eight additional approvals are attempted. Existing 1 GB source, local storage,
redirect/provider validation, processing and resource limits remain enforced.

`map-acquisition-deterministic.cjs` runs production handlers/providers/SQLite and
the actual browser approval confirmation against a Go test-only local provider,
then kills that process and opens the same database with production Command
without internet. Original NASA/USGS 1-arc-second SRTMGL1 HGT and OSM Delaware PBF
samples, pinned upstream revisions, licenses and SHA256 values are in
`internal/core/testdata/maps/provenance.json`. SRTM is replayed through the gzip
Skadi-format adapter; this is not a claim that the sample is a current Skadi
snapshot. Alaska vector geometry in the browser replay is explicitly synthetic;
real OSM PBF acquisition/crop/fallback correctness is independently tested in Go.
No invented elevations or resampled 3-arc-second samples satisfy real DEM checks.

Public-provider tests remain separate failing checks if providers fail or a CI
ceiling blocks acquisition. Their reports preserve actual provider attempts,
HTTP/timeout errors, transfer accounting, completed/missing chunks and restart
results. Fixture success never turns a failed public acquisition into PASS.

### Maps & Layers V3

Tracked in [#49](https://github.com/suraj-singh12/gnss-android-tracking/issues/49).

The existing 720 px dialog retains the Command dashboard/backdrop, close behavior
and Day/Night tokens. Get a Map, Import and My Maps have keyboard-operated tabs,
a scrolling body and persistent primary actions. Coordinates/legacy rectangle,
HGT/.gterrain, source manifests, diagnostics, export/delete, opacity, observations
and dot interval remain contextual controls. Preview is requested geometry, never
invented downloaded roads or terrain. Progress uses observed bytes/committed coverage,
not a fictitious overall percentage. An approval identifies the source, additional
bytes and cumulative ceiling, and still requires the existing affirmative native
confirmation. Impossible cumulative transfers above 1 GB are errors, not approval
prompts. Terrain failure leaves verified vectors usable.

Real public-provider acceptance runs on GitHub-hosted Actions runners under the
existing matched-assets workflow, separately from deterministic software acceptance.
The existing CI cumulative ceiling remains 30 MB per map job; a larger source refusal
is recorded truthfully rather than silently increasing consent. Native macOS/Windows
and Android field acceptance remain separate in #23/#7. See the existing UI acceptance
and preservation matrix for exact references, screenshots, evidence and limitations.


## Recording foundation

Tracked in [#27](https://github.com/suraj-singh12/gnss-android-tracking/issues/27).

Start offers From Now / From Beginning. Both presentation timelines begin at Start.
Use Pause/Resume without affecting phone GNSS, LIVE, durable receipt/ACK or SOS.
Save creates an independent immutable snapshot while active or paused. Name and at
least one participating party are required; description and descriptive date/timezone
are optional. The full participation manifest records included/excluded parties.
Stop is final and keeps its Save/Discard choice after dismissal or restart. Discard
requires confirmation and retains original GNSS, saved snapshots and SOS.

Only one dashboard can publish presentation evidence. Another browser shows an
occupied dialog. Refresh/reopening recovers ownership; active intention continues
when a new browser-applied state is confirmed, while paused stays paused and final
Stop never resumes. Backgrounding is unverified rendering, not browser closure.

`GET /local/presentation/saved` lists up to 100 durable receipts.
`GET /local/presentation/saved?id=UUID` recomputes the sealed event stream SHA-256.
Snapshot tables are immutable. Add `&event_cursor=0` to read a bounded frozen event
and its verified selected-party checkpoint; follow `next_cursor` until empty. The
version 2 graph uses bounded lossless deltas and namespace isolation for subsets. Saved playback UI and recording ZIP packages belong
to #37/#38. See the Recording presentation foundation section in architecture for
precise evidence bounds and unresolved acceptance. In particular, rendering-opportunity
confirmation is not OS scanout proof, asset reads are revision-bound by exact pinned response hashes, and Save stages
from a frozen read snapshot with short yielding writes. Sustained large-fleet Save
latency and multi-day capture remain unverified.
The UI and saved receipts must retain those limitations; #27 is not certified complete.

Use localhost or the Command IP address for the Recording console; arbitrary hostname
origins cannot acquire publication ownership. Save's optional details disclose actual
UTC boundaries, source mode and recorded interruption facts separately from descriptive
date. A finally stopped recording's party picker uses its frozen participation list,
so later phone arrivals cannot silently alter the selection. Missing applied-map pins
are shown in Save and retained in receipt diagnostics.

### Saved recordings and historical playback

Tracked in [#37](https://github.com/suraj-singh12/gnss-android-tracking/issues/37).

Open **Saved recordings** in the Command header to search and sort durable #27
snapshots by Actual Start, Saved At, name, descriptive date or source. Rows distinguish
full participation from the operator-selected saved subset, snapshot lifecycle and
captured interruptions. Edit changes only name, descriptive date/time/timezone and
description; actual timestamps and sealed receipts remain immutable. Confirmed Delete
removes the library entry, its selected-original copies, presentation references and
unshared pins. Operational GNSS/SOS remain retained. Cleanup yields between row batches;
interrupted cleanup resumes at startup. Only that snapshot's durable reclamation
candidates are considered. Response pins still held by the current recording or live
browser (including responses awaiting render confirmation) remain protected; the
existing liveness worker retries after those owners release them. Browser heartbeat
expiry alone does not release live map pins. A committed removal with pending cleanup is
reported explicitly. Descriptive changes have an append-only revision history.

**Open** reuses Command's map, Parties and Details panels. A single timeline inside
the central map offers Play/Pause, beginning/end, seek, 1×/5×/20×, presentation clock
and a **Recording facts** sheet. It resizes with the actual map grid and cannot extend
across either side panel. **Exit playback** restores the current live dashboard.

**Follow Original**, initially ON, reproduces the recorded map geometry, layers,
viewport and party selection. OFF allows temporary pan/zoom/rotation, permitted party
selection, focus/fit and layer inspection. Original visibility always overrides
inspector choices. Hidden parties cannot expose routes/details through the playback
response; excluded identities are metadata only. Explicit seek resets temporary view
preferences. Re-enabling Follow Original immediately restores the current recorded
presentation. Altered inspection has a visible label.

The player uses frozen browser presentation timestamps, never GNSS observation time.
Delayed history becomes visible at its original redraw. Original SVG geometry and
content-addressed map/terrain responses survive ordinary map-library deletion; historical
terrain inspection uses those pinned samples through the shared terrain renderer.
Missing/unsupported evidence is labelled, with no latest-map fallback. Original fix
and presentation timestamps remain distinct. Historical quality/panels are read-only;
neutral **Recording SOS** notifications never acknowledge or operate an emergency.
Live receipt, SOS, synchronization and recording lifecycle continue separately.
When this exclusive browser displays historical evidence instead of LIVE, #27 cannot
claim it rendered the live map: the next live confirmation retains the resulting
unverified display interval, rather than capturing historical UI as live evidence.

Each connected overlapping Pause/browser-closed/Command-down group occupies exactly
four seconds on the playback clock, then skips to the next actual recorded state.
The longest underlying real interruption supplies the label/duration; ties prefer
Command, browser, Pause. Facts preserve all causes, boundaries and uncertainty.
Disjoint intervals retain separate notices even without a rendered state between them.

Read APIs: `GET /local/presentation/library`; same-origin JSON POST `edit`/confirmed
`delete`; `GET /local/presentation/playback?id=UUID` for the frozen timeline;
`&at=UNIX_MILLISECONDS` for one indexed, visibility-gated checkpoint. Frames use #27's
bounded, hash-verified delta reader. Derived visibility boundaries are indexed at Save
or once when upgrading existing snapshots; historical reads never build indexes or
write evidence. Existing sealed diagnostic and pinned-asset reads remain available.
Rendering-opportunity evidence is not proof of OS scanout or human attention; gaps
and uncertain process-death boundaries remain explicit. Sustained multi-day recordings,
physical Android and native macOS/Windows acceptance remain separate from software CI.

### Operational modes and Travel Back

Tracked in [#34](https://github.com/suraj-singh12/gnss-android-tracking/issues/34).

The header mode picker (approved V5.14, #66) separates LIVE, RECORD (`RECORDING LIVE`),
VIEW RECORDING and TRAVEL BACK.
Active and operator-paused recordings lock historical entry, including after Save
Snapshot; final Stop or Discard releases the lock. LIVE navigation never stops
GNSS receipt, synchronization or SOS. Saved playback retains #37's sealed source,
presentation clock, Follow Original and original visibility gates.

Travel Back reads retained original GNSS in a read-only SQLite snapshot, independently
of evidence recording windows. Entering Travel Back opens **Capture range**: From/To each
have a date picker and a 24-hour time, plus Exclude offline and Show all observations;
an invalid time or an end before the start is reported inline, and Cancel leaves the
current mode unchanged. **Apply range** builds the snapshot; **Range** reopens the window
and **Refresh** rereads storage. This reads Command storage and never requests
Android synchronization. Later receipt only changes the pending indication. Refresh
retains the playhead, speed, party preferences and viewport where possible. The
current quality policy is disclosed and applied using the existing GNSS derivation;
this is reconstruction, not recorded operator presentation or frozen evidence.
Session/missing-sequence boundaries and rejected originals remain available as
quality decisions. Raw diagnostic dots add no distance. Exclude Offline uses contact
at snapshot acquisition, not inferred historical connectivity or GNSS quality.

The interactive range has a 32 MiB original-envelope budget and a 30-second read
deadline. Oversized requests fail explicitly; choose a narrower range. No fixed
phone count applies. Retained data can be incomplete; there is no interpolation or
claim that an offline phone's unknown backlog is complete.

Real SOS Locate pauses history, switches to LIVE, shows the last available credible
location with its age, and offers Go Back. Return restores historical view preferences,
inspection and panels; playback remains paused. This does not acknowledge SOS.
