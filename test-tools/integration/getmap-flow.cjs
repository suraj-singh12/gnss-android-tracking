/* Get a Map shared flow (#111), both map modes. Real Command binary + Chromium.
 *
 * Verifies the six approved improvements in the legacy (default) and the
 * enhanced (-enhanced-map) launch:
 *   1. place search rows and manual coordinates set the centre
 *   2. geographic preview from the configured tile source (a local tile
 *      server here), only the visible viewport, with an honest offline state
 *   3. one upfront approval with the estimated total; no later prompt, also
 *      when the download needs more than estimated
 *   4. one progress bar driven by the reported bytes
 *   5. completion opens My Maps with "Map download finished" and leaves the
 *      active map unchanged
 *   6. failure stays on Get a Map with Retry, which continues the same
 *      acquisition without another approval
 * The transfer engines are scripted at the /local acquisition endpoints
 * (estimate, job, chunk stream, preparation status): their real transfer,
 * resume and limit behaviour is covered by the Go tests and the real-provider
 * acceptance runs. Geometry (/local/map-plan), the map library, the active map
 * and all rendering are the production server and dashboard.
 */
"use strict";
const { menuAction } = require("./menu-actions.cjs");
const assert = require("node:assert/strict"),
  fs = require("node:fs"),
  os = require("node:os"),
  path = require("node:path"),
  http = require("node:http"),
  net = require("node:net");
const { spawn, spawnSync } = require("node:child_process"),
  { once } = require("node:events");
const { chromium } = require(process.env.GNSS_PLAYWRIGHT_MODULE || "playwright");

const work = fs.mkdtempSync(path.join(os.tmpdir(), "gnss-getmap-")),
  shots = process.env.GNSS_SCREENSHOT_DIR || path.join(work, "screenshots");
fs.mkdirSync(shots, { recursive: true });
// a valid 256×256 light-grey tile, encoded here so the suite has no binary asset
const PNG = (() => {
  const zlib = require("node:zlib");
  const crcTable = Array.from({ length: 256 }, (_, n) => {
    let c = n;
    for (let k = 0; k < 8; k++) c = c & 1 ? 0xedb88320 ^ (c >>> 1) : c >>> 1;
    return c >>> 0;
  });
  const crc = (buf) => {
    let c = 0xffffffff;
    for (const b of buf) c = crcTable[(c ^ b) & 0xff] ^ (c >>> 8);
    return (c ^ 0xffffffff) >>> 0;
  };
  const chunk = (type, data) => {
    const len = Buffer.alloc(4);
    len.writeUInt32BE(data.length);
    const body = Buffer.concat([Buffer.from(type), data]);
    const sum = Buffer.alloc(4);
    sum.writeUInt32BE(crc(body));
    return Buffer.concat([len, body, sum]);
  };
  const ihdr = Buffer.alloc(13);
  ihdr.writeUInt32BE(256, 0);
  ihdr.writeUInt32BE(256, 4);
  ihdr[8] = 8; // bit depth
  ihdr[9] = 0; // greyscale
  const raw = Buffer.alloc(257 * 256, 0xe4);
  for (let y = 0; y < 256; y++) raw[y * 257] = 0;
  return Buffer.concat([Buffer.from([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a]), chunk("IHDR", ihdr), chunk("IDAT", zlib.deflateSync(raw)), chunk("IEND", Buffer.alloc(0))]);
})();
// the real Format 2 package comes from the Go test helpers
function fixtureDir() {
  const dir = process.env.GNSS_MAP_FIXTURE_DIR || path.join(work, "fixtures");
  if (!fs.existsSync(path.join(dir, "enhanced.gmap.zip"))) {
    fs.mkdirSync(dir, { recursive: true });
    const r = spawnSync("go", ["test", "./internal/core", "-run", "TestWriteMapIsolationFixtures", "-count=1"], {
      cwd: path.join(__dirname, "../../command"),
      env: { ...process.env, GNSS_MAP_FIXTURE_DIR: dir },
      stdio: "inherit",
    });
    assert.equal(r.status, 0, "fixture generation failed");
  }
  return dir;
}
async function freePort() {
  const s = net.createServer();
  s.listen(0, "127.0.0.1");
  await once(s, "listening");
  const p = s.address().port;
  await new Promise((r) => s.close(r));
  return p;
}
let command, browser, tiles;
const tileLog = [];
let tileMode = "ok";
async function launch(enhanced, data) {
  const local = await freePort(),
    phone = await freePort();
  command = spawn(
    process.env.GNSS_COMMAND_BINARY,
    [
      "-db", path.join(data, "command.sqlite"),
      "-ingest-listen", "127.0.0.1:" + phone,
      "-dashboard-listen", "127.0.0.1:" + local,
      "-map-preview-tiles", `http://127.0.0.1:${tiles.address().port}/{z}/{x}/{y}.png`,
      ...(enhanced ? ["-enhanced-map"] : []),
    ],
    { stdio: "ignore" },
  );
  const base = "http://127.0.0.1:" + local;
  for (let i = 0; i < 150; i++) {
    try {
      if ((await fetch(base + "/local/state")).ok) return base;
    } catch {}
    await new Promise((r) => setTimeout(r, 100));
  }
  throw Error("Command did not start");
}
async function stop() {
  if (!command) return;
  const done = once(command, "exit");
  command.kill();
  await done;
  command = undefined;
}
const ndjson = (events) => events.map((e) => JSON.stringify(e)).join("\n") + "\n";

