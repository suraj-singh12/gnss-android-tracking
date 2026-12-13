// Optional browser acceptance for the real embedded Command dashboard. No product
// dependencies: Node + an externally supplied Playwright installation are test-only.
"use strict";
const { menuAction } = require("./menu-actions.cjs");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const os = require("node:os");
const path = require("node:path");
const net = require("node:net");
const { spawn } = require("node:child_process");
const { once } = require("node:events");
const { chromium } = require(
  process.env.GNSS_PLAYWRIGHT_MODULE || "playwright",
);
const binary = process.env.GNSS_COMMAND_BINARY;
if (!binary) throw Error("Set GNSS_COMMAND_BINARY to a built Command binary");
const work = fs.mkdtempSync(path.join(os.tmpdir(), "sos-dashboard-"));
let command, browser;
async function port() {
  const server = net.createServer();
  server.listen(0, "127.0.0.1");
  await once(server, "listening");
  const p = server.address().port;
  await new Promise((resolve) => server.close(resolve));
  return p;
}
async function waitFor(check, reason) {
  for (let i = 0; i < 100; i++) {
    if (await check()) return;
    await new Promise((resolve) => setTimeout(resolve, 100));
  }
  throw Error(reason);
}
async function stop() {
  if (command && command.exitCode === null) {
    command.kill("SIGINT");
    await once(command, "exit");
  }
}
(async () => {
  const phone = "http://127.0.0.1:" + (await port());
  const local = "http://127.0.0.1:" + (await port());
  async function start() {
    command = spawn(
      binary,
      [
        "-db",
        path.join(work, "command.sqlite"),
        "-ingest-listen",
        phone.slice(7),
        "-dashboard-listen",
        local.slice(7),
      ],
      { stdio: ["ignore", "ignore", "pipe"] },
    );
    command.stderr.on("data", () => {});
    await waitFor(async () => {
      try {
        return (await fetch(local + "/local/state")).ok;
      } catch {
        return false;
      }
    }, "Command startup failed");
  }
  const fixture = JSON.parse(
    fs.readFileSync(
      path.join(__dirname, "../../protocol/fixtures/sos-no-fix.json"),
      "utf8",
    ),
  );
  async function send(m) {
    const response = await fetch(phone + "/api/v1/messages", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(m),
    });
    assert.equal(response.status, 200);
    return response.json();
  }
  await start();
  const first = await send(fixture);
  browser = await chromium.launch({
    executablePath: process.env.GNSS_CHROMIUM || undefined,
    headless: true,
    args: ["--no-sandbox", "--autoplay-policy=user-gesture-required"],
  });
  const page = await browser.newPage({
    viewport: { width: 1280, height: 900 },
  });
  const errors = [];
  page.on("pageerror", (e) => errors.push(e.message));
  await page.goto(local);
  await page.locator("#open-sos").click();
  await page.waitForSelector(".sos-alert");
  assert.match(await page.locator("#sos-audio-status").innerText(), /blocked/i);
  assert.match(
    await page.locator(".sos-alert").innerText(),
    /Location unavailable/,
  );
  await page.locator('[data-close="sos-panel"]').click();
  const evidence = process.env.GNSS_SCREENSHOT_DIR || work;
  fs.mkdirSync(evidence, {recursive:true});
  for (const [width,height] of [[390,844],[960,720],[1280,720],[1440,900],[1920,1080]]) {
    await page.setViewportSize({width,height});
    // Let the resize handler apply drawer/column layout before probing it.
    await page.evaluate(() => new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r))));
    assert.equal(await page.locator('.map-tools').count(),0);
    assert.equal(await page.locator('#toggle-details').count(),1);
    if (!(await page.locator('#collapse-parties').isVisible())) await page.locator('#toggle-parties').click();
    await page.locator('.party-select').first().click();
    const pane = await page.locator('.party-detail').boundingBox();
    await page.locator('#open-sos').click();
    const drawer = await page.locator('#sos-panel').boundingBox();
    // SOS emergencies is a centered V5.14 modal bounded by the viewport.
    assert(pane && drawer.x >= 0 && drawer.x + drawer.width <= width && drawer.y >= 0 && drawer.y + drawer.height <= height && Math.abs(drawer.x + drawer.width / 2 - width / 2) < 2, JSON.stringify({pane,drawer}));
    if (await page.locator('.sos-more').first().evaluate(e=>e.open)) await page.locator('.sos-more summary').first().click();
    await page.screenshot({path:path.join(evidence,`sos-day-${width}.png`)});
    await page.locator('.sos-more summary').first().click();
    await page.screenshot({path:path.join(evidence,`sos-expanded-${width}.png`)});
    await page.locator('[data-close="sos-panel"]').click();
    await menuAction(page,'appearance');
    await page.locator('#open-sos').click();
    await page.screenshot({path:path.join(evidence,`sos-night-${width}.png`)});
    await page.locator('[data-close="sos-panel"]').click();
    await menuAction(page,'appearance');
    await menuAction(page,'open-history');
    const events = await page.locator('#event-history').boundingBox();
    assert(events.x >= 0 && events.x + events.width <= width && Math.abs(events.x + events.width / 2 - width / 2) < 2, JSON.stringify(events));
    await page.locator('[data-close="event-history"]').click();
    await page.locator('#close-details').click();
    await page.locator('#open-layers').click(); assert(await page.locator('#layers').isVisible());
    // Map layers is a V5.14 modal: its own Close dismisses it.
    await page.locator('[data-close="layers"]').click(); assert(!(await page.locator('#layers').isVisible()));
    await page.locator('#open-layers').click(); await page.keyboard.press('Escape');
    assert(await page.locator('#open-layers').evaluate(e=>e===document.activeElement));
    await page.locator('#open-layers').click(); await page.locator('[data-close="layers"]').click();
  }
  await page.locator('#open-sos').click();
  await page.locator('.sos-more').evaluate(e=>e.open=false);
  const more = page.locator('.sos-more');
  await more.locator('summary').click();
  await page.waitForTimeout(2200);
  assert(await more.evaluate(e => e.open));
  assert.match(await more.innerText(), /Technical identification/);
  const button = page.locator(".sos-alert button").first();
  await button.focus();
  await page.waitForTimeout(2200);
  assert.equal(
    await button.evaluate((el) => el === document.activeElement),
    true,
  );
  await page.keyboard.press("Enter");
  await page.waitForFunction(
    () => document.querySelector("#sos-count").textContent === "0",
  );
  await page.locator('[data-close="sos-panel"]').click();
  await menuAction(page, "open-history");
  await page.locator('[data-event-filter="sos"]').click();
  await page.waitForSelector(".history-event");
  assert.match(
    await page.locator(".history-event").innerText(),
    /Acknowledged/,
  );
  await page.locator('[data-close="event-history"]').click();
  const state = await (await fetch(local + "/local/state")).json();
  const ack = state.sos_alerts[0].operator_acknowledged_at;
  assert.ok(ack);
  const duplicate = await send(fixture);
  assert.equal(duplicate.result, "duplicate");
  assert.equal(duplicate.received_at, first.received_at);
  const second = JSON.parse(fs.readFileSync(path.join(__dirname, "../../protocol/fixtures/sos-fix.json"), "utf8"));
  second.fix.horizontal_accuracy_m = 9.935046195983887;
  second.message_id = second.sos.event_id =
    "99999999-9999-4999-8999-999999999999";
  second.sequence = fixture.sequence + 1;
  await send(second);
  await page.reload();
  await page.locator("#open-sos").click();
  await page.waitForSelector(".sos-alert:not(.acknowledged)");
  assert.equal(await page.locator(".sos-alert:not(.acknowledged)").count(), 1);
  const active = page.locator(".sos-alert:not(.acknowledged)");
  assert.match(await active.innerText(), /accuracy ±9\.9 m/);
  await active.locator(".sos-more summary").click();
  assert.match(await active.locator(".sos-evidence").innerText(), /±9\.9 m/);
  await page.screenshot({path: path.join(evidence, "sos-accuracy.png")});
  assert.equal(
    await page.locator(".sos-alert button:not(:disabled)").filter({hasText:"Acknowledge this SOS"}).count(),
    1,
  );
  assert.equal(
    await page
      .locator(".sos-alert")
      .first()
      .evaluate((el) => el.classList.contains("acknowledged")),
    false,
  );
  await page.locator("#sos-audio").click();
  assert.match(
    await page.locator("#sos-audio-status").innerText(),
    /enabled|blocked/i,
  );
  await page.locator('[data-close="sos-panel"]').click();
  await stop();
  await start();
  await page.reload();
  await page.locator("#open-sos").click();
  await page.waitForSelector(".sos-alert:not(.acknowledged)");
  const restored = await (await fetch(local + "/local/state")).json();
  assert.equal(restored.sos_alerts[0].operator_acknowledged_at, ack);
  assert.equal(restored.sos_alerts[0].received_at, first.received_at);
  assert.equal(restored.sos_alerts[1].operator_acknowledged_at, null);
  for (const action of ["start", "pause", "resume", "stop", "discard"]) {
    const response = await require("./recording-control.cjs").recordingPost(local, {action,confirmed: action === "discard"},browser);
    assert.equal(response.status, 200);
  }
  await page.reload();
  await page.locator("#open-sos").click();
  await page.waitForSelector(".sos-alert:not(.acknowledged)");
  assert.equal(await page.locator(".sos-alert:not(.acknowledged)").count(), 1);
  await page.locator('[data-close="sos-panel"]').click();
  await menuAction(page, "open-history");
  await page.locator('[data-event-filter="sos"]').click();
  await page.waitForFunction(
    () => document.querySelectorAll(".history-event").length === 2,
  );
  await page.locator(".history-event summary").first().click();
  assert.match(await page.locator("#event-history").innerText(), /accuracy ±9\.9 m/);
  await page.screenshot({path: path.join(evidence, "event-accuracy.png")});
  assert.deepEqual(errors, []);
  console.log(
    "PASS: real dashboard, blocked audio status, keyboard ACK/focus, duplicate, multiple SOS, reload/restart and Recording Clear persistence. Physical speaker playback remains untested.",
  );
})()
  .catch((e) => {
    console.error(e);
    process.exitCode = 1;
  })
  .finally(async () => {
    if (browser) await browser.close();
    await stop();
    fs.rmSync(work, { recursive: true, force: true });
  });
