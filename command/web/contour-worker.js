// Contour worker: fetches saved DEM tiles from Command's own tile route, decodes
// them off the UI thread and returns contour polylines in lon/lat. Same-origin
// requests only; a missing tile is treated as no data, never as zero elevation.
import { decodeTerrarium, smooth, contourLines, tileLonLat } from "/contours.js";

const SIZE = 256;
const cache = new Map(); // "z/x/y" -> Float32Array | null, small LRU

async function demTile(base, z, x, y) {
  const n = 2 ** z;
  if (x < 0 || y < 0 || x >= n || y >= n) return null;
  const key = `${base}|${z}/${x}/${y}`;
  if (cache.has(key)) { const v = cache.get(key); cache.delete(key); cache.set(key, v); return v; }
  let out = null;
  try {
    const r = await fetch(`${base}/${z}/${x}/${y}`);
    if (r.ok) {
      const bmp = await createImageBitmap(await r.blob());
      if (bmp.width === SIZE && bmp.height === SIZE) {
        const c = new OffscreenCanvas(SIZE, SIZE).getContext("2d", { willReadFrequently: true });
        c.drawImage(bmp, 0, 0);
        out = decodeTerrarium(c.getImageData(0, 0, SIZE, SIZE).data, SIZE * SIZE);
      }
      bmp.close();
    }
  } catch { out = null; }
  cache.set(key, out);
  if (cache.size > 48) cache.delete(cache.keys().next().value);
  return out;
}

// The mosaic covers pixels -1..257 of this tile using all eight neighbours, so
// smoothing sees the same data on both sides of a tile edge. Contours cover
// pixels 0..256: one extra lattice line meets the east and south neighbours.
async function build({ base, z, x, y, minor, index }) {
  const M = SIZE + 3, grid = new Float32Array(M * M).fill(NaN);
  const tiles = await Promise.all([-1, 0, 1].flatMap((dy) => [-1, 0, 1].map((dx) => demTile(base, z, x + dx, y + dy))));
  if (!tiles[4]) return [];
  tiles.forEach((t, k) => {
    if (!t) return;
    const dx = (k % 3) - 1, dy = Math.floor(k / 3) - 1;
    for (let j = 0; j < SIZE; j++) {
      const gy = j + dy * SIZE + 1;
      if (gy < 0 || gy >= M) continue;
      for (let i = 0; i < SIZE; i++) {
        const gx = i + dx * SIZE + 1;
        if (gx >= 0 && gx < M) grid[gy * M + gx] = t[j * SIZE + i];
      }
    }
  });
  const s = smooth(grid, M), N = SIZE + 1, inner = new Float32Array(N * N);
  for (let j = 0; j < N; j++) for (let i = 0; i < N; i++) inner[j * N + i] = s[(j + 1) * M + i + 1];
  return contourLines(inner, N, minor, index).map((l) => ({
    ele: l.ele,
    index: l.index,
    coords: l.points.map(([gx, gy]) => tileLonLat(z, x, y, gx, gy)),
  }));
}

self.onmessage = async (e) => {
  const { id } = e.data;
  try { self.postMessage({ id, lines: await build(e.data) }); }
  catch (err) { self.postMessage({ id, lines: [], error: String(err?.message || err) }); }
};