async function common(page, base, mode) {
  const dialogs = [];
  const estimates = [];
  page.on("request", (r) => /\/local\/map-(prepare-)?estimate$/.test(new URL(r.url()).pathname) && estimates.push(r.url()));
  tileLog.length = 0;
  page.on("dialog", (d) => {
    dialogs.push(d.message());
    d.dismiss();
  });
  // an active map the acquisition must never replace
  const saved = await (
    await fetch(base + "/local/maps", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ source: "Operator's current map", data: { type: "FeatureCollection", features: [{ type: "Feature", properties: { highway: "path" }, geometry: { type: "LineString", coordinates: [[77.2, 28.6], [77.21, 28.61]] } }] } }),
    })
  ).json();
  await page.goto(base);
  await page.evaluate(async (id) => {
    await refreshMaps(id);
    await loadSavedMap(id);
  }, saved.id);
  assert.equal(await page.evaluate(() => activeMapID), saved.id);
  await page.waitForTimeout(1500);
  assert.equal(tileLog.length, 0, "no preview tiles are requested while Maps & Layers is closed");
  assert.equal(estimates.length, 0, "no size estimate is requested while Maps & Layers is closed");
  await page.route("**/local/map-search", (route) =>
    route.fulfill({ json: [
      { display_name: "Connaught Place, New Delhi, Delhi, 110001, India", lat: "28.6317695", lon: "77.2193804" },
      { display_name: "康樂廣場 Connaught Place, 中環 Central, 香港 Hong Kong, 中国", lat: "22.2835137", lon: "114.1590761" },
    ] }),
  );
  await menuAction(page, "open-map");
  await page.locator("#tab-map-preparation").click();
  // 1. search rows set the centre; coordinates work too
  await page.locator("#map-search").fill("Connaught Place");
  await page.locator("#map-search").press("Enter");
  await page.locator("#map-search-list button").first().waitFor();
  assert.equal(await page.locator("#map-search-list button").count(), 2);
  await page.locator("#map-search-list button").nth(1).click();
  assert.equal(await page.locator("#map-lat").inputValue(), "22.2835137");
  await page.locator("#map-search").fill("28.6317695 N, 77.2193804 E");
  await page.locator("#map-search").press("Enter");
  await page.waitForFunction(() => document.querySelector("#map-lat").value === "28.6317695");
  // 2. the preview follows the selection on its own
  tileLog.length = 0;
  await page.waitForFunction(() => document.querySelector(".map-selection-preview.getmap-online"), null, { timeout: 15000 }).catch(async (e) => {
    console.log("DEBUG", await page.evaluate(() => ({ cls: document.querySelector(".map-selection-preview")?.className, imgs: document.querySelectorAll(".getmap-tiles img").length, status: document.querySelector("#map-preparation-status").textContent, lat: document.querySelector("#map-lat").value, poly: document.querySelectorAll("[data-requested-circle]").length })), tileLog.slice(0, 3));
    await page.screenshot({ path: path.join(shots, "debug.png") });
    throw e;
  });
  const imgs = await page.locator(".getmap-tiles img").count();
  assert.ok(imgs > 0 && imgs <= 12, `only the visible viewport is requested (${imgs} tiles)`);
  assert.ok(tileLog.length <= imgs, "no prefetch beyond the visible tiles");
  assert.equal(await page.locator("[data-requested-circle]").count(), 1);
  assert.match(await page.locator(".getmap-attribution").innerText(), /OpenStreetMap contributors/);
  assert.match(await page.locator(".getmap-chip").innerText(), /not part of the download/);
  // the terrain toggle exists only where it has an effect
  assert.equal(await page.locator(".map-optional-terrain").isVisible(), mode === "legacy");
  return { dialogs, activeID: saved.id };
}
async function offlinePreview(page, mode) {
  tileMode = "fail";
  await page.locator("#map-settings .map-radius-presets button", { hasText: "10 km" }).click();
  await page.waitForFunction(() => document.querySelector(".map-selection-preview.getmap-offline"), null, { timeout: 15000 });
  assert.match(await page.locator(".getmap-offline-note").innerText(), /Map preview needs internet\..*to scale/s);
  assert.equal(await page.locator("[data-requested-circle]").count(), 1, "the area stays visible offline");
  await page.screenshot({ path: path.join(shots, `getmap-${mode}-preview-offline.png`) });
  tileMode = "ok";
  await page.locator("#map-settings .map-radius-presets button", { hasText: "5 km" }).click();
  await page.waitForFunction(() => document.querySelector(".map-selection-preview.getmap-online"), null, { timeout: 15000 });
}
async function finishedInMyMaps(page, activeID, mode) {
  await page.locator("#getmap-library-banner").waitFor({ timeout: 30000 });
  assert.match(await page.locator("#getmap-library-banner").innerText(), /Map download finished.*current map is unchanged/s);
  assert.equal(await page.locator("#tab-maps-library").getAttribute("aria-selected"), "true");
  assert.equal(await page.evaluate(() => activeMapID), activeID, "the active map is unchanged");
  assert.equal(await page.locator(".saved-map-row.getmap-new .map-row-tag").innerText(), "New");
  await page.screenshot({ path: path.join(shots, `getmap-${mode}-finished.png`) });
}

