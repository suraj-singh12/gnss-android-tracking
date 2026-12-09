// #111 before/after captures of Get a Map in both modes.
// usage: node before-after.cjs <before-binary> <after-binary> <pack-fixture-dir> <out-dir>
// "before" = dev 8717e23 (the PR parent); "after" = this branch. Place search is
// served from a recorded real Nominatim answer so both builds see the same
// results; everything else is the real application. The legacy rows include a
// real 1 km acquisition (Overpass / Skadi) to show progress and completion.
"use strict";
const fs = require("node:fs"), path = require("node:path"), os = require("node:os"), net = require("node:net");
const { spawn } = require("node:child_process"), { once } = require("node:events");
const repo = process.env.GNSS_REPO || "/projects/sandbox/wt/111";
const { chromium } = require(process.env.GNSS_PLAYWRIGHT_MODULE || "playwright");
const { menuAction } = require(path.join(repo, "test-tools/integration/menu-actions.cjs"));
const [, , beforeBin, afterBin, packs, outDir] = process.argv;
const RESULTS = [
  { display_name: "Connaught Place, New Delhi, Delhi, 110001, India", lat: "28.6317695", lon: "77.2193804" },
  { display_name: "康樂廣場 Connaught Place, 政府山 Government Hill, 中環 Central, 中西區 Central and Western District, 香港島 Hong Kong Island, 香港 Hong Kong, 中国", lat: "22.2833434", lon: "114.1593819" },
  { display_name: "康樂廣場 Connaught Place, 中環 Central, 中西區 Central and Western District, 香港島 Hong Kong Island, 香港 Hong Kong, 中国", lat: "22.2835137", lon: "114.1590761" },
];
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
async function freePort() { const s = net.createServer(); s.listen(0, "127.0.0.1"); await once(s, "listening"); const p = s.address().port; await new Promise((r) => s.close(r)); return p; }
async function run(label, bin, enhanced, browser, notes) {
  const out = path.join(outDir, label);
  fs.mkdirSync(out, { recursive: true });
  const data = fs.mkdtempSync(path.join(os.tmpdir(), "ba-"));
  if (enhanced) fs.cpSync(packs, path.join(data, "packs"), { recursive: true });
  const port = await freePort(), phone = await freePort();
  const cmd = spawn(bin, ["-db", path.join(data, "c.sqlite"), "-ingest-listen", "127.0.0.1:" + phone, "-dashboard-listen", "127.0.0.1:" + port, ...(enhanced ? ["-enhanced-map"] : [])], { stdio: "ignore" });
  const base = "http://127.0.0.1:" + port;
  for (let i = 0; i < 100; i++) { try { if ((await fetch(base + "/local/state")).ok) break; } catch {} await sleep(100); }
  const cur = await (await fetch(base + "/local/maps", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ source: "Operator's current field map", data: { type: "FeatureCollection", features: [{ type: "Feature", properties: { highway: "track" }, geometry: { type: "LineString", coordinates: [[77.205, 28.62], [77.23, 28.64]] } }] } }) })).json();
  const ctx = await browser.newContext({ viewport: { width: 1280, height: 860 } });
  const page = await ctx.newPage();
  page.on("dialog", (d) => { notes.push(`${label}: dialog "${d.message().slice(0, 160)}"`); d.accept(); });
  await page.route("**/local/map-search", (r) => r.fulfill({ json: RESULTS }));
  await page.goto(base);
  await sleep(1500);
  await page.evaluate(async (id) => { await refreshMaps(id); await loadSavedMap(id); }, cur.id);
  await menuAction(page, "open-map");
  await page.locator("#tab-map-preparation").click();
  await sleep(800);
  const snap = async (n) => { await sleep(400); await page.screenshot({ path: path.join(out, n + ".png") }); };
  await snap("1-open");
  await page.locator("#map-search").fill("Connaught Place");
  await page.locator("#search-map").click();
  await sleep(1500);
  await snap("2-search-results");
  if (await page.locator("#map-search-list button").count()) await page.locator("#map-search-list button").first().click();
  else await page.locator("#map-search-results").selectOption({ index: 1 });
  await page.locator("#map-settings .map-radius-presets button", { hasText: "1 km" }).click();
  // before builds need the preview requested; after builds preview on their own
  if (!(await page.evaluate(() => !!globalThis.GetMap))) await page.locator("#preview-map").evaluate((e) => e.click());
  await page.waitForFunction(() => /Download map ·|Download about|could not be estimated|areas|features/.test(document.querySelector("#download-map").textContent + document.querySelector("#map-preparation-status").textContent), null, { timeout: 90000 }).catch(() => {});
  await sleep(2500);
  await page.locator("#map-preview").scrollIntoViewIfNeeded();
  await snap("3-preview");
  await page.locator("#download-map").scrollIntoViewIfNeeded();
  await page.evaluate(() => document.querySelector("#map-settings .map-modal-body").scrollTo(0, 1e6));
  await snap("4-ready-to-download");
  if (!enhanced) {
    // a real 1 km acquisition: progress and completion as each build shows them
    const t0 = Date.now();
    await page.locator("#download-map").click();
    await sleep(2500);
    await snap("5-progress");
    for (;;) {
      await sleep(2000);
      const after = await page.locator("#getmap-library-banner").count();
      const status = await page.locator("#map-preparation-status").innerText().catch(() => "");
      if (after || /Saved locally|Partial map retained/.test(status) || Date.now() - t0 > 10 * 60_000) break;
    }
    await snap("6-completion");
    const active = await page.evaluate(() => activeMapID);
    notes.push(`${label}: after completion the active map is ${active === cur.id ? "unchanged (operator's current map)" : "the new download (" + active + ")"}`);
  }
  await ctx.close();
  cmd.kill();
}
(async () => {
  const browser = await chromium.launch({ headless: true, args: ["--no-sandbox"] });
  const notes = [];
  for (const [label, bin, enhanced] of [["before-legacy", beforeBin, false], ["after-legacy", afterBin, false], ["before-enhanced", beforeBin, true], ["after-enhanced", afterBin, true]]) {
    await run(label, bin, enhanced, browser, notes);
    console.log("captured", label);
  }
  fs.writeFileSync(path.join(outDir, "notes.json"), JSON.stringify(notes, null, 2));
  console.log(notes.join("\n"));
  await browser.close();
})().catch((e) => { console.error(e); process.exit(1); });
