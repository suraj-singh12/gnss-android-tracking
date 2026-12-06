// Renders the #111 proposal states inside the real Command (enhanced launch).
// Usage: node capture.cjs <command-binary> <pack-fixture-dir> <out-dir>
// The binary must be built from devX/issue-111-map-isolation. The pack fixture comes from
// GNSS_MAP_FIXTURE_DIR=<dir> go test ./internal/core -run TestWriteMapIsolationFixtures
// (use <dir>/packs). Run from a checkout that has that branch's command/web and test-tools.
"use strict";
const fs = require("node:fs"), path = require("node:path"), os = require("node:os");
const { spawn } = require("node:child_process");
const { chromium } = require(process.env.GNSS_PLAYWRIGHT_MODULE || "/projects/sandbox/work/node_modules/playwright");
// repo-relative: this folder lives at evidence/issue-111-design/prototype
const repo = process.env.GNSS_REPO || path.join(__dirname, "../../..");
const { menuAction } = require(path.join(repo, "test-tools/integration/menu-actions.cjs"));
const [, , binary, packs, out] = process.argv;
fs.mkdirSync(out, { recursive: true });
const here = __dirname, work = path.join(here, "../work");
(async () => {
  const data = fs.mkdtempSync(path.join(os.tmpdir(), "p111-"));
  fs.cpSync(packs, path.join(data, "packs"), { recursive: true });
  const cmd = spawn(binary, ["-enhanced-map", "-db", path.join(data, "c.sqlite"), "-ingest-listen", "127.0.0.1:18190", "-dashboard-listen", "127.0.0.1:18191"], { stdio: "ignore" });
  const local = "http://127.0.0.1:18191";
  for (let i = 0; i < 100; i++) { try { if ((await fetch(local + "/local/state")).ok) break; } catch {} await new Promise((r) => setTimeout(r, 100)); }
  await fetch(local + "/local/maps", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ source: "Lodhi Garden survey area", data: { type: "FeatureCollection", features: [{ type: "Feature", properties: { highway: "path" }, geometry: { type: "LineString", coordinates: [[77.215, 28.59], [77.225, 28.595]] } }] } }) });
  const tiles = JSON.parse(fs.readFileSync(path.join(work, "tiles.json")));
  tiles.tiles = tiles.tiles.map((t) => ({ ...t, src: "data:image/png;base64," + fs.readFileSync(path.join(work, "tiles", t.f)).toString("base64") }));
  const browser = await chromium.launch({ headless: true, args: ["--no-sandbox"] });
  for (const [label, vp, list] of [
    ["desktop", { width: 1280, height: 860 }, ["search", "preview", "estimate", "offline", "over", "progress", "exceeded", "processing", "failed", "done"]],
    ["narrow", { width: 390, height: 844 }, ["preview", "estimate", "progress", "failed", "done"]],
  ]) {
    const page = await (await browser.newContext({ bypassCSP: true, viewport: vp, deviceScaleFactor: label === "narrow" ? 2 : 1 })).newPage();
    await page.goto(local);
    await page.waitForFunction(() => typeof enhancedPrep === "object" && enhancedPrep.capable === true);
    await page.waitForTimeout(800);
    // current enhanced Get a Map before any proposal is applied
    await menuAction(page, "open-map");
    await page.locator("#tab-map-preparation").click();
    if (label === "desktop") {
      await page.locator("#map-search").fill("28.6318, 77.2194");
      await page.locator("#search-map").click();
      await page.waitForTimeout(600);
      await page.screenshot({ path: path.join(out, "00-current-enhanced-get-a-map.png") });
    }
    if (label === "desktop") {
      // standalone clickable prototype: live DOM snapshot + real style.css, no app scripts
      const snapshot = await page.evaluate(() => {
        const d = document.documentElement.cloneNode(true);
        d.querySelectorAll("script, link[rel=stylesheet], link[rel=modulepreload]").forEach((e) => e.remove());
        return "<!doctype html>\n" + d.outerHTML;
      });
      const web = path.join(repo, "command/web");
      const css = fs.readFileSync(path.join(web, "style.css"), "utf8").replace(/url\(\/fonts\//g, "url(fonts/");
      fs.mkdirSync(path.join(out, "../prototype-standalone/fonts"), { recursive: true });
      for (const f of fs.readdirSync(path.join(web, "fonts"))) fs.copyFileSync(path.join(web, "fonts", f), path.join(out, "../prototype-standalone/fonts", f));
      const shim = fs.readFileSync(path.join(here, "standalone-shim.js"), "utf8");
      const html = snapshot
        .replace("</head>", `<style>${css}</style></head>`)
        .replace("</body>", `<script>window.__P111_TILES=${JSON.stringify(tiles)};</script><script>${fs.readFileSync(path.join(here, "proposal.js"), "utf8")}</script><script>${shim}</script></body>`);
      fs.writeFileSync(path.join(out, "../prototype-standalone/prototype.html"), html);
    }
    await page.evaluate((t) => (window.__P111_TILES = t), tiles);
    await page.addScriptTag({ path: path.join(here, "proposal.js") });
    let n = 1;
    for (const s of list) {
      await page.evaluate((s) => P111.show(s), s);
      await page.waitForTimeout(250);
      const f = `${String(n++).padStart(2, "0")}-${s}${label === "narrow" ? "-narrow" : ""}.png`;
      await page.screenshot({ path: path.join(out, f) });
      // bounded-rendering self-check: no horizontal overflow inside the dialog
      const overflow = await page.evaluate(() => {
        const body = document.querySelector("#map-settings .map-modal-body");
        const bad = [...document.querySelectorAll("#map-settings [data-p111], #map-settings [data-p111] *")].filter((e) => e.scrollWidth > e.clientWidth + 1 && getComputedStyle(e).overflow === "visible" && !["svg", "IMG"].includes(e.tagName));
        return { body: body.scrollWidth > body.clientWidth + 1, bad: bad.slice(0, 3).map((e) => e.className || e.tagName) };
      });
      console.log(label, s, JSON.stringify(overflow));
    }
    await page.context().close(); // one presenting browser at a time
    await new Promise((r) => setTimeout(r, 1500));
  }
  await browser.close();
  cmd.kill();
})().catch((e) => { console.error(e); process.exit(1); });
