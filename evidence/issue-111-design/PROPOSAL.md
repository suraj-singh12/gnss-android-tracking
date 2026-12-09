# Issue #111 design proposal: enhanced Get a Map (search → preview → one approval → progress → My Maps)

**Status: proposal for operator approval under the #62 design gate. Not implemented.**
Every proposed screen is a **simulation**: `prototype/proposal.js` is injected into the real
running Command (branch `devX/issue-111-map-isolation`, launched with `-enhanced-map`). The
app's own `style.css`, dialog, tabs, footer and tokens render it. The simulation downloads,
prepares and stores nothing. Each proposed screen carries a yellow "Proposed design ·
simulation" badge in the dialog header.

- Baseline: `dev` @ `8717e238eb636cbe93e69a98f785dec2030efe62`. Legacy reference: v1.1.1 `3e2d5f6`.
- Current-state capture: `screens/00-current-enhanced-get-a-map.png`, newly rendered from this branch.
- Clickable prototype: `prototype-standalone/prototype.html`. It opens from a file, makes no network
  requests and has a state picker at the top left. **Download map** goes to the download
  state, **Retry** resumes it and **Stop download** returns to the preview.
- Reproduce the screenshots with `node prototype/capture.cjs <command-binary> <pack-fixture-dir> screens`.

## Scope

This proposal covers only the **enhanced** workflow, which runs when Command is launched with
`-enhanced-map`. The default launch is a separate matter. It is already restored to the v1.1.1
experience on this branch (not part of this design), and it does not change here:

- The default Get a Map, Import, My Maps and Display tabs are **pixel-identical** to v1.1.1 at
  every step of the scripted flow (search, select, preview, terrain on, import, My Maps,
  Display). This holds with and without a preparation pack installed. Visible element IDs,
  text and server calls match too.
- Legacy keeps its 5 MB per-transfer consent model. Requirements C–F (one approval, aggregate
  progress, completion in My Maps, Retry) are applied to the enhanced workflow only. Changing
  the legacy consent model would break the "functionally equivalent to v1.1.1" requirement.
  **This interpretation needs your confirmation (decision D6).**

| | Keep | Affected | Proposed |
|---|---|---|---|
| Location | Search field, Search button, Enter key, coordinate entry (several formats) | Results `<select>` | Results as a list of rows with name and wrapped context (01) |
| Preview | Circle at true scale, centre dot, place label card | Grid-only SVG preview | Live online map behind the circle, scale bar, attribution, "Preview only" chip (02). Offline fallback that explains itself (04) |
| Coverage | 1 / 5 / 10 km / Custom presets | Terrain toggle in enhanced mode | Removed from enhanced mode. Enhanced maps always include terrain and land cover, so a toggle there has no effect and misleads |
| Approval | Footer primary action | Separate tools `confirm()`, estimate text, mid-download "Approve additional download" escalation | One **Download size** card and one **Download map · 412 MB** button. No further prompt (03, 07). Hard 1 GB limit blocks before starting (05) |
| Progress | Stop download, the job keeps running when the window closes, verified data is kept | Stage text only | One segmented bar based on real bytes plus a legend. Processing stages show no percentage (06–08) |
| Completion | My Maps rows, Details, Delete, click to use | "Your offline map is ready" + **Use this map now** | Switch to My Maps with a "Map download finished" banner. The new row is outlined and tagged **New**. Nothing is activated (10) |
| Failure | Existing maps unchanged, nothing incomplete published, resume | Failure text, no Retry button | Stays on Get a Map. Plain cause, what was kept, **Retry** in the footer, technical detail folded away (09) |
| Legacy fold | "Advanced · legacy chunked download" | Order | Kept below the size card. Hidden while a download runs |

## Screens

All figures except 05 come from a real `/local/map-prepare-estimate` call for **Connaught
Place, New Delhi, 5 km** on 2 Dec 2026:

