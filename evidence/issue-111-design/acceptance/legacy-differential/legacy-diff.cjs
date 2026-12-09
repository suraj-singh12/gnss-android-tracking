// Legacy differential (#111): drive the same Get a Map flow on two binaries
// and record visible dialog structure, text, endpoints called and screenshots.
"use strict";
const fs = require("node:fs"), path = require("node:path"), os = require("node:os"), net = require("node:net");
const { spawn } = require("node:child_process"), { once } = require("node:events");
const { chromium } = require("/projects/sandbox/work/node_modules/playwright");
const { menuAction } = require("/projects/sandbox/wt/111/test-tools/integration/menu-actions.cjs");
const [, , label, binary, packDir, outDir] = process.argv;
const out = path.join(outDir, label);
fs.mkdirSync(out, { recursive: true });
async function freePort() {
  const s = net.createServer(); s.listen(0, "127.0.0.1"); await once(s, "listening");
  const p = s.address().port; await new Promise((r) => s.close(r)); return p;
}
(async () => {
  const data = fs.mkdtempSync(path.join(os.tmpdir(), "diff-"));
  if (packDir && packDir !== "-") fs.cpSync(packDir, path.join(data, "packs"), { recursive: true });
  const port = await freePort(), phone = await freePort();
  const cmd = spawn(binary, ["-db", path.join(data, "c.sqlite"), "-ingest-listen", "127.0.0.1:" + phone, "-dashboard-listen", "127.0.0.1:" + port], { stdio: "ignore" });
  const local = "http://127.0.0.1:" + port;
  for (let i = 0; i < 100; i++) { try { if ((await fetch(local + "/local/state")).ok) break; } catch {} await new Promise((r) => setTimeout(r, 100)); }
  const browser = await chromium.launch({ headless: true, args: ["--no-sandbox"] });
  const page = await (await browser.newContext({ viewport: { width: 1280, height: 860 } })).newPage();
  const calls = [];
  page.on("request", (r) => { const u = new URL(r.url()); if (u.pathname.startsWith("/local/") && !/\/local\/(state|events|live|runtime-diagnostics)/.test(u.pathname)) calls.push(r.method() + " " + u.pathname); });
  await page.route("**/local/map-search", (route) => route.fulfill({ json: [{ display_name: "Connaught Place, New Delhi", lat: "28.6315", lon: "77.2167" }, { display_name: "Delhi, India", lat: "28.6517", lon: "77.2219" }] }));
  await page.goto(local);
  await page.waitForTimeout(1500);
  const snap = async (name) => {
    await page.waitForTimeout(400);
    await page.screenshot({ path: path.join(out, name + ".png") });
    const d = await page.evaluate(() => {
      const dlg = document.querySelector("#map-settings");
      const vis = (e) => !!(e.offsetWidth || e.offsetHeight || e.getClientRects().length) && getComputedStyle(e).visibility !== "hidden";
      const ids = [...dlg.querySelectorAll("[id]")].filter(vis).map((e) => e.id).sort();
      const text = [...dlg.querySelectorAll("button, label, p, summary, strong, small, legend, option, h2, h3, b")].filter(vis).map((e) => e.innerText.trim().replace(/\s+/g, " ")).filter(Boolean);
      return { ids, text: [...new Set(text)] };
    });
    fs.writeFileSync(path.join(out, name + ".json"), JSON.stringify({ ...d, calls: calls.splice(0) }, null, 1));
  };
  await menuAction(page, "open-map");
  await page.locator("#tab-map-preparation").click();
  await snap("1-get-a-map");
  await page.locator("#map-search").fill("Connaught");
  await page.locator("#search-map").click();
  await page.waitForFunction(() => document.querySelector("#map-search-results").options.length > 1);
  if (await page.locator("#map-search-list button").count()) await page.locator("#map-search-list button").first().click();
  else await page.locator("#map-search-results").selectOption({ index: 1 });
  await snap("2-search-selected");
  await page.locator("#map-search").fill("28.6139, 77.2090");
  await page.locator("#search-map").click();
  await page.locator("#preview-map").evaluate((e) => e.click());
  await page.waitForTimeout(1500);
  await snap("3-preview");
  const toggle = page.locator(".map-optional-terrain input[type=checkbox]");
  if (await toggle.count()) await toggle.first().evaluate((e) => e.click());
  await snap("4-terrain-on");
  await page.locator("#tab-map-import").click();
  await snap("5-import");
  const geo = path.join(data, "area.geojson");
  fs.writeFileSync(geo, JSON.stringify({ type: "FeatureCollection", features: [{ type: "Feature", properties: { highway: "path" }, geometry: { type: "LineString", coordinates: [[77.2, 28.6], [77.22, 28.62]] } }] }));
  await page.locator("#source-map-file").setInputFiles(geo);
  await page.locator("#import-map-source").click();
  await page.waitForTimeout(1500);
  await snap("6-import-done");
  await page.locator("#tab-maps-library").click();
  await snap("7-my-maps");
  await page.locator("#tab-map-display").click();
  await snap("8-display");
  await browser.close(); cmd.kill();
  console.log(label, "done");
})().catch((e) => { console.error(e); process.exit(1); });
