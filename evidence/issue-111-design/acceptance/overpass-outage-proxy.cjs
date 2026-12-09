// Forward proxy for the #111 acceptance runs that simulates an Overpass outage:
// CONNECT to overpass-api.de is refused, every other host is tunnelled
// unchanged (TLS end to end, nothing inspected or modified). This makes the
// legacy engine use its real regional fallback (Geofabrik) on demand.
// usage: node overpass-outage-proxy.cjs <port>
"use strict";
const http = require("node:http"), net = require("node:net");
const port = +process.argv[2];
const log = [];
const server = http.createServer((req, res) => { res.writeHead(405); res.end(); });
server.on("connect", (req, client, head) => {
  const [host, p] = req.url.split(":");
  // the outage ends when the acceptance run creates allow-overpass
  if (/overpass/i.test(host) && !require("node:fs").existsSync(__dirname + "/allow-overpass")) {
    log.push({ t: new Date().toISOString(), host, refused: true });
    console.log("refused", host);
    client.end("HTTP/1.1 502 Bad Gateway\r\n\r\n");
    return;
  }
  const upstream = net.connect(+p || 443, host, () => {
    client.write("HTTP/1.1 200 Connection Established\r\n\r\n");
    upstream.write(head);
    upstream.pipe(client);
    client.pipe(upstream);
  });
  upstream.on("error", () => client.destroy());
  client.on("error", () => upstream.destroy());
  console.log("tunnel", host);
});
server.listen(port, "127.0.0.1", () => console.log("overpass-outage proxy on", port));
