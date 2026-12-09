/* Map-mode isolation (#111). Real Command binary + Chromium.
 *
 * Proves the default launch keeps the legacy Get a Map even with a valid
 * preparation pack installed and an enhanced (Format 2) map stored, that
 * -enhanced-map enables the enhanced workflow coherently, and that switching
 * modes across restarts never deletes, converts or silently activates a map.
 * Place search is exercised at the provider boundary only (page.route on
 * /local/map-search); everything else is the production server.
 */
"use strict";
const { menuAction } = require("./menu-actions.cjs");
const assert = require("node:assert/strict"),
  fs = require("node:fs"),
  os = require("node:os"),
  path = require("node:path"),
  net = require("node:net");
const { spawn, spawnSync } = require("node:child_process"),
  { once } = require("node:events");
const { chromium } = require(process.env.GNSS_PLAYWRIGHT_MODULE || "playwright");

const work = fs.mkdtempSync(path.join(os.tmpdir(), "gnss-isolation-")),
  shots = process.env.GNSS_SCREENSHOT_DIR || path.join(work, "screenshots");
fs.mkdirSync(shots, { recursive: true });

// Fixtures come from the Go test helpers so the Format 2 package and the pack
// are the same structures the server validates in unit tests.
function fixtures() {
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
  // fresh Command data directory per run; only the fixtures are reused
  const data = path.join(work, "data");
  fs.cpSync(dir, data, { recursive: true, filter: (src) => !/command\.sqlite/.test(src) });
  return data;
}

async function freePort() {
  const s = net.createServer();
  s.listen(0, "127.0.0.1");
  await once(s, "listening");
  const p = s.address().port;
  await new Promise((r) => s.close(r));
  return p;
}

