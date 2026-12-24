// Focused regression tests for the enhanced offline map integration (issue #95).
// Pure logic only — browser behaviour is verified live per AGENTS.md.
const test = require("node:test");
const assert = require("node:assert/strict");
const fs = require("node:fs");

async function load() {
  return await import("../../command/web/enhanced-style.js");
}

const products = {
  vector: { bounds: [0, 40.9, 5.6, 45.0], minzoom: 6, maxzoom: 14 },
  dem: { bounds: [0.7, 42.0, 2.1, 43.0], minzoom: 6, maxzoom: 12 },
  landcover: { bounds: [0.7, 42.0, 2.1, 43.0], minzoom: 6, maxzoom: 12 },
};
const coverage = [0, 40.9, 5.6, 45.0];

test("full style carries vector/raster sources and layers", async () => {
  const { buildStyle } = await load();
  const s = buildStyle("map-x", products, coverage);
  assert.ok(s.sources.osm, "vector source present");
  assert.ok(s.layers.length > 40, "full cartography");
  assert.ok(s.layers.some((l) => l.id === "hillshade"));
  // same-origin tiles only — no external requests possible
  for (const src of Object.values(s.sources))
    if (src.tiles) for (const u of src.tiles) assert.ok(u.startsWith("/local/maps/"), u);
});

test("vectorless package omits osm source and vector layers, keeps raster", async () => {
  const { buildStyle } = await load();
  const { vector, ...rest } = products;
  const s = buildStyle("map-x", rest, coverage);
  assert.equal(s.sources.osm, undefined);
  assert.ok(!s.layers.some((l) => l.source === "osm"), "no vector-dependent layers");
  assert.ok(s.sources.landcover, "raster product still renders");
  assert.ok(s.layers.some((l) => l.id === "hillshade"), "hillshade survives");
});

test("viewport coverage accounts for visible edges, not just centre", async () => {
  const { viewportOverflowsCoverage } = await load();
  const R = 6378137;
  const lat = 42.57, lon = 1.48;
  const cx = lon * R * Math.PI / 180;
  const cy = R * Math.log(Math.tan(Math.PI / 4 + (lat * Math.PI / 180) / 2)); // Arinsal
  // small overzoomed viewport well inside coverage: no report
  assert.equal(viewportOverflowsCoverage(cx, cy, 8, 800, 600, coverage), false);
  // viewport centre inside coverage but eastern edge beyond it: must report
  const edgeCx = (5.5 * Math.PI / 180) * R; // centre lon 5.5, inside cov east 5.6
  assert.equal(viewportOverflowsCoverage(edgeCx, cy, 0.05, 1440, 900, coverage), true);
  // centre far outside coverage: must report
  const farCx = (10 * Math.PI / 180) * R;
  assert.equal(viewportOverflowsCoverage(farCx, cy, 1, 1440, 900, coverage), true);
  // degenerate inputs never falsely report
  assert.equal(viewportOverflowsCoverage(cx, cy, 0, 800, 600, coverage), false);
  assert.equal(viewportOverflowsCoverage(cx, cy, 1, 800, 600, null), false);
});


test("enhanced GTERR001 remains available for numeric elevation inspection", () => {
  // Regression for issue #99 acceptance: loading an enhanced package previously
  // returned before loadTerrain, so Command served a valid GTERR001 product while
  // the UI falsely reported that no terrain existed and disabled inspection.
  const src = fs.readFileSync(require("node:path").join(__dirname, "../../command/web/app.js"), "utf8");
  const loader = src.slice(src.indexOf("async function loadSavedMap"), src.indexOf("const terrainLayers"));
  assert.ok(!/if \(enhancedMap\) return/.test(loader), "enhanced activation must not skip GTERR loading");
  assert.ok(loader.includes("await loadTerrain(id)"), "enhanced activation loads the numeric terrain product");
  assert.match(src, /available = enhancedMap \? kind === "elevation" && legacyAvailable : legacyAvailable/);
  assert.match(src, /elevationInspectionOn/);
  assert.match(src, /components: \{ \.\.\.grid\.components, hillshade: false, contours: false \}/);
  assert.ok(src.indexOf("inspectionGrid") < src.indexOf("Terrain.prepare(inspectionGrid)"));
});

test("coverage outline is hidden by default and raster edges are feathered", async () => {
  const { buildStyle } = await load();
  const s = buildStyle("map-x", products, coverage);
  const extent = s.layers.find((l) => l.id === "extent");
  assert.equal(extent.layout.visibility, "none", "coverage boundary is opt-in");
  for (const name of ["landcover", "dem"]) {
    const l = s.layers.find((x) => x.id === `feather-${name}`);
    assert.ok(l, `${name} edge feather`);
    assert.ok(l.paint["line-blur"], "soft edge");
    assert.deepEqual(s.sources[`feather-${name}`].data.geometry.coordinates[0], s.sources[`feather-${name}`].data.geometry.coordinates[4]);
  }
  const { vector, dem, ...noDem } = products;
  const t = buildStyle("map-x", noDem, coverage);
  assert.ok(!t.layers.some((l) => l.id === "feather-dem" || l.id.startsWith("contour")), "no DEM, no DEM-derived layers");
});

test("contour layers exist for a DEM and index contours are the labelled ones", async () => {
  const { buildStyle } = await load();
  const s = buildStyle("map-x", products, coverage);
  assert.ok(s.sources.contours && s.sources.contours.data.features.length === 0, "filled at run time from the package DEM");
  assert.ok(s.layers.some((l) => l.id === "contour-minor"));
  assert.ok(s.layers.some((l) => l.id === "contour-index"));
  const label = s.layers.find((l) => l.id === "contour-label");
  assert.equal(label.layout["symbol-placement"], "line");
  assert.deepEqual(label.filter, ["get", "index"]);
});

