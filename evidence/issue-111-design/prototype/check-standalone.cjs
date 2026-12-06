// Clicks through the standalone prototype from file:// with no Command running.
const { chromium } = require(process.env.GNSS_PLAYWRIGHT_MODULE || "/projects/sandbox/work/node_modules/playwright");
const path = require("path");
(async()=>{const b=await chromium.launch({args:["--no-sandbox"]});const p=await (await b.newContext({viewport:{width:1280,height:860}})).newPage();
const errs=[];p.on("pageerror",e=>errs.push(e.message));const net=[];p.on("request",r=>{if(!/^(file|data):/.test(r.url()))net.push(r.url())});
await p.goto("file://"+path.resolve(__dirname,"../prototype-standalone/prototype.html"));await p.waitForTimeout(500);
await p.locator("#download-map").click();await p.waitForTimeout(200);
const s1=await p.locator("#download-map").textContent();
await p.getByText("5 Failed · Retry").click();await p.locator("#download-map").click();await p.waitForTimeout(200);
const s2=await p.locator(".p111-card b").first().textContent();
await p.getByText("6 Finished · My Maps").click();await p.waitForTimeout(200);
const s3=await p.locator(".p111-banner b").textContent();
await p.locator("#tab-map-import").click();const s4=await p.locator("#map-import-panel").isVisible();
await p.getByText("2 Preview", {exact:true}).click(); await p.waitForTimeout(200);
await p.screenshot({path:path.resolve(__dirname,"../screens/standalone-check.png")});
console.log({afterDownload:s1,afterRetry:s2,done:s3,importVisible:s4,errs,externalRequests:net});await b.close()})();
