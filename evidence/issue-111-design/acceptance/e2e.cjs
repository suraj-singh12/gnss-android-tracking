// #111 real-provider end-to-end acceptance for Get a Map, one map mode per run.
// Real Command binary, real providers (Nominatim, OSM tiles, Overpass /
// Geofabrik, Skadi, ESA WorldCover, official preparation-pack release), real
// Chromium with video. Records screenshots, a metrics JSON and the video.
//
// usage: node e2e.cjs <legacy|enhanced> <command-binary> <out-dir>
"use strict";
const fs = require("node:fs"), path = require("node:path"), os = require("node:os"), net = require("node:net");
const { spawn } = require("node:child_process"), { once } = require("node:events");
const repo = process.env.GNSS_REPO || "/projects/sandbox/wt/111";
const { chromium } = require(process.env.GNSS_PLAYWRIGHT_MODULE || "playwright");
const { menuAction } = require(path.join(repo, "test-tools/integration/menu-actions.cjs"));
const [, , mode, binary, outDir] = process.argv;
const label = process.env.GNSS_E2E_LABEL || mode;
const out = path.resolve(outDir, label);
fs.mkdirSync(out, { recursive: true });
const metrics = { mode, label, proxy: process.env.GNSS_E2E_PROXY || null, started: new Date().toISOString(), steps: [] };
const log = (m, extra) => {
  const line = { t: new Date().toISOString(), m, ...(extra || {}) };
  metrics.steps.push(line);
  console.log(`[${label}] ${m}`, extra ? JSON.stringify(extra) : "");
};
const save = () => fs.writeFileSync(path.join(out, "metrics.json"), JSON.stringify(metrics, null, 2));
async function freePort() {
  const s = net.createServer(); s.listen(0, "127.0.0.1"); await once(s, "listening");
  const p = s.address().port; await new Promise((r) => s.close(r)); return p;
}
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
(async () => {
  // data stays next to the evidence (the sandbox clears /tmp between steps)
  const data = path.join(process.env.GNSS_E2E_DATA || "/projects/sandbox/work/e2e-data", label);
  fs.rmSync(data, { recursive: true, force: true });
  fs.mkdirSync(data, { recursive: true });
  const port = await freePort(), phone = await freePort();
  const cmd = spawn(binary, ["-db", path.join(data, "command.sqlite"), "-ingest-listen", "127.0.0.1:" + phone, "-dashboard-listen", "127.0.0.1:" + port, ...(mode === "enhanced" ? ["-enhanced-map"] : [])], { env: { ...process.env, ...(process.env.GNSS_E2E_PROXY ? { HTTPS_PROXY: process.env.GNSS_E2E_PROXY, HTTP_PROXY: process.env.GNSS_E2E_PROXY } : {}) }, stdio: ["ignore", fs.openSync(path.join(out, "command.log"), "w"), fs.openSync(path.join(out, "command.log"), "a")] });
  const base = "http://127.0.0.1:" + port;
  for (let i = 0; i < 100; i++) { try { if ((await fetch(base + "/local/state")).ok) break; } catch {} await sleep(100); }
  metrics.capability = await (await fetch(base + "/local/enhanced-map-capability")).json();
  metrics.packs_before = (await (await fetch(base + "/local/preparation-pack")).json()).active || null;
  const browser = await chromium.launch({ headless: true, args: ["--no-sandbox"] });
  const context = await browser.newContext({ viewport: { width: 1280, height: 860 }, recordVideo: { dir: out, size: { width: 1280, height: 860 } } });
  const page = await context.newPage();
  const dialogs = [], errors = [];
  page.on("dialog", (d) => { dialogs.push(d.message()); d.dismiss(); });
  page.on("pageerror", (e) => errors.push(e.message));
  const tiles = new Set();
  page.on("request", (r) => { if (r.url().startsWith("https://tile.openstreetmap.org/")) tiles.add(r.url()); });
  let shot = 0;
  const snap = async (name) => { await sleep(300); await page.screenshot({ path: path.join(out, `${String(++shot).padStart(2, "0")}-${name}.png`) }); };
  await page.goto(base);
  await sleep(1500);
  // the operator's current map, which no acquisition may replace
  const cur = await (await fetch(base + "/local/maps", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ source: "Operator's current field map", data: { type: "FeatureCollection", features: [{ type: "Feature", properties: { highway: "track" }, geometry: { type: "LineString", coordinates: [[77.205, 28.62], [77.23, 28.64]] } }] } }) })).json();
  await page.evaluate(async (id) => { await refreshMaps(id); await loadSavedMap(id); }, cur.id);
  metrics.active_map = cur.id;
  await menuAction(page, "open-map");
  await page.locator("#tab-map-preparation").click();
  await snap("get-a-map-open");
  // 1. real place search
  await page.locator("#map-search").fill("Connaught Place");
  await page.locator("#map-search").press("Enter");
  await page.waitForFunction(() => !/Searching/.test(document.querySelector("#map-preparation-status").textContent) && (document.querySelectorAll("#map-search-list button").length || /Found/.test(document.querySelector("#map-preparation-status").textContent)), null, { timeout: 30000 });
  metrics.search_results = await page.locator("#map-search-list button").allInnerTexts();
  await snap("search-results");
  if (await page.locator("#map-search-list button").count()) await page.locator("#map-search-list button").first().click();
  metrics.centre = { lat: await page.locator("#map-lat").inputValue(), lon: await page.locator("#map-lon").inputValue() };
  log("centre from search", metrics.centre);
  await page.locator("#map-settings .map-radius-presets button", { hasText: "1 km" }).click();
  if (mode === "legacy") await page.locator("#include-map-terrain").check();
  // 2. geographic preview + 3. estimate
  await page.waitForFunction(() => document.querySelector(".map-selection-preview.getmap-online, .map-selection-preview.getmap-offline"), null, { timeout: 60000 });
  await page.waitForFunction(() => /Download map ·|could not be estimated/.test(document.querySelector("#download-map").textContent + (document.querySelector("#getmap-status")?.textContent || "")), null, { timeout: 90000 });
  metrics.preview = { online: await page.locator(".getmap-online").count() === 1, tiles_requested: tiles.size };
  metrics.estimate = { button: await page.locator("#download-map").innerText(), card: await page.locator("#getmap-status").innerText() };
  log("preview and estimate", metrics.preview);
  await page.locator("#map-preview").scrollIntoViewIfNeeded();
  await snap("preview");
  await page.locator("#getmap-status").scrollIntoViewIfNeeded();
  await snap("estimate-single-approval");
  save();
  // 4. download, then stop part-way to prove Retry reuse
  const ledger = async () => {
    if (mode === "legacy") {
      const jobs = (await (await fetch(base + "/local/maps")).json()).filter((m) => m.chunks);
      const out = [];
      for (const m of jobs) {
        const man = await (await fetch(`${base}/local/maps/${m.id}/manifest`)).json();
        out.push({ id: m.id, source: m.source, received: man.transfer?.received_bytes || 0, approved: man.transfer?.approved_bytes, current_source: man.transfer?.current_source, vector: man.chunks.filter((c) => c.vector.status === "complete").length, terrain: man.chunks.filter((c) => c.terrain.status === "complete").length, chunks: man.chunks.length });
      }
      return out;
    }
    const st = (await (await fetch(base + "/local/map-prepare-status")).json()).state;
    const pack = await (await fetch(base + "/local/preparation-pack-download-status")).json();
    return { id: st?.id, stage: st?.stage, products: st?.products, pack: { stage: pack.stage, received: pack.received_bytes, total: pack.total_bytes } };
  };
  const t0 = Date.now();
  await page.locator("#download-map").click();
  log("download pressed (the single approval)");
  await page.locator(".getmap-bar").waitFor({ timeout: 60000 });
  await snap("progress-start");
  // stop once a large part is visibly in progress
  const stopAt = Date.now() + 15 * 60_000;
  let stopped = false;
  for (;;) {
    await sleep(3000);
    const txt = await page.locator("#getmap-status").innerText().catch(() => "");
    const btn = await page.locator("#download-map").innerText();
    const active = await page.evaluate(() => {
      const li = [...document.querySelectorAll(".getmap-legend li.active")].map((l) => l.textContent);
      return li.join(" | ");
    });
    if (btn !== "Stop download") break; // finished or failed by itself
    const m = /Map data.*?([\d.]+) MB of ([\d.]+) MB/.exec(active);
    if (!stopped && m && +m[1] > Math.min(40, +m[2] * 0.3)) {
      metrics.before_stop = await ledger();
      await snap("progress-mid");
      await page.locator("#download-map").click();
      stopped = true;
      log("stop pressed mid-transfer", { active });
      await page.waitForFunction(() => document.querySelector("#download-map").textContent === "Retry", null, { timeout: 120000 });
      await sleep(1500);
      metrics.after_stop = await ledger();
      await snap("stopped-retry");
      break;
    }
    if (Date.now() > stopAt) break;
  }
  if (!stopped) log("transfer finished before a mid-transfer stop was possible");
  metrics.stop_run_ms = Date.now() - t0;
  save();
  // 6. Retry the unchanged acquisition: no approval prompt, verified data reused
  const t1 = Date.now();
  if ((await page.locator("#download-map").innerText()) === "Retry") {
    await page.locator("#download-map").click();
    log("retry pressed");
    await page.waitForTimeout(4000);
    await snap("retry-progress");
  }
  // wait for completion or failure
  for (;;) {
    await sleep(3000);
    if (await page.locator("#getmap-library-banner").count()) break;
    const btn = await page.locator("#download-map").innerText();
    if (btn === "Retry") {
      metrics.retry_failure = await page.locator("#getmap-status").innerText();
      metrics.retry_failure_technical = await page.locator("#getmap-status .getmap-technical pre").textContent().catch(() => "");
      await snap("retry-failed");
      log("retry ended in failure", { text: metrics.retry_failure.slice(0, 400) });
      break;
    }
    if (Date.now() - t1 > 40 * 60_000) { log("retry timeout"); break; }
    if ((Date.now() - t1) % 60000 < 3000) await snap("progress");
  }
  metrics.retry_ms = Date.now() - t1;
  metrics.after_retry = await ledger();
  if (metrics.retry_failure && process.env.GNSS_E2E_RECOVER) {
    // a second Retry while Overpass is still down: the kept extract is reused
    const tA = Date.now();
    await page.locator("#download-map").click();
    log("second retry pressed (Overpass still unavailable)");
    await page.waitForFunction(() => document.querySelector("#download-map").textContent === "Retry", null, { timeout: 20 * 60_000 });
    metrics.second_retry = { ms: Date.now() - tA, ledger: await ledger(), text: await page.locator("#getmap-status").innerText() };
    await snap("second-retry-failed");
    // Overpass comes back: Retry completes the same map with the same approval
    fs.writeFileSync(path.join(__dirname, "allow-overpass"), "");
    log("Overpass available again");
    const tB = Date.now();
    metrics.recovery_attempts = [];
    for (let attempt = 1; attempt <= 4; attempt++) {
      const ta = Date.now();
      await page.locator("#download-map").click();
      let outcome = "timeout";
      for (;;) {
        await sleep(3000);
        if (await page.locator("#getmap-library-banner").count()) { outcome = "finished"; break; }
        if ((await page.locator("#download-map").innerText()) === "Retry") { outcome = "failed"; break; }
        if (Date.now() - ta > 8 * 60_000) break;
      }
      const technical = outcome === "failed" ? await page.locator("#getmap-status .getmap-technical pre").textContent().catch(() => "") : "";
      metrics.recovery_attempts.push({ attempt, outcome, ms: Date.now() - ta, technical });
      log("recovery retry", { attempt, outcome, technical: technical.slice(0, 200) });
      if (outcome !== "failed") break;
      await sleep(15000); // an operator would read the message before retrying
    }
    metrics.recovery = { ms: Date.now() - tB, ledger: await ledger() };
    log("recovery retry ended", { finished: !!(await page.locator("#getmap-library-banner").count()) });
  }
  if (await page.locator("#getmap-library-banner").count()) {
    // 5. completion in My Maps, active map unchanged
    metrics.finished = {
      banner: await page.locator("#getmap-library-banner").innerText(),
      my_maps_selected: (await page.locator("#tab-maps-library").getAttribute("aria-selected")) === "true",
      active_unchanged: (await page.evaluate(() => activeMapID)) === cur.id,
      new_row: await page.locator(".saved-map-row.getmap-new strong").innerText().catch(() => ""),
    };
    log("finished", metrics.finished);
    await snap("finished-my-maps");
    // cache reuse: a nearby second map
    await page.locator("#tab-map-preparation").click();
    // a nearby second map: Custom 2 km around the same centre
    await page.locator("#map-settings .map-radius-presets button", { hasText: "Custom" }).click();
    await page.locator("#map-radius").fill("2000");
    await page.locator("#map-radius").dispatchEvent("input");
    await page.locator("#map-radius").dispatchEvent("change");
    await page.waitForFunction(() => /Download map ·|could not be estimated/.test(document.querySelector("#download-map").textContent), null, { timeout: 90000 });
    metrics.reuse_estimate = { button: await page.locator("#download-map").innerText(), card: await page.locator("#getmap-status").innerText() };
    await page.locator("#getmap-status").scrollIntoViewIfNeeded();
    await snap("reuse-estimate");
    const t2 = Date.now();
    const before = mode === "legacy" ? null : await ledger();
    await page.locator("#download-map").click();
    for (;;) {
      await sleep(3000);
      if ((await page.locator("#getmap-library-banner").count()) && !(await page.locator("#tab-map-preparation").getAttribute("aria-selected")).includes("true")) break;
      if ((await page.locator("#download-map").innerText()) === "Retry") { metrics.reuse_failure = await page.locator("#getmap-status").innerText(); break; }
      if (Date.now() - t2 > 30 * 60_000) break;
    }
    metrics.reuse_ms = Date.now() - t2;
    metrics.reuse_after = await ledger();
    await snap("reuse-finished");
  }
  metrics.dialogs = dialogs;
  metrics.page_errors = errors;
  metrics.preview.tiles_total = tiles.size;
  metrics.libraries = await (await fetch(base + "/local/maps")).json();
  metrics.ended = new Date().toISOString();
  save();
  await context.close();
  await browser.close();
  cmd.kill();
  log("done");
  save();
})().catch((e) => { metrics.error = e.stack; save(); console.error(e); process.exit(1); });