test("contour density follows zoom and finest level stays DEM-supported", async () => {
  const { contourSteps } = await import("../../command/web/contours.js");
  assert.deepEqual(contourSteps(8), { minor: 100, index: 500 });
  assert.deepEqual(contourSteps(11), { minor: 50, index: 250 });
  assert.deepEqual(contourSteps(13), { minor: 20, index: 100 });
  assert.deepEqual(contourSteps(16), { minor: 10, index: 50 });
});

test("marching squares: ring around a hill, index levels, void gaps", async () => {
  const { contourLines, decodeTerrarium } = await import("../../command/web/contours.js");
  const N = 41, grid = new Float32Array(N * N);
  for (let y = 0; y < N; y++) for (let x = 0; x < N; x++) grid[y * N + x] = 299 - 2 * Math.hypot(x - 20, y - 20) * 5;
  const lines = contourLines(grid, N, 50, 100);
  assert.deepEqual([...new Set(lines.map((l) => l.ele))], [50, 100, 150, 200, 250]);
  for (const l of lines) {
    assert.equal(l.index, l.ele % 100 === 0);
    if (l.ele >= 150) assert.deepEqual(l.points[0], l.points[l.points.length - 1], "closed ring is one chained line");
    const m = l.points[l.points.length >> 1], r = Math.hypot(m[0] - 20, m[1] - 20);
    assert.ok(Math.abs(r - (299 - l.ele) / 10) < 0.2, `level ${l.ele} radius`);
  }
  grid.fill(NaN, 0, N * 21); // void (no data) region: no contour crosses it
  assert.ok(contourLines(grid, N, 50, 100).every((l) => l.points.every(([, y]) => y >= 20)));
  // terrarium: 1000 m = 33768 -> R 131, G 232, B 0; exactly 0 m is the void marker
  const px = decodeTerrarium(new Uint8Array([131, 232, 0, 255, 128, 0, 0, 255]), 2);
  assert.equal(px[0], 1000);
  assert.ok(Number.isNaN(px[1]));
  // a transparent pixel lies outside the warped DEM: no data, not -32768 m
  assert.ok(Number.isNaN(decodeTerrarium(new Uint8Array([0, 0, 0, 0]), 1)[0]));
});

test("edge fade and coverage outline follow the real terrain pixel edge", async () => {
  const { buildStyle, terrainDataBounds } = await load();
  // Sikkim location A, 1 km: envelope plus the 0.01 degree warp halo
  const tb = terrainDataBounds({ lat: 27.383, lon: 88.817, radius_m: 1000 });
  assert.ok(Math.abs(tb[1] - (27.383 - 0.008993 - 0.01)) < 1e-5);
  assert.ok(Math.abs(tb[0] - (88.817 - 0.008993 / Math.cos((27.383 * Math.PI) / 180) - 0.01)) < 1e-5);
  assert.equal(terrainDataBounds(undefined), undefined);
  assert.equal(terrainDataBounds({ lat: 1, lon: 1, radius_m: 0 }), undefined);
  const local = { ...products, dem: { ...products.dem, bounds: [88.7695, 27.2937, 88.8574, 27.4498] }, landcover: { ...products.dem, bounds: [88.7695, 27.2937, 88.8574, 27.4498] }, vector: { ...products.vector, bounds: [84, 24, 90, 32] } };
  const s = buildStyle("map-x", local, [84, 24, 90, 32], tb);
  assert.deepEqual(s.sources["feather-dem"].data.geometry.coordinates[0], [tb[0], tb[1]]);
  assert.deepEqual(s.sources.extent.data.geometry.coordinates[0][2], [tb[2], tb[3]], "outline is the terrain edge, not the region");
  const fade = s.layers.find((l) => l.id === "feather-dem");
  // counter-clockwise ring: a negative offset keeps the fade inside the data
  const [a, b] = s.sources["feather-dem"].data.geometry.coordinates;
  assert.ok(b[0] > a[0] && b[1] === a[1], "first edge runs east along the south side");
  assert.ok(fade.paint["line-offset"].slice(3).every((v, i) => i % 2 === 0 || v < 0), "fade lies inward");
  assert.equal(fade.paint["line-width"][1][0], "exponential", "fade keeps a fixed ground width across zoom");
  // a narrow opaque cover, centred on the edge and drawn above the hillshade,
  // hides the shading cliff at transparent DEM pixels
  const ids = s.layers.map((l) => l.id), cover = s.layers.find((l) => l.id === "edge-dem");
  assert.ok(cover && cover.paint["line-offset"] === undefined && !cover.paint["line-blur"]);
  assert.ok(ids.indexOf("edge-dem") > ids.indexOf("hillshade") && ids.indexOf("edge-dem") < ids.indexOf("water"));
  // without a requested circle the product bounds are used unchanged
  const u = buildStyle("map-x", local, [84, 24, 90, 32]);
  assert.deepEqual(u.sources["feather-dem"].data.geometry.coordinates[0], [88.7695, 27.2937]);
});

test("coverage control is off by default and gates the Legacy outline", () => {
  const path = require("node:path");
  const html = fs.readFileSync(path.join(__dirname, "../../command/web/index.html"), "utf8");
  const app = fs.readFileSync(path.join(__dirname, "../../command/web/app.js"), "utf8");
  assert.match(html, /id="layer-coverage"(?![^>]*checked)/);
  assert.match(html, /id="layer-enhanced-contours"(?![^>]*checked)/);
  assert.match(app, /offlineMap\.plan && \$\("layer-coverage"\)\.checked\) drawRadiusCoverage/);
  assert.match(app, /mask: radiusFeather\(root, xyCoord\)/);
});