async function legacy(context) {
  const data = path.join(work, "legacy");
  fs.mkdirSync(data);
  const base = await launch(false, data);
  const page = await context.newPage();
  const errors = [];
  page.on("pageerror", (e) => errors.push(e.message));
  const s = { jobs: 0, approvals: [], chunks: [], attempt: 0, manifest: null };
  const chunk = (key, status = "missing") => ({ key, bounds: [77.1, 28.5, 77.2, 28.6], vector: { status }, terrain: { status } });
  await page.route("**/local/map-estimate", (route) =>
    // as Command computes it: 2 areas × 20 MiB Overpass read cap + 40 MB extract + 12 MB DEM
    route.fulfill({ json: { chunks: 2, chunks_cached: 0, overpass_areas: 2, overpass_bytes: 41943040, region: "Fixture Zone", region_bytes: 40e6, region_download_bytes: 40e6, vector_bytes: 81943040, dem_tiles: 1, dem_cached: 0, terrain_bytes: 12e6, estimated_download_bytes: 93943040, estimate_kind: "estimate", free_disk_bytes: 50e9 } }),
  );
  await page.route("**/local/map-jobs", async (route) => {
    s.jobs++;
    const body = route.request().postDataJSON();
    s.manifest = { transfer: { received_bytes: 0 }, components: body.components, chunks: [chunk("a"), chunk("b")] };
    route.fulfill({ json: { id: "fixture-legacy" } });
  });
  await page.route("**/local/maps/fixture-legacy/approve-transfer", (route) => {
    s.approvals.push(route.request().postDataJSON());
    s.manifest.transfer.full_map_approved = s.approvals.at(-1).approve_full_map;
    route.fulfill({ json: { approved: true } });
  });
  await page.route("**/local/maps/fixture-legacy/manifest", (route) => route.fulfill({ json: s.manifest }));
  await page.route("**/local/maps/fixture-legacy/chunks/*", async (route) => {
    const key = route.request().url().split("/").pop();
    const { layer } = route.request().postDataJSON();
    s.chunks.push(`${s.attempt}:${layer}:${key}`);
    const c = s.manifest.chunks.find((x) => x.key === key);
    let events;
    if (layer === "vector" && key === "a") events = [{ stage: "receiving", received_bytes: 10e6 }, { stage: "receiving", received_bytes: 20e6 }, { stage: "complete" }];
    else if (layer === "vector" && s.attempt === 0) {
      await new Promise((r) => setTimeout(r, 1200)); // hold mid-transfer for the progress capture
      events = [{ stage: "receiving", received_bytes: 30e6 }, { stage: "failed", error: "regional source transfer interrupted after 30000000 of 40000000 bytes (unexpected EOF); the received part is kept and Retry continues from it" }];
    } else if (layer === "vector" && !s.spaced) {
      s.spaced = true; // Retry right after a provider attempt meets the local spacing
      events = [{ stage: "failed", error: "provider cooldown active; wait before another request" }];
    } else if (layer === "vector") events = [{ stage: "receiving", received_bytes: 52e6 }, { stage: "complete" }]; // resumes the kept 30 MB: +10 MB
    else events = [{ stage: "receiving", received_bytes: 42e6 }, { stage: "complete" }];
    // the job ledger is cumulative across attempts, as in Command
    for (const e of events) if (e.received_bytes) s.manifest.transfer.received_bytes = Math.max(s.manifest.transfer.received_bytes, e.received_bytes);
    if (events.at(-1).stage === "complete") {
      c[layer].status = "complete";
      if (layer === "terrain") c.terrain.dem_metadata = { components: s.manifest.components };
    }
    route.fulfill({ body: ndjson(events), headers: { "Content-Type": "application/x-ndjson" } });
  });
  await page.route("**/local/maps", async (route) => {
    if (route.request().method() !== "GET") return route.continue();
    const real = await (await route.fetch()).json();
    if (s.manifest?.chunks.every((c) => c.vector.status === "complete")) real.push({ id: "fixture-legacy", source: "OSM 28.6317695, 77.2193804 · 5000 m", bytes: 4096, chunks: { requested: 2, vector: 2, terrain: 2 } });
    route.fulfill({ json: real });
  });
  const { dialogs, activeID } = await common(page, base, "legacy");
  await page.locator("#include-map-terrain").check();
  await page.waitForFunction(() => /Terrain & elevation/.test(document.querySelector("#getmap-status")?.textContent || "") && /about 94 MB/.test(document.querySelector("#download-map").textContent), null, { timeout: 15000 });
  const card = await page.locator("#getmap-status").innerText();
  assert.match(card, /Estimated download\s+about 94 MB/);
  assert.match(card, /Map data via Overpass\s*2 areas · at most 21 MB read per area\s*42 MB/);
  assert.match(card, /Regional extract if Overpass fails\s*Fixture Zone\s*40 MB/);
  assert.match(card, /estimate includes the regional fallback/);
  assert.doesNotMatch(card, /up to \d/, "a non-guaranteed estimate is never called an upper bound");
  assert.match(card, /approves the full transfer without a byte cap.*stop it at any time/s);
  await page.screenshot({ path: path.join(shots, "getmap-legacy-preview-estimate.png") });
  await offlinePreview(page, "legacy");
  await page.locator("#download-map").click();
  await page.locator(".getmap-bar").waitFor();
  assert.equal(await page.locator("#download-map").innerText(), "Stop download");
  await page.waitForFunction(() => /Map data/.test(document.querySelector(".getmap-legend")?.textContent || "") && document.querySelector(".getmap-seg.done"));
  await page.screenshot({ path: path.join(shots, "getmap-legacy-progress.png") });
  // 6. failure stays here with Retry
  await page.waitForFunction(() => document.querySelector("#download-map").textContent === "Retry", null, { timeout: 15000 });
  const failed = await page.locator("#getmap-status").innerText();
  assert.match(failed, /Map download did not finish/);
  assert.match(failed, /connection to the map data provider was lost/);
  assert.match(failed, /Retry approves the full map without a byte cap/);
  assert.match(failed, /30 MB transferred this attempt/);
  assert.equal(await page.locator(".getmap-seg.failed").count(), 1);
  assert.equal(await page.evaluate(() => activeMapID), activeID);
  await page.screenshot({ path: path.join(shots, "getmap-legacy-failed.png") });
  s.attempt = 1;
  await page.locator("#download-map").click();
  await page.waitForFunction(() => /request spacing/.test(document.querySelector("#getmap-status")?.textContent || ""), null, { timeout: 15000 });
  const resumed = await page.locator("#getmap-status").innerText();
  assert.match(resumed, /Transferred for this map across attempts: 42 MB/, "Retry shows the authoritative cumulative ledger separately");
  assert.doesNotMatch(resumed, /30 MB kept/, "transferred bytes alone do not establish a retained source");
  await finishedInMyMaps(page, activeID, "legacy");
  assert.equal(s.jobs, 1, "Retry continues the same map job");
  assert.deepEqual(s.approvals, [{ approve_full_map: true }], "Retry reuses the full-map approval without writing it again");
  assert.deepEqual(s.chunks, ["0:vector:a", "0:vector:b", "0:terrain:a", "0:terrain:b", "1:vector:b", "1:vector:b"], "Retry acquires only the missing area, waiting out the provider spacing once instead of failing");
  assert.deepEqual(dialogs, [], "no approval prompt at any point");
  assert.deepEqual(errors, []);
  await page.close();
  await stop();
}

