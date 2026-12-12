// Production Command and Chromium, using only validated local map fixtures.
const assert = require("node:assert/strict");
const fs = require("node:fs");
const net = require("node:net");
const os = require("node:os");
const path = require("node:path");
const { execFileSync, spawn } = require("node:child_process");
const { once } = require("node:events");
const { setTimeout: delay } = require("node:timers/promises");
const { after, before, test } = require("node:test");
const { chromium } = require(process.env.GNSS_PLAYWRIGHT_MODULE || "playwright");

const work = fs.mkdtempSync(path.join(os.tmpdir(), "gnss-map-rendering-"));
const legacyDB = path.join(work, "legacy.sqlite");
const commandDir = path.join(__dirname, "../../command");
let browser;

before(async () => {
  assert.ok(process.env.GNSS_COMMAND_BINARY, "Set GNSS_COMMAND_BINARY to the Command binary to test");
  execFileSync(process.env.GNSS_GO || "go", [
    "test", "./internal/core", "-run", "^(TestRadiusBrowserFixture|TestWriteMapIsolationFixtures)$", "-count=1",
  ], {
    cwd: commandDir,
    env: {
      ...process.env,
      GNSS_MAP_FIXTURE_DB: legacyDB,
      GNSS_MAP_MULTICHUNK_FIXTURE: "1",
      GNSS_MAP_FIXTURE_DIR: work,
    },
    stdio: "inherit",
  });
  browser = await chromium.launch({
    executablePath: process.env.GNSS_CHROMIUM || undefined,
    headless: true,
    // Use Chromium's software WebGL path on runners without a GPU.
    args: ["--use-gl=angle", "--use-angle=swiftshader", "--enable-unsafe-swiftshader"],
  });
});

after(async () => {
  await browser?.close();
  fs.rmSync(work, { recursive: true, force: true });
});

async function port() {
  const server = net.createServer();
  server.listen(0, "127.0.0.1");
  await once(server, "listening");
  const { port } = server.address();
  await new Promise((resolve, reject) => server.close((error) => error ? reject(error) : resolve()));
  return port;
}

async function withCommand(enhanced, run) {
  const local = `http://127.0.0.1:${await port()}`;
  const ingest = `http://127.0.0.1:${await port()}`;
  const processHandle = spawn(process.env.GNSS_COMMAND_BINARY, [
    "-db", enhanced ? path.join(work, "enhanced.sqlite") : legacyDB,
    "-dashboard-listen", new URL(local).host,
    "-ingest-listen", new URL(ingest).host,
    ...(enhanced ? ["-enhanced-map"] : []),
  ], { stdio: "ignore" });
  const context = await browser.newContext({ viewport: { width: 1280, height: 860 } });
  try {
    let ready = false;
    for (let i = 0; !ready && i < 100; i++) {
      ready = await fetch(local + "/local/maps").then((r) => r.ok, () => false);
      if (!ready) await delay(50);
    }
    assert.ok(ready, "Command started");
    const page = await context.newPage();
    const errors = [];
    const external = [];
    page.on("pageerror", (error) => errors.push(error.message));
    await context.route("**/*", (route) => {
      const url = route.request().url();
      if (new URL(url).origin === local) return route.continue();
      external.push(url);
      return route.abort();
    });
    await page.goto(local);
    await page.waitForFunction(() => !!window.recordingLiveState?.());
    await run(page, local, ingest);
    assert.deepEqual(errors, []);
    assert.deepEqual(external, []);
  } finally {
    await context.close();
    if (processHandle.exitCode === null && processHandle.signalCode === null) {
      const exited = once(processHandle, "exit");
      processHandle.kill();
      await exited;
    }
  }
}

async function useMap(page, id, camera) {
  await page.evaluate(async ({ id, camera }) => {
    await refreshMaps(id);
    await loadSavedMap(id);
    const [cx, cy] = GeoMap.project(camera.lon, camera.lat);
    viewport = { cx, cy, scale: camera.scale };
    draw();
  }, { id, camera });
}

async function mapPointer(page) {
  const box = await page.locator("#tracks").boundingBox();
  assert.ok(box);
  await page.mouse.move(box.x + box.width * 0.36, box.y + box.height * 0.4);
  return box;
}