- region "Northern Zone", 225.7 MB
- terrain, 1 tile: 12.6 MB
- land cover, 1 tile: 125.8 MB
- preparation tools for macOS, compiled into the build: 47.7 MB
- storage: 503 MB

The total is 411.8 MB, shown as ≈ 412 MB. The three search results are real `/local/map-search`
results for "Connaught Place". Progress byte counts are illustrative points along that real
estimate.

| File | State | What to look at |
|---|---|---|
| `00-current-enhanced-get-a-map.png` | **Current** (dev + this branch, enhanced launch) | Grid-only preview, terrain toggle, legacy fold |
| `01-search.png` | Search results | Real results, including long CJK names that wrap and never clip |
| `02-preview.png` | Preview, online | OSM map, 5 km circle to scale, 2 km scale bar, attribution. The chip says the preview is not part of the download |
| `03-estimate.png`, `02-estimate-narrow.png` | Size and the single approval | One total, the parts behind it, cache reuse, disk need, and the approval rule in one sentence. The button carries the size |
| `04-offline.png` | Preview unavailable | Circle still to scale with the place card, plus why there is no map. Never an empty rectangle |
| `05-over.png` | Over the hard limit (illustrative figures) | Blocked before download, with the reason and what to change |
| `06-progress.png`, `03-progress-narrow.png` | Downloading | Green = done, orange = active (filled by real bytes), grey = waiting. "179 MB of 412 MB · 43%" |
| `07-exceeded.png` | Above the estimate | The header switches to "431 MB downloaded · estimate was 412 MB". No prompt. Within the 1 GB limit |
| `08-processing.png` | After download | Processing stages animate as a step. No percentage is invented for work that has no byte count |
| `09-failed.png`, `04-failed-narrow.png` | Failure | Red marks how far the failed part got. Cause, what was kept, **Retry**, technical details folded |
| `10-done.png`, `05-done-narrow.png` | Completion | My Maps with the banner and the **New** row. The current map is unchanged |

## Decisions requested

**D1. Preview map source. This is a new provider and needs your approval.** Requirement B asks
for a real geographic preview without large downloads.

