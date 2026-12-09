// #111 Gangtok check: real place search and geographic preview in both modes.
// Real Command and Chromium, live Nominatim and OSM tiles. Stops at the size
// card: no acquisition is started (asserted from the browser's requests).
// usage: node gangtok.cjs <command-binary> <out-dir>
"use strict";
const fs = require("node:fs"), path = require("node:path"), net = require("node:net");
const { spawn } = require("node:child_process"), { once } = require("node:events");
const repo = process.env.GNSS_REPO || "/projects/sandbox/wt/111";
const { chromium } = require(process.env.GNSS_PLAYWRIGHT_MODULE || "playwright");
const { menuAction } = require(path.join(repo, "test-tools/integration/menu-actions.cjs"));
const [, , binary, outDir] = process.argv;
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
async function freePort() { const s = net.createServer(); s.listen(0, "127.0.0.1"); await once(s, "listening"); const p = s.address().port; await new Promise((r) => s.close(r)); return p; }
(async () => {
  const report = { binary_sha: process.env.SOURCE_REVISION || "", runs: [] };
  const browser = await chromium.launch({ headless: true, args: ["--no-sandbox"] });
  for (const mode of ["legacy", "enhanced"]) {
    const out = path.join(outDir, "gangtok-" + mode);
    fs.rmSync(out, { recursive: true, force: true });
    fs.mkdirSync(out, { recursive: true });
    const data = path.join("/projects/sandbox/work/e2e-data", "gangtok-" + mode);
    fs.rmSync(data, { recursive: true, force: true });
    fs.mkdirSync(data, { recursive: true });
    const port = await freePort(), phone = await freePort();
    const cmd = spawn(binary, ["-db", path.join(data, "c.sqlite"), "-ingest-listen", "127.0.0.1:" + phone, "-dashboard-listen", "127.0.0.1:" + port, ...(mode === "enhanced" ? ["-enhanced-map"] : [])], { stdio: "ignore" });
    const base = "http://127.0.0.1:" + port;
    for (let i = 0; i < 100; i++) { try { if ((await fetch(base + "/local/state")).ok) break; } catch {} await sleep(100); }
    const ctx = await browser.newContext({ viewport: { width: 1280, height: 860 }, recordVideo: { dir: out, size: { width: 1280, height: 860 } } });
    const page = await ctx.newPage();
    const run = { mode, local_calls: [], tiles: new Set(), dialogs: [], errors: [] };
    page.on("dialog", (d) => { run.dialogs.push(d.message()); d.dismiss(); });
    page.on("pageerror", (e) => run.errors.push(e.message));
    page.on("request", (r) => {
      const u = new URL(r.url());
      if (u.hostname === "tile.openstreetmap.org") run.tiles.add(u.pathname);
      if (u.pathname.startsWith("/local/") && r.method() === "POST") run.local_calls.push(u.pathname);
    });
    let n = 0;
    const snap = async (name) => { await sleep(400); await page.screenshot({ path: path.join(out, `${String(++n).padStart(2, "0")}-${name}.png`) }); };
    await page.goto(base);
    await sleep(1500);
    await menuAction(page, "open-map");
    await page.locator("#tab-map-preparation").click();
    await page.locator("#map-search").fill("Gangtok");
    await page.locator("#map-search").press("Enter");
    await page.waitForFunction(() => !/Searching/.test(document.querySelector("#map-preparation-status").textContent) && (document.querySelectorAll("#map-search-list button").length || /Found|No places|unavailable/.test(document.querySelector("#map-preparation-status").textContent)), null, { timeout: 60000 });
    run.results = await page.locator("#map-search-list button").allInnerTexts();
    run.status_after_search = await page.locator("#map-preparation-status").innerText();
    await snap("search-results");
    if (run.results.length) await page.locator("#map-search-list button").first().click();
    run.centre = { lat: await page.locator("#map-lat").inputValue(), lon: await page.locator("#map-lon").inputValue() };
    await page.locator("#map-settings .map-radius-presets button", { hasText: "5 km" }).click();
    await page.waitForFunction(() => document.querySelector(".map-selection-preview.getmap-online, .map-selection-preview.getmap-offline"), null, { timeout: 60000 });
    await page.waitForFunction(() => /Download map ·|could not be estimated/.test(document.querySelector("#download-map").textContent + (document.querySelector("#getmap-status")?.textContent || "")), null, { timeout: 120000 });
    await sleep(1500);
    run.preview = {
      online: (await page.locator(".map-selection-preview.getmap-online").count()) === 1,
      tile_images: await page.locator(".getmap-tiles img").count(),
      label: await page.locator("#map-preview-label").innerText().catch(() => ""),
      attribution: await page.locator(".getmap-attribution").innerText().catch(() => ""),
      area_drawn: (await page.locator("[data-requested-circle]").count()) === 1,
    };
    await page.locator("#map-preview").scrollIntoViewIfNeeded();
    await snap("preview");
    run.size_card = await page.locator("#getmap-status").innerText();
    run.button = await page.locator("#download-map").innerText();
    await page.locator("#getmap-status").scrollIntoViewIfNeeded();
    await snap("size-card");
    // the area changes, and the preview follows it
    await page.locator("#map-settings .map-radius-presets button", { hasText: "10 km" }).click();
    await page.waitForFunction(() => /10 km radius/.test(document.querySelector("#map-preview-label")?.textContent || ""), null, { timeout: 30000 });
    await page.waitForFunction(() => document.querySelector(".map-selection-preview.getmap-online"), null, { timeout: 30000 }).catch(() => {});
    await sleep(1500);
    await page.locator("#map-preview").scrollIntoViewIfNeeded();
    await snap("preview-10km");
    const acquisition = run.local_calls.filter((p) => /map-jobs|map-prepare$|\/chunks\/|approve-transfer|preparation-pack-download$/.test(p));
    run.acquisition_calls = acquisition;
    run.tiles = run.tiles.size;
    report.runs.push(run);
    await ctx.close();
    cmd.kill();
    console.log(mode, JSON.stringify({ results: run.results.length, centre: run.centre, online: run.preview.online, tiles: run.tiles, button: run.button, acquisition: acquisition.length, dialogs: run.dialogs.length, errors: run.errors.length }));
  }
  fs.writeFileSync(path.join(outDir, "gangtok-report.json"), JSON.stringify(report, null, 2));
  await browser.close();
  const bad = report.runs.filter((r) => !r.results.length || !r.preview.online || !r.preview.area_drawn || r.acquisition_calls.length || r.dialogs.length || r.errors.length);
  if (bad.length) { console.error("FAILED", bad.map((r) => r.mode)); process.exit(1); }
})().catch((e) => { console.error(e); process.exit(1); });