test("legacy zoom preserves visible chunks and keeps drag anchored", async (t) => {
  await withCommand(false, async (page, local) => {
    const [map] = await (await fetch(local + "/local/maps")).json();
    assert.ok(map);
    await page.evaluate((id) => localStorage.setItem(`gnss-layer-${id}-hillshade`, "true"), map.id);
    await useMap(page, map.id, { lon: 1331 / 15, lat: 27.3739, scale: 1.2 });
    const lines = page.locator('#tracks [data-layer="offline-map"] polyline');
    const hillshade = page.locator('#tracks [data-layer="hillshade"]');
    const complete = (n) => page.waitForFunction((count) =>
      document.querySelectorAll('#tracks [data-layer="offline-map"] polyline').length === count &&
      document.querySelector("#map-detail-status").textContent.startsWith("Local detail:"), n);
    await complete(2);
    assert.equal(await hillshade.count(), 2);

    let releaseChunk;
    const heldChunk = new Promise((resolve) => { releaseChunk = resolve; });
    let chunkRequested;
    const requested = new Promise((resolve) => { chunkRequested = resolve; });
    let continuingChunk;
    const eastChunk = /\/chunks\/1331_410\?layer=vector$/;
    await page.route(eastChunk, (route) => {
      continuingChunk = heldChunk.then(() => route.continue());
      chunkRequested();
      return continuingChunk;
    }, { times: 1 });
    let displayed;
    try {
      await mapPointer(page);
      await page.mouse.wheel(0, -120);
      await Promise.race([requested, delay(5000, undefined, { ref: false })
        .then(() => assert.fail("Second vector chunk was never requested"))]);
      await page.waitForFunction(() => /1\/2 saved vector chunks/.test(document.querySelector("#map-detail-status").textContent));
      displayed = await lines.count();
      assert.equal(await hillshade.count(), 2);
    } finally {
      releaseChunk();
      await continuingChunk;
      await page.unroute(eastChunk);
    }
    await complete(2);

    // The same zoom during a drag keeps the camera under the next pointer delta.
    const box = await mapPointer(page);
    const x = box.x + box.width * 0.36 + 90;
    const y = box.y + box.height * 0.4;
    let movement;
    await page.mouse.down();
    try {
      await page.mouse.move(x, y);
      await page.mouse.wheel(0, 120);
      const current = await page.evaluate(() => ({ ...viewport }));
      await page.mouse.move(x + 1, y);
      const moved = await page.evaluate(() => ({ ...viewport }));
      movement = (current.cx - moved.cx) * moved.scale;
    } finally {
      await page.mouse.up();
    }
    t.diagnostic(`visible chunks during reload: ${displayed}. Camera delta after a 1 px move: ${movement.toFixed(3)} CSS px.`);
    assert.equal(displayed, 2, "the previously visible east chunk disappeared while its replacement was loading");
    assert.ok(Math.abs(movement - 1) < 0.01, "changing zoom during a drag reapplied the old pointer displacement");
  });
});

test("enhanced overlay and MapLibre use the same camera during wheel, drag and resize", async () => {
  await withCommand(true, async (page, local, ingest) => {
    await page.evaluate(async () => {
      const { Map } = await import("/vendor/maplibre-gl.mjs");
      const jumpTo = Map.prototype.jumpTo;
      Map.prototype.jumpTo = function (...args) {
        window.testMap = this;
        return jumpTo.apply(this, args);
      };
      const root = document.querySelector("#tracks");
      const error = () => {
        const marker = root.querySelector('[data-layer="live"] circle[data-live-device]');
        const fix = state.devices[marker.dataset.liveDevice].location.fix;
        const point = window.testMap.project([fix.longitude, fix.latitude]);
        return Math.hypot(point.x - marker.cx.baseVal.value, point.y - marker.cy.baseVal.value);
      };
      window.cameraErrors = [];
      for (const type of ["wheel", "pointermove"]) {
        root.addEventListener(type, () => {
          if (window.checkMapCamera) window.cameraErrors.push(error());
        });
      }
      window.overlayCameraError = error;
    });
    const imported = await fetch(local + "/local/map-package", {
      method: "POST",
      headers: { "Content-Type": "application/octet-stream" },
      body: fs.readFileSync(path.join(work, "enhanced.gmap.zip")),
    });
    assert.equal(imported.status, 200, await imported.clone().text());
    const { id } = await imported.json();
    const camera = { lon: 2.9, lat: 50.75, scale: 0.0017 };
    await useMap(page, id, camera);
    await page.waitForFunction(() => window.EnhancedMap.active && window.testMap?.loaded());
    const message = JSON.parse(fs.readFileSync(path.join(__dirname, "../../protocol/fixtures/location-normal.json")));
    message.captured_at = message.fix.observed_at = new Date().toISOString();
    message.fix.longitude = camera.lon;
    message.fix.latitude = camera.lat;
    const received = await fetch(ingest + "/api/v1/messages", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(message),
    });
    assert.equal(received.status, 200, await received.clone().text());
    await page.locator('circle[data-live-device]').waitFor();
    await page.evaluate(() => { window.checkMapCamera = true; });
    const box = await mapPointer(page);
    await page.mouse.wheel(0, -120);
    await page.mouse.wheel(0, 120);
    await page.mouse.down();
    try {
      await page.mouse.move(box.x + box.width * 0.36 + 50, box.y + box.height * 0.4 + 20, { steps: 6 });
    } finally {
      await page.mouse.up();
    }
    await page.setViewportSize({ width: 540, height: 800 });
    await page.waitForFunction(() => {
      const tracks = document.querySelector("#tracks");
      return Math.abs(window.testMap.getCanvas().clientWidth - tracks.clientWidth) < 1 &&
        window.overlayCameraError() < 0.01;
    });
    await mapPointer(page);
    await page.mouse.wheel(0, -80);
    const errors = await page.evaluate(() => window.cameraErrors);
    assert.ok(errors.length >= 6, "wheel and drag reached the SVG");
    assert.ok(Math.max(...errors) < 0.01, `overlay and background differed by as much as ${Math.max(...errors)} CSS px`);

    for (const checked of [false, true]) {
      await page.locator("#layer-enhanced-hillshade").evaluate((input, on) => {
        input.checked = on;
        input.dispatchEvent(new Event("change", { bubbles: true }));
      }, checked);
      assert.equal(await page.evaluate(() => window.testMap.getLayoutProperty("hillshade", "visibility")),
        checked ? "visible" : "none");
    }
  });
});