let command, browser;
async function launch(data, ports, enhanced) {
  command = spawn(
    process.env.GNSS_COMMAND_BINARY,
    [
      "-db", path.join(data, "command.sqlite"),
      "-ingest-listen", "127.0.0.1:" + ports.phone,
      "-dashboard-listen", "127.0.0.1:" + ports.local,
      ...(enhanced ? ["-enhanced-map"] : []),
    ],
    { stdio: "ignore" },
  );
  const local = "http://127.0.0.1:" + ports.local;
  for (let i = 0; i < 150; i++) {
    try {
      if ((await fetch(local + "/local/state")).ok) return local;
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
const json = async (url, init) => (await fetch(url, init)).json();
const isHidden = (page, sel) => page.locator(sel).evaluate((e) => e.hidden || !!e.closest("[hidden]"));

async function openGetMap(page) {
  await menuAction(page, "open-map");
  await page.locator("#tab-map-preparation").click();
}

(async () => {
  const data = fixtures();
  const zip = path.join(data, "enhanced.gmap.zip");
  const ports = { phone: await freePort(), local: await freePort() };
  browser = await chromium.launch({
    executablePath: process.env.GNSS_CHROMIUM || undefined,
    headless: true,
    args: ["--no-sandbox"],
  });
  // one context across restarts: the same origin keeps the operator's
  // persisted map selection, as a real browser tab would
  const context = await browser.newContext({ viewport: { width: 1280, height: 860 } });

  // ── A. Default launch, valid preparation pack installed ────────────────
  let local = await launch(data, ports, false);
  assert.equal((await json(local + "/local/enhanced-map-capability")).enabled, false);
  const pack = await json(local + "/local/preparation-pack");
  assert.ok(pack.active && pack.active.valid, "fixture pack must be installed and valid: " + JSON.stringify(pack));

  let page = await context.newPage();
  const enhancedCalls = [];
  page.on("request", (r) => {
    if (/\/local\/(map-prepare|preparation-pack-(download|import|select))/.test(r.url())) enhancedCalls.push(r.url());
  });
  await page.goto(local);
  await page.waitForFunction(() => typeof enhancedPrep === "object" && enhancedPrep.capable === false);
  await openGetMap(page);
  for (const id of ["#prep-pack-setup", "#prep-legacy-fold", "#prep-enhanced-progress", "#prep-enhanced-done"])
    assert.equal(await isHidden(page, id), true, id + " must be hidden in default mode");
  assert.equal(await page.locator("#legacy-terrain-fieldset").evaluate((e) => e.hidden), false, "legacy terrain fieldset");
  // v1.1.1: the 5 MB consent label is hidden; Download itself is the approval
  assert.equal(await page.locator("#confirm-map-cost").evaluate((e) => e.closest("label").hidden), true, "legacy consent as in v1.1.1");
  await page.screenshot({ path: path.join(shots, "isolation-default-get-a-map.png") });

  // Place search at the provider boundary
  const searches = [];
  let script = [];
  await page.route("**/local/map-search", async (route) => {
    searches.push({ at: Date.now(), text: route.request().postDataJSON().text });
    const next = script.shift() || { json: [] };
    return route.fulfill(next.status ? { status: next.status, json: next.json } : { json: next.json });
  });
  const status = () => page.locator("#map-preparation-status").innerText();
  const search = async (text, responses) => {
    script = responses;
    const before = searches.length;
    await page.locator("#map-search").fill(text);
    await page.locator("#map-search").press("Enter");
    await page.waitForFunction(() => !document.querySelector("#search-map").disabled && !/Searching/.test(document.querySelector("#map-preparation-status").textContent));
    return searches.slice(before);
  };
  let made = await search("Delhi", [{ json: [
    { display_name: "Delhi, India", lat: "28.6517", lon: "77.2219" },
    { display_name: "Delhi, Ontario", lat: "42.85", lon: "-80.50" },
  ] }]);
  assert.equal(made.length, 1, "Enter runs the search");
  assert.equal(await page.locator("#map-search-results").evaluate((e) => e.options.length), 3);
  // results are readable rows; the first row is Delhi, India
  assert.equal(await page.locator("#map-search-list button").count(), 2);
  await page.locator("#map-search-list button").first().click();
  assert.equal(await page.locator("#map-search-list").isVisible(), false, "choosing a place closes the list");
  assert.equal(await page.locator("#map-lat").inputValue(), "28.6517", "selection populates coordinates");

  const cooldown = { status: 502, json: { error: "map_search_unavailable", message: "provider cooldown active; wait before another request" } };
  made = await search("Pune", [cooldown, { json: [{ display_name: "Pune, Maharashtra", lat: "18.52", lon: "73.85" }] }]);
  assert.equal(made.length, 2, "one automatic retry after the local cooldown");
  assert.ok(made[1].at - made[0].at >= 1000, "retry waits for the provider spacing");
  assert.match(await status(), /Found Pune/);
  assert.equal(await page.locator("#map-lat").inputValue(), "18.52", "a single result sets the centre");

  await search("Qzxqzx", [{ json: [] }]);
  assert.match(await status(), /No places found for "Qzxqzx".*coordinates/s);
  await search("Delhi", [{ status: 502, json: { error: "map_search_unavailable", message: "Get \"https://nominatim.openstreetmap.org/search\": dial tcp: lookup failed" } }]);
  assert.match(await status(), /Place search is unavailable.*coordinates instead/s);
  assert.doesNotMatch(await status(), /dial tcp|nominatim/i, "no raw transport error text");

  for (const [text, lat, lon] of [
    ["28.6139° N, 77.2090° E", "28.6139", "77.209"],
    ["40.7128 N; 74.0060 W", "40.7128", "-74.006"],
    ["-33.86 151.21", "-33.86", "151.21"],
  ]) {
    const n = searches.length;
    await page.locator("#map-search").fill(text);
    await page.locator("#map-search").press("Enter");
    await page.waitForFunction((v) => document.querySelector("#map-lat").value === v, lat);
    assert.equal(await page.locator("#map-lon").inputValue(), lon, text);
    assert.equal(searches.length, n, "coordinates never reach the place-search provider");
  }
  await page.locator("#map-search").fill("95, 10");
  await page.locator("#map-search").press("Enter");
  assert.match(await status(), /Latitude must be between/);

  // Legacy circle preview builds the chunked radius plan, not an enhanced estimate
  const posts = [];
  const onPost = (r) => r.method() === "POST" && posts.push(new URL(r.url()).pathname);
  page.on("request", onPost);
  await page.locator("#preview-map").evaluate((e) => e.click());
  await page.waitForFunction(() => !!preparedMap);
  page.off("request", onPost);
  assert.ok(await page.evaluate(() => !!preparedMap.plan && enhancedPrep.estimate === null), "legacy radius plan");
  assert.ok(!posts.some((p) => /map-prepare/.test(p)), "no enhanced estimate: " + posts.join(","));
  await page.screenshot({ path: path.join(shots, "isolation-default-preview.png") });

  // Format 2 import refused, library unchanged
  const mapsBefore = (await json(local + "/local/maps")).length;
  await page.locator("#tab-map-import").click();
  await page.locator("#source-map-file").setInputFiles(zip);
  await page.locator("#import-map-source").click();
  await page.waitForFunction(() => /-enhanced-map/.test(document.querySelector("#map-import-status").textContent));
  assert.match(await page.locator("#map-import-status").innerText(), /nothing was imported/);
  assert.equal((await json(local + "/local/maps")).length, mapsBefore, "refused import leaves the library unchanged");
  assert.deepEqual(enhancedCalls, [], "default mode never calls enhanced controls");
  await page.close();
  await stop();

  // ── B. Enhanced launch: same data, workflow enabled ────────────────────
  local = await launch(data, ports, true);
  assert.equal((await json(local + "/local/enhanced-map-capability")).enabled, true);
  page = await context.newPage();
  await page.goto(local);
  await page.waitForFunction(() => enhancedPrep.capable === true && !!enhancedPrep.pack);
  await openGetMap(page);
  assert.equal(await isHidden(page, "#prep-legacy-fold"), false, "enhanced mode offers the legacy fold");
  assert.equal(await page.locator("#legacy-terrain-fieldset").evaluate((e) => e.hidden), true, "enhanced mode owns terrain");
  await page.screenshot({ path: path.join(shots, "isolation-enhanced-get-a-map.png") });
  const imported = await fetch(local + "/local/map-package", {
    method: "POST",
    headers: { "Content-Type": "application/octet-stream" },
    body: fs.readFileSync(zip),
  });
  assert.equal(imported.status, 200, await imported.clone().text());
  const enhancedID = (await imported.json()).id;
  await page.evaluate(async (id) => {
    await refreshMaps(id);
    await loadSavedMap(id);
  }, enhancedID);
  assert.equal(await page.evaluate(() => localStorage.getItem("gnss-map-id")), enhancedID);
  assert.ok(await page.evaluate(() => !!enhancedMap), "enhanced map active with the launch option");
  await page.close();
  await stop();

  // ── C. Default restart with the enhanced map stored and selected ───────
  local = await launch(data, ports, false);
  page = await context.newPage();
  await page.goto(local);
  await page.waitForFunction(() => !document.querySelector("#error").hidden);
  assert.match(await page.locator("#error").innerText(), /-enhanced-map launch option.*stored/s);
  assert.ok((await json(local + "/local/maps")).some((m) => m.id === enhancedID), "enhanced map never deleted in default mode");
  assert.equal(await page.evaluate(() => localStorage.getItem("gnss-map-id")), enhancedID, "selection preserved for enhanced mode");
  assert.equal(await page.evaluate(() => !!enhancedMap), false, "not activated in default mode");
  assert.equal(await page.locator(".maplibregl-canvas").count(), 0, "no MapLibre rendering in default mode");
  // A recording frame captured with an enhanced map: background withheld with disclosure
  await page.evaluate(() =>
    PlaybackEnhanced.update({
      enhanced: { renderer: "maplibre-gl", renderer_version: "6.0.0", availability: { settled: true }, style: { day: { layers: [] } } },
      viewport: { scale: 1, cx: 0, cy: 0 },
      width: 800, height: 600, transform: [0, 0, 1], angle: 0, night: false,
    }),
  );
  assert.match(await page.evaluate(() => PlaybackEnhanced.status), /launched with -enhanced-map.*unaffected/);
  await page.screenshot({ path: path.join(shots, "isolation-default-with-enhanced-stored.png") });
  await page.close();
  await stop();

  // ── D. Enhanced again: the selection returns ───────────────────────────
  local = await launch(data, ports, true);
  page = await context.newPage();
  await page.goto(local);
  await page.waitForFunction(() => !!enhancedMap, null, { timeout: 15000 });
  assert.equal(await page.evaluate(() => activeMapID), enhancedID);
  await page.close();
  await stop();

  await browser.close();
  console.log("map-mode isolation: default/enhanced/restart/search verified; screenshots in", shots);
})().catch(async (e) => {
  console.error(e);
  await stop().catch(() => {});
  await browser?.close().catch(() => {});
  process.exit(1);
});