// A fresh dashboard must follow the running worker even when the other
// mode has a recoverable job. Stop must reach only that worker.
async function restoreAcrossModes(base) {
  const page = await browser.newPage();
  const legacy = { id: "radius-current", centre: [88.77, 27.37], radius_m: 10000, stage: "Downloading", detail: "area 3 of 16",
    products: { vector: { state: "active", received_bytes: 1024 } },
    vector_ready: true, usable_map_id: "radius-current", basic_coverage: "partial", basic_chunks_ready: 2, basic_chunks_total: 16 };
  const enhanced = { id: "prep-old", centre: [88.81, 27.38], radius_m: 1000, stage: "cancelled", error: "stopped" };
  let current = { active: true, mode: "legacy", state: legacy };
  const stops = [];
  await page.route("**/local/map-acquisition-active", r => r.fulfill({ json: current }));
  await page.route("**/local/map-prepare-status", r => r.fulfill({ json: { state: enhanced } }));
  await page.route("**/local/maps/radius-current/acquire-status", r => r.fulfill({ json: { state: legacy } }));
  await page.route(/\/local\/.*-cancel$/, r => {
    stops.push(new URL(r.request().url()).pathname);
    return r.fulfill({ json: { cancelled: true } });
  });
  await page.goto(base);
  await page.waitForFunction(() => GetMap.busy || GetMap.failed);
  assert.equal(await page.evaluate(() => GetMap.runId), legacy.id);
  await menuAction(page, "open-map");
  await page.locator("#tab-map-preparation").click();
  const button = page.locator("#download-map");
  assert.equal(await button.innerText(), "Stop download");
  await page.getByText(/2 of 16 areas verified/).waitFor({timeout: 5000});
  const progress = await page.locator("#getmap-status").innerText();
  assert.match(progress, /area 3 of 16/);
  assert.doesNotMatch(progress, /of 0 MB|estimate was|needs more than estimated/);
  assert.equal(await page.locator('.map-radius-presets [aria-pressed="true"]').innerText(), "10 km");
  assert.equal(await page.locator("#prep-use-legacy").isChecked(), true);
  await Promise.all([page.waitForResponse("**/acquire-cancel"), button.click()]);
  await page.waitForFunction(() => GetMap.failed?.id === "radius-current");
  assert.equal(await button.innerText(), "Retry");
  assert.deepEqual(stops, ["/local/maps/radius-current/acquire-cancel"]);

  // An active Enhanced job also wins over this tab's stale stopped Legacy record.
  enhanced.stage = "Downloading";
  current = { active: true, mode: "enhanced", state: enhanced };
  await page.reload();
  await page.waitForFunction(() => GetMap.busy || GetMap.failed);
  assert.equal(await page.evaluate(() => GetMap.runId), enhanced.id);
  assert.equal(await page.locator("#map-radius").inputValue(), "1000");
  await page.evaluate(() => GetMap.stop());
  assert.deepEqual(stops, ["/local/maps/radius-current/acquire-cancel", "/local/map-prepare-cancel"]);

  await page.evaluate(() => localStorage.clear());
  legacy.stage = "paused";
  enhanced.stage = "cancelled";
  current = { active: false, mode: "legacy", state: legacy };
  await page.reload();
  await page.waitForFunction(() => GetMap.failed);
  assert.equal(await page.evaluate(() => GetMap.runId), legacy.id);
  assert.equal(await button.textContent(), "Resume");
  await page.route("**/local/maps/radius-current/manifest", r => r.fulfill({ json: { transfer: { approved_bytes: 1e9 } } }));
  const upgrades = [];
  await page.route("**/local/maps/radius-current/approve-transfer", r => {
    upgrades.push(r.request().postDataJSON());
    return r.fulfill({ json: { approved: true } });
  });
  await page.route("**/local/maps/radius-current/acquire", r => r.fulfill({ json: { started: true } }));
  await menuAction(page, "open-map");
  await page.locator("#tab-map-preparation").click();
  assert.match(await page.locator("#getmap-status").innerText(), /Resume approves the full map without a byte cap/);
  await Promise.all([page.waitForResponse("**/maps/radius-current/acquire"), button.click()]);
  assert.deepEqual(upgrades, [{ approve_full_map: true }], "Resume updates an older numeric approval once");
  assert.equal(await button.innerText(), "Stop download");
  await page.close();

  // A completed Legacy job leaves no active selection. An older stopped
  // Enhanced job still has its own recovery endpoint.
  current = { state: "none" };
  const idle = await browser.newPage();
  await idle.route("**/local/map-acquisition-active", r => r.fulfill({ json: current }));
  await idle.route("**/local/map-prepare-status", r => r.fulfill({ json: { state: enhanced } }));
  await idle.goto(base);
  await idle.waitForFunction(() => GetMap.failed, null, { timeout: 5000 });
  assert.equal(await idle.evaluate(() => GetMap.runId), enhanced.id);
  assert.equal(await idle.locator("#download-map").textContent(), "Retry");
  for (const [mode, st] of [["legacy", legacy], ["enhanced", enhanced]]) {
    for (const [stage, recoverable, action] of [
      ["paused", false, "Resume"], ["cancelled", false, "Retry"], ["failed", true, "Retry"],
      ["failed", false, null], ["complete", false, null],
    ]) {
      current = { mode, active: false, state: { ...st, stage, recoverable } };
      await idle.evaluate(async () => {
        GetMap.reset(true);
        localStorage.removeItem("gnss-getmap-last");
        await GetMap.restore();
      });
      assert.equal(await idle.evaluate(() => GetMap.busy), false);
      assert.equal(await idle.evaluate(() => GetMap.runId), action ? st.id : null);
      if (action) {
        assert.equal(await idle.locator("#download-map").textContent(), action);
        assert.equal(await idle.locator("#prep-use-legacy").isChecked(), mode === "legacy");
        if (stage === "cancelled") assert.match(await idle.locator("#getmap-status").textContent(), /Map download stopped/);
      }
    }
  }
  // A failed boundary probe is not proof of a transfer-limit violation.
  for (const [error, expected] of [
    ["regional source size unavailable — cannot verify a boundary plan within 1 GB", /could not verify the size/],
    ["regional sources need more bytes than remain under the approved map transfer limit", /exceeds the allowance set by the requesting client/],
    ["no bounded regional source plan covers this area within the combined 1 GB source limit", /could not find regional sources/],
  ]) {
    current = { mode: "enhanced", active: false, state: { ...enhanced, stage: "failed", error, recoverable: true,
      centre: [88.77247, 27.37681], radius_m: 5000 } };
    await idle.evaluate(async () => {
      GetMap.reset(true);
      localStorage.removeItem("gnss-getmap-last");
      await GetMap.restore();
    });
    assert.match(await idle.locator("#getmap-status").textContent(), expected);
    assert.equal(await idle.locator("#map-preparation-status").textContent(), "5000 m radius");
    assert.equal(await idle.locator("#download-map").textContent(), "Retry");
  }
  await idle.close();
}

