// Elevation contours for the enhanced map, derived from the DEM tiles already
// saved in the map package (terrarium encoding). Pure functions: they run in
// contour-worker.js so the UI thread and tracking stay free, and under node in
// the integration tests. Nothing here fetches or invents elevation data.

// contourSteps returns the minor and index (labelled) intervals in metres for a
// map zoom. Density falls as the map zooms out, and no level is drawn finer
// than the 30 m source DEM can support.
export function contourSteps(zoom) {
  if (zoom < 10) return { minor: 100, index: 500 };
  if (zoom < 12) return { minor: 50, index: 250 };
  if (zoom < 13.5) return { minor: 20, index: 100 };
  return { minor: 10, index: 50 };
}

// decodeTerrarium converts RGBA bytes of a terrarium tile to metres. Two values
// mean "no data" and become NaN, never a contour: exactly 0 m is the package's
// void marker (map_prepare.go), and a transparent pixel lies outside the warped
// DEM rectangle (it would decode to -32768 m and draw a cliff of contours).
export function decodeTerrarium(rgba, n) {
  const out = new Float32Array(n);
  for (let i = 0; i < n; i++) {
    const h = rgba[i * 4] * 256 + rgba[i * 4 + 1] + rgba[i * 4 + 2] / 256 - 32768;
    out[i] = h === 0 || rgba[i * 4 + 3] < 255 ? NaN : h;
  }
  return out;
}

// smooth applies one 3x3 mean over valid samples. The source is a nearest
// resampled 8-bit DEM, so unsmoothed contours show stair-steps.
export function smooth(grid, size) {
  const out = new Float32Array(grid.length);
  for (let y = 0; y < size; y++)
    for (let x = 0; x < size; x++) {
      if (Number.isNaN(grid[y * size + x])) { out[y * size + x] = NaN; continue; }
      let sum = 0, count = 0;
      for (let j = Math.max(0, y - 1); j <= Math.min(size - 1, y + 1); j++)
        for (let i = Math.max(0, x - 1); i <= Math.min(size - 1, x + 1); i++) {
          const v = grid[j * size + i];
          if (!Number.isNaN(v)) { sum += v; count++; }
        }
      out[y * size + x] = sum / count;
    }
  return out;
}

// contourLines runs marching squares over a size x size grid and chains the
// segments into polylines. Points are in grid units (column, row). Cells with
// any void corner are skipped, so contours stop at data gaps.
export function contourLines(grid, size, minor, index) {
  let lo = Infinity, hi = -Infinity;
  for (const v of grid) if (!Number.isNaN(v)) { if (v < lo) lo = v; if (v > hi) hi = v; }
  const lines = [];
  if (!(hi > lo)) return lines;
  for (let level = Math.ceil(lo / minor) * minor; level <= hi; level += minor) {
    const segs = [];
    const edge = (x0, y0, x1, y1) => {
      const a = grid[y0 * size + x0], b = grid[y1 * size + x1], t = (level - a) / (b - a);
      return { key: x0 === x1 ? `v${x0},${y0}` : `h${x0},${y0}`, x: x0 + t * (x1 - x0), y: y0 + t * (y1 - y0) };
    };
    for (let y = 0; y < size - 1; y++)
      for (let x = 0; x < size - 1; x++) {
        const a = grid[y * size + x], b = grid[y * size + x + 1], c = grid[(y + 1) * size + x + 1], d = grid[(y + 1) * size + x];
        if (Number.isNaN(a + b + c + d)) continue;
        const code = (a >= level ? 8 : 0) | (b >= level ? 4 : 0) | (c >= level ? 2 : 0) | (d >= level ? 1 : 0);
        if (code === 0 || code === 15) continue;
        const top = () => edge(x, y, x + 1, y), right = () => edge(x + 1, y, x + 1, y + 1),
          bottom = () => edge(x, y + 1, x + 1, y + 1), left = () => edge(x, y, x, y + 1);
        const centreHigh = (a + b + c + d) / 4 >= level;
        switch (code) {
          case 1: case 14: segs.push([left(), bottom()]); break;
          case 2: case 13: segs.push([bottom(), right()]); break;
          case 3: case 12: segs.push([left(), right()]); break;
          case 4: case 11: segs.push([top(), right()]); break;
          case 6: case 9: segs.push([top(), bottom()]); break;
          case 7: case 8: segs.push([left(), top()]); break;
          case 5: centreHigh ? segs.push([left(), top()], [bottom(), right()]) : segs.push([left(), bottom()], [top(), right()]); break;
          case 10: centreHigh ? segs.push([top(), right()], [left(), bottom()]) : segs.push([left(), top()], [bottom(), right()]); break;
        }
      }
    const ends = new Map();
    for (const s of segs) for (const p of s) (ends.get(p.key) || ends.set(p.key, []).get(p.key)).push(s);
    const used = new Set();
    for (const s of segs) {
      if (used.has(s)) continue;
      used.add(s);
      const pts = [s[0], s[1]];
      for (const dir of [1, 0]) {
        for (;;) {
          const tip = dir ? pts[pts.length - 1] : pts[0];
          const next = (ends.get(tip.key) || []).find((o) => !used.has(o));
          if (!next) break;
          used.add(next);
          const far = next[0].key === tip.key ? next[1] : next[0];
          if (dir) pts.push(far); else pts.unshift(far);
        }
      }
      lines.push({ ele: level, index: level % index === 0, points: pts.map((p) => [p.x, p.y]) });
    }
  }
  return lines;
}

// tileLonLat maps a grid point of a tile mosaic to lon/lat. Grid column i is the
// centre of DEM pixel i (offset 0.5), so adjacent tiles share one lattice.
export function tileLonLat(z, x, y, gx, gy, tileSize = 256) {
  const n = 2 ** z, fx = x + (gx + 0.5) / tileSize, fy = y + (gy + 0.5) / tileSize;
  return [(fx / n) * 360 - 180, (Math.atan(Math.sinh(Math.PI * (1 - (2 * fy) / n))) * 180) / Math.PI];
}