| Option | What the operator sees | Cost and risk |
|---|---|---|
| **A. OSM Standard raster tiles, `tile.openstreetmap.org`, fetched by the browser (recommended)** | Streets, places and water around the circle (02) | One 5 km preview at z11 is 6 tiles, 198 KB (measured). The OSMF [Tile Usage Policy](https://operations.osmfoundation.org/policies/tiles/) allows interactive viewing by a person, with visible attribution, an honest User-Agent/Referer and cache-respecting requests. It forbids prefetch and offline use, so the preview must never be cached into a map, and it is not. The browser fetches only the visible viewport, once per selection. Tile URL kept configurable, as the policy recommends. The service is best effort, so it can be blocked or withdrawn; then 04 appears. Needs a Content-Security-Policy `img-src` allowance for that one host on the dashboard page. |
| B. The same tiles through a Command backend proxy | Same as A | Command's own User-Agent and a local cache. The policy discourages caching proxies unless they follow its rules. More code, no visible benefit for one operator |
| C. Overpass query from the existing provider | Main roads and places drawn as vectors | Already an approved provider, but slow (tens of seconds) and often rate-limited for 10 km areas. The preview would frequently be absent |
| D. Embedded Natural Earth 1:10m data, public domain | Country outlines, coast, large rivers and cities. Works offline | Too coarse below about 50 km: a 5 km circle in Delhi shows one city dot. Adds several MB to the binary. Could later supplement A as the offline layer |

Recommendation: **A**, with 04 as the honest fallback. Choosing D as an additional offline
layer would be a separate, later decision.

**D2. Single-approval meaning.** Pressing **Download map · N MB** approves the whole
preparation, including the one-time tools. The job allowance becomes the existing hard limit
`mapTransferLimit` (1 GB) rather than the estimate, so running over the estimate never
prompts. Above 1 GB the download stops with an explanation (05 before starting, failure state
during). Disk checks, integrity checks and cancel are unchanged. You approved the principle
earlier. Please confirm the exact wording in 03 and 07.

**D3. Remove the terrain toggle from enhanced mode.** Enhanced preparation always produces
terrain and land cover, and the estimate always includes them, so the toggle does nothing. The
alternative is to make terrain and land cover optional in enhanced preparation. That is a
pipeline change outside this issue.

**D4. Progress semantics.**
- The bar shows bytes. Each download segment's width is proportional to its estimated bytes,
  and the fill shows real received bytes.
- The two processing segments are fixed-width steps without a percentage.
- When a part runs over its estimate, that part's figure shows the real bytes received.
- This needs one small server addition: per-product received bytes in
  `/local/map-prepare-status`. Today the ledger reports only the total and the current source.

**D5. Completion does not activate.** The banner says the current map is unchanged. The
operator selects the new row to use it, which is the existing My Maps interaction. The old
**Use this map now** button is removed.

**D6. Legacy consent stays as in v1.1.1** (see Scope).

## Server work implied by approval (non-visual)

- `/local/map-prepare-estimate` adds the tools bytes when no valid pack is present, plus free
  disk bytes from the existing disk check.
- `/local/map-prepare` performs pack download, verification and preparation as one job under
  one approval, with the allowance set to the 1 GB limit.
- `/local/map-prepare-status` reports per-product received and expected bytes.
- Retry reuses the verified cache and does not create a new approval.
- D1-A only: a CSP `img-src` entry for `https://tile.openstreetmap.org`, used by the Get a Map
  preview only.

## Self-critique (#62 §7)

The issues found during review and corrected before submission:
- The simulation label covered the preview while the body scrolled. It moved into the dialog header.
- The completion row's detail overflowed at 390 px. It is shortened, and the contents are listed
  under Details.
- The check glyph was missing from the bundled Noto Latin font. It is now an SVG.
- The results `<select>` clipped long names. It is now a list of wrapping rows.
- An over-estimate part said "126 of 126 MB · +19 MB". It now shows the real bytes against the estimate.
- The failed segment was entirely red. It is now filled only to the point reached.
- A scripted overflow check over every injected element reports no horizontal overflow at
  1280×860 or 390×844.

**Known limits:**
- Not checked: night appearance and 1.5× text size. The proposal uses only tokens that already
  have night values, so the existing night-mode tokens should apply.
- Rendered in headless Chromium on Linux, not checked in macOS Safari.
- The narrow captures use the existing compact header, unchanged.
- CJK result text was rendered with Noto Sans SC added to the capture environment. Operator
  machines use their system fonts.

## Addendum: operator approval and final decisions (9 December 2026)

The proposal is **approved**. The operator's final decisions replace anything above
that conflicts with them:

- **Both modes.** All six improvements (search and coordinates, geographic preview,
  one approval, unified progress, My Maps completion, Retry) apply to the legacy
  default and to `-enhanced-map`. Only the acquisition pipeline differs.
  **D6 is withdrawn**: the legacy 5 MB step-by-step approval is replaced in the
  dashboard by the single approval up to the 1 GB per-map ceiling.
- **D1:** option A, OSM Standard raster tiles fetched by the browser. This is configurable
  with `-map-preview-tiles`; an empty value turns it off.
- **D2:** approved. One press of *Download map · N MB*. The allowance is the 1 GB ceiling.
  Exceeding the estimate never prompts.
- **D3:** approved. The terrain toggle is removed in enhanced mode and kept in legacy mode.
- **D4:** approved. Enhanced reports per-part bytes. Legacy reports ledger bytes per layer.
- **D5:** approved. Completion never activates the new map.
- **Architecture protection.** Both pipelines and formats stay separate. Installing tools
  never enables enhanced mode. All integrity, storage, resource-limit and cancellation
  safeguards remain.

Implementation: PR #112. The design inventory is in `docs/design-system.md`, section
"Get a Map, both map modes — Issue #111".