async function enhanced(context) {
  const data = path.join(work, "enhanced");
  fs.mkdirSync(data);
  const base = await launch(true, data);
  await restoreAcrossModes(base);
  const page = await context.newPage();
  const errors = [];
  page.on("pageerror", (e) => errors.push(e.message));
  const s = { packInstalled: false, packPolls: 0, starts: [], polls: 0, attempt: 0, packStarts: 0 };
  await page.route("**/local/preparation-pack", (route) =>
    route.fulfill({ json: { active: s.packInstalled ? { dir: "gnss-prep-pack-1.1.0", version: "1.1.0", valid: true } : null, packs: [] } }),
  );
  await page.route("**/local/map-prepare-estimate", (route) =>
    route.fulfill({ json: { region: "Northern Zone", region_bytes: 226e6, region_download_bytes: 226e6, dem_tiles: 1, dem_cached: 0, dem_download_bytes: 12.6e6, landcover_tiles: 1, landcover_cached: 0, landcover_download_bytes: 125.8e6, tools_required: !s.packInstalled, tools_download_bytes: s.packInstalled ? 0 : 47.7e6, estimated_download_bytes: (s.packInstalled ? 0 : 47.7e6) + 364.4e6, estimated_storage_bytes: 503e6, free_disk_bytes: 212e9 } }),
  );
  await page.route("**/local/preparation-pack-download", (route) => {
    assert.equal(route.request().postDataJSON().approve_full_map, true);
    s.packStarts++;
    route.fulfill({ json: { started: true } });
  });
  await page.route("**/local/preparation-pack-download-status", (route) => {
    s.packPolls++;
    const done = s.packPolls >= 3;
    if (done) s.packInstalled = true;
    route.fulfill({ json: { stage: done ? "complete" : "downloading", received_bytes: Math.min(47.7e6, s.packPolls * 20e6), total_bytes: 47.7e6 } });
  });
  await page.route("**/local/map-prepare", (route) => {
    s.starts.push(route.request().postDataJSON());
    s.polls = 0;
    route.fulfill({ json: { started: true, job: "prep-fixture" } });
  });
  // the real Format 2 map the scripted job "publishes" on success
  const zip = path.join(fixtureDir(), "enhanced.gmap.zip");
  const imported = await (await fetch(base + "/local/map-package", { method: "POST", headers: { "Content-Type": "application/octet-stream" }, body: fs.readFileSync(zip) })).json();
  await page.route("**/local/map-prepare-status", (route) => {
    s.polls++;
    const P = (map_data, terrain, landcover, features, quality) => ({ map_data, terrain, landcover, features, quality });
    const part = (state, received_bytes = 0, retained_bytes = 0) => ({ state, received_bytes, retained_bytes });
    let st;
    if (s.attempt === 0) {
      st = s.polls < 3 ? { stage: "Downloading geographical data", products: P(part("active", s.polls * 60e6), part("waiting"), part("waiting"), part("waiting"), part("waiting")) }
        : { stage: "failed", error: "DEM provider transfer interrupted after 6000000 of 12000000 bytes (no data for 1m30s); the received part is kept and Retry continues from it", products: P(part("done", 131e6), part("failed", 8e6, 6e6), part("waiting"), part("waiting"), part("waiting")) };
    } else {
      const steps = [
        { stage: "Downloading geographical data", products: P(part("active", 95e6), part("waiting"), part("waiting"), part("waiting"), part("waiting")) },
        { stage: "Preparing terrain & elevation", products: P(part("done", 95e6), part("done", 12e6), part("active", 140e6), part("done"), part("waiting")) },
        { stage: "Checking map quality", products: P(part("done", 95e6), part("done", 12e6), part("done", 145e6), part("done"), part("active")) },
        { stage: "complete", map_id: imported.id, missing: [], products: P(part("done", 95e6), part("done", 12e6), part("done", 145e6), part("done"), part("done")) },
      ];
      st = steps[Math.min(s.polls - 1, steps.length - 1)];
    }
    route.fulfill({ json: { state: { id: "prep-fixture", ...st }, transfer: {} } });
  });
  const { dialogs, activeID } = await common(page, base, "enhanced");
  await page.waitForFunction(() => /Preparation tools/.test(document.querySelector("#getmap-status")?.textContent || "") && /Download map · about 412 MB/.test(document.querySelector("#download-map").textContent), null, { timeout: 15000 });
  const card = await page.locator("#getmap-status").innerText();
  assert.match(card, /Preparation tools\s*one-time\s*48 MB/);
  assert.match(card, /Map data\s*Northern Zone region extract\s*226 MB/);
  assert.match(card, /approves the full transfer without a byte cap/);
  await page.screenshot({ path: path.join(shots, "getmap-enhanced-preview-estimate.png") });
  await offlinePreview(page, "enhanced");
  await page.locator("#download-map").click();
  await page.waitForFunction(() => /Map data/.test(document.querySelector(".getmap-legend")?.textContent || "") && document.querySelector(".getmap-seg.done"), null, { timeout: 20000 });
  assert.equal(s.packStarts, 1, "the tools come with the same approval");
  await page.screenshot({ path: path.join(shots, "getmap-enhanced-progress.png") });
  await page.waitForFunction(() => document.querySelector("#download-map").textContent === "Retry", null, { timeout: 20000 });
  const failed = await page.locator("#getmap-status").innerText();
  assert.match(failed, /connection to the map data provider was lost/);
  assert.match(failed, /8\.0 MB transferred this attempt · 6\.0 MB partial source, unverified/);
  await page.screenshot({ path: path.join(shots, "getmap-enhanced-failed.png") });
  // bounded rendering: phone width and Night appearance, no horizontal overflow
  await page.setViewportSize({ width: 390, height: 844 });
  await page.evaluate(() => document.documentElement.setAttribute("data-appearance", "night"));
  await page.waitForTimeout(300);
  const overflow = await page.evaluate(() => {
    const body = document.querySelector("#map-settings .map-modal-body");
    const bad = [...document.querySelectorAll("#getmap-status, #getmap-status *, .getmap-overlay *")].filter((e) => e.getBoundingClientRect().right > body.getBoundingClientRect().right + 1 && getComputedStyle(e).position !== "absolute");
    return { scroll: body.scrollWidth > body.clientWidth + 1, bad: bad.slice(0, 3).map((e) => e.className || e.tagName) };
  });
  assert.deepEqual(overflow, { scroll: false, bad: [] }, "Get a Map cards fit a 390 px dialog");
  await page.locator("#getmap-status").scrollIntoViewIfNeeded();
  await page.screenshot({ path: path.join(shots, "getmap-enhanced-failed-narrow-night.png") });
  await page.evaluate(() => document.documentElement.removeAttribute("data-appearance"));
  await page.setViewportSize({ width: 1280, height: 860 });
  s.attempt = 1;
  await page.locator("#download-map").click();
  await page.waitForFunction(() => /estimate was/.test(document.querySelector("#getmap-status")?.textContent || ""), null, { timeout: 20000 });
  assert.match(await page.locator("#getmap-status").innerText(), /needs more than estimated\. Command continues without asking again/);
  await page.screenshot({ path: path.join(shots, "getmap-enhanced-over-estimate.png") });
  await finishedInMyMaps(page, activeID, "enhanced");
  assert.equal(s.starts.length, 2);
  for (const b of s.starts) assert.equal(b.approve_full_map, true, "the complete map is approved");
  assert.deepEqual(s.starts[0], s.starts[1], "Retry repeats the unchanged acquisition");
  assert.equal(s.packStarts, 1, "installed tools are not downloaded again");
  // Download pressed straight after a radius change: the button no longer
  // shows the previous size, and one press downloads the new radius.
  await page.locator("#tab-map-preparation").click();
  const unpressed = "#map-settings .map-radius-presets button[aria-pressed='false']:not([data-radius-m=''])";
  await page.locator(unpressed).first().click();
  await page.waitForFunction(() => /Download map · about/.test(document.querySelector("#download-map").textContent), null, { timeout: 20000 });
  const other = page.locator(unpressed).last();
  const wanted = Number(await other.getAttribute("data-radius-m"));
  await other.click();
  assert.equal(await page.locator("#download-map").textContent(), "Download map", "the previous size is not offered for the new radius");
  await Promise.all([
    page.waitForResponse("**/local/map-prepare", { timeout: 20000 }),
    page.locator("#download-map").click(),
  ]);
  await page.waitForFunction(() => document.querySelector("#download-map").textContent === "Stop download", null, { timeout: 20000 });
  assert.equal(s.starts.length, 3, "one press starts the download");
  assert.equal(s.starts[2].radius_m, wanted, "the new radius is downloaded");
  await page.locator("#getmap-library-banner").waitFor({ timeout: 30000 });
  await page.waitForTimeout(1200);
  assert.equal(s.starts.length, 3, "nothing else starts");
  // Size alone never blocks approval. Use a response fixture, never a large body.
  await page.route("**/local/map-prepare-estimate", route => route.fulfill({ json: {
    region: "Large region", estimated_download_bytes: 1_725_209_808, region_download_bytes: 1_725_209_808,
    dem_tiles: 0, dem_cached: 0, landcover_tiles: 0, landcover_cached: 0, estimated_storage_bytes: 2e9,
  } }));
  await page.locator("#tab-map-preparation").click();
  await page.locator(unpressed).first().click();
  await page.getByRole("button", {name: "Download map · about 1.7 GB", exact: true}).waitFor();
  assert.equal(await page.locator("#download-map").isEnabled(), true);
  assert.match(await page.locator("#getmap-status").innerText(), /without a byte cap/);
  await page.screenshot({ path: path.join(shots, "getmap-enhanced-large-estimate.png") });
  const unsupported = "The requested region needs more than three extracts.";
  await page.route("**/local/map-prepare-estimate", route => route.fulfill({ json: { unsupported } }));
  await page.locator("#tab-map-preparation").click();
  await page.locator(unpressed).first().click();
  await page.getByText(unsupported, { exact: true }).waitFor();
  assert.equal(await page.locator("#download-map").isDisabled(), true);
  assert.equal(s.starts.length, 3, "a rejected plan spends no transfer");
  assert.deepEqual(dialogs, [], "no approval prompt at any point");
  assert.deepEqual(errors, []);
  await page.close();
  await stop();
}

(async () => {
  tiles = http.createServer((req, res) => {
    tileLog.push(req.url);
    if (tileMode === "fail") {
      res.writeHead(503);
      return res.end();
    }
    res.writeHead(200, { "Content-Type": "image/png", "Cache-Control": "no-store" });
    res.end(PNG);
  });
  tiles.listen(0, "127.0.0.1");
  await once(tiles, "listening");
  browser = await chromium.launch({ executablePath: process.env.GNSS_CHROMIUM || undefined, headless: true, args: ["--no-sandbox"] });
  const context = await browser.newContext({ viewport: { width: 1280, height: 860 } });
  await legacy(context);
  await context.clearCookies();
  await enhanced(await browser.newContext({ viewport: { width: 1280, height: 860 } }));
  await browser.close();
  tiles.close();
  console.log("Get a Map flow: six improvements verified in legacy and enhanced modes; screenshots in", shots);
})().catch(async (e) => {
  console.error(e);
  await stop().catch(() => {});
  await browser?.close().catch(() => {});
  tiles?.close();
  process.exit(1);
});
