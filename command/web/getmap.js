// Get a Map: shared operator experience for both map architectures (#111).
//
// One flow for the legacy (Format 1, chunked) and the enhanced (Format 2,
// -enhanced-map) acquisition pipelines: geographic preview, one upfront
// approval with the estimated total, one progress bar from real transferred
// bytes, completion in My Maps without changing the active map, and Retry
// that reuses verified data without asking again. The pipelines, formats,
// limits and integrity checks stay in their own server code; this module only
// presents them.
"use strict";

const GetMap = (() => {
  const LIMIT = 1_000_000_000; // the per-map transfer ceiling enforced by Command
  const state = {
    config: null, // preview tile configuration
    estimate: null, // {mode, key, request, components, data}
    run: null, // active acquisition {mode, key, abort, ...}
    failed: null, // {mode, key, request, id, message, parts}
    approved: new Set(JSON.parse(localStorage.getItem("gnss-getmap-approved") || "[]")),
    previewSeq: 0,
  };
  const mb = (n) => {
    n = Math.max(0, n || 0);
    if (n >= 1e9) return +(n / 1e9).toFixed(1) + " GB";
    if (n >= 1e8) return Math.round(n / 1e6) + " MB";
    if (n >= 1e6) return (n / 1e6).toFixed(n >= 1e7 ? 0 : 1) + " MB";
    if (n > 0) return Math.max(1, Math.round(n / 1e3)) + " KB";
    return "0 MB";
  };
  const node = (tag, cls, text) => el(tag, text, cls);

  async function config() {
    if (!state.config) {
      try {
        state.config = await (await fetch("/local/map-preview-config")).json();
      } catch {
        state.config = { tile_url: "" };
      }
    }
    return state.config;
  }

  // ---- geographic preview -------------------------------------------------
  const TILE = 256;
  const worldX = (lon, z) => ((lon + 180) / 360) * TILE * 2 ** z;
  const worldY = (lat, z) => {
    const s = Math.sin((Math.max(-85.05, Math.min(85.05, lat)) * Math.PI) / 180);
    return (0.5 - Math.log((1 + s) / (1 - s)) / (4 * Math.PI)) * TILE * 2 ** z;
  };
  function niceMetres(max) {
    const p = 10 ** Math.floor(Math.log10(max));
    for (const m of [5, 2, 1]) if (m * p <= max) return m * p;
    return p;
  }
  // drawPreview renders the planned geodesic boundary to scale on top of the
  // online map tiles for exactly the visible viewport. Returns nothing; the
  // SVG keeps the [data-requested-circle] polygon other code relies on.
  async function drawPreview(plan, request) {
    const seq = ++state.previewSeq;
    const cfg = await config();
    if (seq !== state.previewSeq) return;
    const host = $("map-preview")?.closest(".map-selection-preview");
    const svgEl = $("map-preview");
    if (!host || !svgEl || !plan?.circle?.length) return;
    let layer = host.querySelector(".getmap-tiles");
    if (!layer) {
      layer = node("div", "getmap-tiles");
      layer.setAttribute("aria-hidden", "true");
      host.prepend(layer);
    }
    let overlay = host.querySelector(".getmap-overlay");
    if (!overlay) {
      overlay = node("div", "getmap-overlay");
      host.append(overlay);
    }
    const W = Math.max(240, Math.round(host.clientWidth || 640));
    const H = Math.max(160, Math.round(svgEl.getBoundingClientRect().height || 220));
    let z = 17;
    for (; z > 1; z--) {
      const xs = plan.circle.map((p) => worldX(p[0], z)),
        ys = plan.circle.map((p) => worldY(p[1], z));
      if (Math.max(...xs) - Math.min(...xs) <= W * 0.72 && Math.max(...ys) - Math.min(...ys) <= H * 0.72) break;
    }
    const pts = plan.circle.map((p) => [worldX(p[0], z), worldY(p[1], z)]);
    const cx = worldX(request.lon, z),
      cy = worldY(request.lat, z),
      x0 = cx - W / 2,
      y0 = cy - H / 2;
    svgEl.setAttribute("viewBox", `0 0 ${W} ${H}`);
    svgEl.setAttribute("preserveAspectRatio", "none");
    svgEl.replaceChildren(
      svg("polygon", {
        points: pts.map((p) => `${(p[0] - x0).toFixed(1)},${(p[1] - y0).toFixed(1)}`).join(" "),
        class: "getmap-area",
        "data-requested-circle": "true",
      }),
      svg("circle", { cx: W / 2, cy: H / 2, r: 4, class: "map-preview-centre" }),
    );
    layer.replaceChildren();
    overlay.replaceChildren();
    host.classList.remove("getmap-online", "getmap-offline");
    const metresPerPixel = (156543.03392 * Math.cos((request.lat * Math.PI) / 180)) / 2 ** z;
    const scaleM = niceMetres(metresPerPixel * W * 0.22);
    const scale = node("div", "getmap-scale", scaleM >= 1000 ? `${scaleM / 1000} km` : `${scaleM} m`);
    scale.style.width = `${Math.round(scaleM / metresPerPixel)}px`;
    scale.append(node("i"));
    overlay.append(scale);
    const offline = (text) => {
      host.classList.add("getmap-offline");
      layer.replaceChildren();
      overlay.querySelector(".getmap-chip")?.remove();
      overlay.querySelector(".getmap-attribution")?.remove();
      if (!overlay.querySelector(".getmap-offline-note")) {
        const note = node("p", "getmap-offline-note");
        note.setAttribute("role", "status");
        note.append(node("b", undefined, text + " "), "The outline shows the area to scale; everything else works offline.");
        overlay.append(note);
      }
    };
    if (!cfg.tile_url) {
      offline("The online map preview is turned off for this Command.");
      return;
    }
    const n = 2 ** z;
    let pending = 0,
      failed = false;
    for (let tx = Math.floor(x0 / TILE); tx <= Math.floor((x0 + W) / TILE); tx++)
      for (let ty = Math.floor(y0 / TILE); ty <= Math.floor((y0 + H) / TILE); ty++) {
        if (ty < 0 || ty >= n) continue;
        const img = document.createElement("img");
        img.alt = "";
        img.decoding = "async";
        img.draggable = false;
        img.style.left = `${Math.round(tx * TILE - x0)}px`;
        img.style.top = `${Math.round(ty * TILE - y0)}px`;
        pending++;
        img.onload = () => {
          if (--pending === 0 && !failed && seq === state.previewSeq) host.classList.add("getmap-online");
        };
        img.onerror = () => {
          if (failed || seq !== state.previewSeq) return;
          failed = true;
          offline("Map preview needs internet.");
        };
        img.src = cfg.tile_url
          .replace("{z}", z)
          .replace("{x}", ((tx % n) + n) % n)
          .replace("{y}", ty);
        layer.append(img);
      }
    overlay.prepend(node("span", "getmap-chip", "Preview only · online map, not part of the download"));
    overlay.append(node("span", "getmap-attribution", cfg.attribution || "© OpenStreetMap contributors"));
  }
  function clearPreview() {
    state.previewSeq++;
    const host = $("map-preview")?.closest(".map-selection-preview");
    if (!host) return;
    host.querySelector(".getmap-tiles")?.replaceChildren();
    host.querySelector(".getmap-overlay")?.replaceChildren();
    host.classList.remove("getmap-online", "getmap-offline");
  }

  // ---- shared cards -------------------------------------------------------
  function panel() {
    let p = $("getmap-status");
    if (!p) {
      p = node("div");
      p.id = "getmap-status";
      p.setAttribute("aria-live", "polite");
      const presets = document.querySelector("#map-settings .map-radius-presets");
      const anchor = $("radius-fields") || presets;
      anchor?.after(p);
    }
    return p;
  }
  function card(cls) {
    const c = node("section", "getmap-card" + (cls ? " " + cls : ""));
    panel().replaceChildren(c);
    return c;
  }
  function rows(list) {
    const dl = node("dl", "getmap-rows");
    for (const [label, detail, value] of list) {
      const dt = node("dt", undefined, label);
      if (detail) dt.append(node("small", undefined, detail));
      dl.append(dt, node("dd", undefined, value));
    }
    return dl;
  }
  function primary(label, opts = {}) {
    const b = $("download-map");
    b.textContent = label;
    b.disabled = !!opts.disabled;
    b.classList.toggle("primary", opts.primary !== false);
  }
  const keyOf = (mode, request, components) =>
    JSON.stringify([mode, +(+request.lat).toFixed(7), +(+request.lon).toFixed(7), Math.round(request.radius_m), mode === "legacy" ? terrainLayers.filter((k) => components?.[k]) : []]);

  // estimate renders the size card and arms the single approval.
  async function estimate(mode, request, components) {
    const key = keyOf(mode, request, components);
    if (state.run) return;
    if (state.failed?.key === key) return showFailure();
    state.failed = null;
    state.estimate = { mode, key, request, components, data: null };
    const c = card();
    c.append(node("div", "getmap-head", "Download size"), node("p", "getmap-note", "Estimating the download for this area…"));
    primary("Download map", { disabled: true });
    let data;
    try {
      data =
        mode === "enhanced"
          ? await mapPost("map-prepare-estimate", request)
          : await mapPost("map-estimate", { ...request, components });
    } catch (e) {
      if (state.estimate?.key !== key) return;
      state.estimate.data = { unknown: true, error: e.message };
      const u = card();
      u.append(head("Download size", "unknown"));
      u.append(node("p", "getmap-note", `The size could not be estimated: ${e.message}. Download map still approves at most the ${mb(LIMIT)} limit for this map.`));
      primary("Download map");
      return;
    }
    if (state.estimate?.key !== key) return;
    state.estimate.data = data;
    if (data.unsupported) {
      const u = card();
      u.append(node("p", "getmap-note getmap-error", data.unsupported));
      primary("Download map", { disabled: true });
      return;
    }
    if (mode === "enhanced") enhancedPrep.estimate = data;
    renderEstimate();
  }
  function head(title, value) {
    const h = node("div", "getmap-head");
    h.append(node("b", undefined, title), node("span", "getmap-total", value));
    return h;
  }
  function renderEstimate() {
    const { mode, data } = state.estimate;
    const c = card();
    let total, list, disk;
    if (mode === "enhanced") {
      total = data.estimated_download_bytes || 0;
      list = [];
      if (data.tools_required) list.push(["Preparation tools", "one-time", mb(data.tools_download_bytes)]);
      list.push(
        ["Map data", data.region ? `${data.region} region extract` : "regional extract", mb(data.region_download_bytes)],
        ["Terrain & elevation", `${data.dem_tiles - data.dem_cached} of ${data.dem_tiles} tiles to download`, mb(data.dem_download_bytes)],
        ["Land cover", `${data.landcover_tiles - data.landcover_cached} of ${data.landcover_tiles} tiles to download`, mb(data.landcover_download_bytes)],
      );
      const reused = [
        data.region_cached ? "regional extract" : data.region_partial_bytes ? `${mb(data.region_partial_bytes)} of the extract` : "",
        data.dem_cached ? `${data.dem_cached} terrain tile${data.dem_cached === 1 ? "" : "s"}` : "",
        data.landcover_cached ? `${data.landcover_cached} land cover tile${data.landcover_cached === 1 ? "" : "s"}` : "",
      ].filter(Boolean);
      if (reused.length) list.push(["Already on this Command", reused.join(", "), "reused"]);
      disk = `Needs about ${mb(data.estimated_storage_bytes)} of disk${data.free_disk_bytes ? `; ${mb(data.free_disk_bytes)} free` : ""}.`;
      c.append(head("Download size", "about " + mb(total)));
    } else {
      // Legacy: Overpass first for each area not yet on this Command, and the
      // regional extract when Overpass fails. Both can happen in one download,
      // so the estimate is their sum. It is not a bound (see map_estimate.go).
      total = data.estimated_download_bytes || 0;
      list = [];
      if (data.chunks_cached === data.chunks) list.push(["Map data", "already on this Command", "0 MB"]);
      else {
        const areas = data.overpass_areas || data.chunks - data.chunks_cached;
        list.push(["Map data via Overpass", `${areas} area${areas === 1 ? "" : "s"} · at most ${mb(Math.round((data.overpass_bytes || 0) / Math.max(areas, 1)))} read per area`, mb(data.overpass_bytes)]);
        list.push([
          "Regional extract if Overpass fails",
          data.region ? data.region : "size unknown",
          data.region_size_unknown || !data.region ? "unknown" : mb(data.region_download_bytes),
        ]);
      }
      if (data.dem_tiles !== undefined)
        list.push(["Terrain & elevation", `${data.dem_tiles - data.dem_cached} of ${data.dem_tiles} tiles to download`, mb(data.terrain_bytes)]);
      const reused = [
        data.chunks_cached ? `${data.chunks_cached} of ${data.chunks} map areas` : "",
        data.region_partial_bytes ? `${mb(data.region_partial_bytes)} of the extract` : "",
        data.dem_cached ? `${data.dem_cached} terrain tile${data.dem_cached === 1 ? "" : "s"}` : "",
      ].filter(Boolean);
      if (reused.length) list.push(["Already on this Command", reused.join(", "), "reused"]);
      disk = `Regional processing requires 3 GB of free disk${data.free_disk_bytes ? `; ${mb(data.free_disk_bytes)} free` : ""}.`;
      c.append(head("Estimated download", "about " + mb(total)));
    }
    if (data.dem_retained_bytes)
      list.push(["Partial elevation source", "Retry can reuse it if the publisher version matches", mb(data.dem_retained_bytes)]);
    c.append(rows(list));
    const legacy = mode === "legacy";
    c.append(
      node(
        "p",
        "getmap-note",
        legacy
          ? `This is an estimate, not a limit. Overpass usually sends much less; the regional extract is downloaded only if Overpass fails, and a Retry tries Overpass again. ${disk} Download map approves this once: Command never asks again and stops at the ${mb(LIMIT)} limit per map, keeping every verified area.`
          : `${disk} Download map approves this once: if the area needs more than estimated, Command continues without asking again, up to the ${mb(LIMIT)} limit per map.`,
      ),
    );
    if (legacy && data.region_exceeds_source_limit) {
      c.append(node("p", "getmap-note getmap-strong", `The regional extract for this area is larger than the ${mb(LIMIT)} source limit, so this map can only be completed while Overpass is available.`));
    } else if (legacy && total > LIMIT) {
      // not refused: Overpass normally needs far less than this estimate
      c.append(node("p", "getmap-note getmap-strong", `If Overpass fails for many of these areas, the download would reach the ${mb(LIMIT)} limit and stop, keeping the verified areas. A smaller radius avoids this.`));
    }
    if (!legacy && total > LIMIT) {
      c.classList.add("error");
      c.append(node("p", "getmap-note getmap-error", `This area needs more than the ${mb(LIMIT)} limit for one map. Choose a smaller radius or a centre away from the region boundary.`));
      primary("Download map", { disabled: true });
      return;
    }
    primary(`Download map · about ${mb(total)}`);
  }
  // reset follows an area change. A failed acquisition stays retryable only
  // while the area is unchanged; changing the area discards that Retry.
  function reset(areaChanged) {
    if (state.run) return;
    state.estimate = null;
    if (areaChanged && state.failed) {
      state.failed = null;
      persist();
    }
    if (areaChanged || !state.failed) $("getmap-status")?.replaceChildren();
    // The size on the button belonged to the previous selection.
    if (!state.failed) primary("Download map");
    clearPreview();
  }

  // ---- progress -----------------------------------------------------------
  function renderProgress(parts, steps, opts = {}) {
    const got = (p) => p.received || 0;
    const expected = parts.reduce((n, p) => n + (p.expected || 0), 0);
    const received = parts.reduce((n, p) => n + got(p), 0);
    const doneWeight = parts.reduce((n, p) => n + (["done", "reused", "absent"].includes(p.state) ? p.expected || 0 : Math.min(got(p), p.expected || 0)), 0);
    const downloading = parts.some((p) => p.state === "active");
    const stepActive = steps.find((s) => s.state === "active");
    const first = !$("getmap-status")?.querySelector(".getmap-bar");
    const c = card(opts.failed ? "error" : "");
    // the card replaces the size card below the preview: bring it into view once
    if (first || opts.failed) requestAnimationFrame(() => c.scrollIntoView({ block: "nearest" }));
    const bar = node("div", "getmap-bar");
    bar.setAttribute("role", "progressbar");
    bar.setAttribute("aria-label", "Map download progress");
    bar.setAttribute("aria-valuemin", "0");
    bar.setAttribute("aria-valuemax", "100");
    const legend = node("ul", "getmap-legend");
    for (const p of parts) {
      const seg = node("div", "getmap-seg " + p.state);
      seg.style.flex = `${Math.max(p.expected || 0, expected * 0.04, 1)} 1 0`;
      if (p.state === "active" || p.state === "failed") {
        const fill = node("i");
        fill.style.width = `${Math.min(100, p.expected ? (got(p) / p.expected) * 100 : 0).toFixed(1)}%`;
        seg.append(fill);
      }
      bar.append(seg);
      const retained = p.retained ? ` · ${mb(p.retained)} partial source, unverified` : "";
      const right =
        p.state === "reused"
          ? "already on this Command"
          : p.state === "absent"
            ? "no source data for this area"
            : p.state === "done"
              ? mb(got(p))
              : p.state === "active"
                ? (!p.expected ? mb(got(p)) : got(p) > p.expected ? `${mb(got(p))} · estimate was ${mb(p.expected)}` : `${mb(got(p))} of ${mb(p.expected)}`) + retained
                : p.state === "failed"
                  ? `${mb(got(p))} transferred this attempt${retained}`
                  : p.expected ? `waiting · ${mb(p.expected)}` : "waiting";
      const li = node("li", p.state);
      li.append(node("span", undefined, p.label), node("em", undefined, right));
      legend.append(li);
    }
    for (const s of steps) {
      const seg = node("div", "getmap-seg step " + s.state);
      seg.style.flex = "0 0 40px";
      if (s.state === "active") seg.append(node("i"));
      bar.append(seg);
      const li = node("li", s.state);
      li.append(node("span", undefined, s.label), node("em", undefined, s.state === "active" ? "in progress" : s.state === "done" ? "done" : s.state === "failed" ? "stopped" : "waiting"));
      legend.append(li);
    }
    const pct = expected ? Math.min(99, Math.floor((doneWeight / expected) * 100)) : 0;
    if (expected) bar.setAttribute("aria-valuenow", String(pct));
    let title, right = "";
    if (opts.failed) title = opts.title || "Map download stopped";
    else if (!downloading && stepActive) title = `Downloaded ${mb(received)} · ${stepActive.label.toLowerCase()}`;
    else if (!expected) title = `${mb(received)} downloaded`;
    else if (received > expected) title = `${mb(received)} downloaded · estimate was ${mb(expected)}`;
    else {
      title = `${mb(received)} of ${mb(expected)}`;
      right = `${pct}%`;
    }
    c.append(head(title, right), bar, legend);
    const over = parts.find((p) => p.state === "active" && p.expected && got(p) > p.expected);
    if (over && !opts.failed)
      c.append(node("p", "getmap-note getmap-strong", `This area needs more than estimated. Command continues without asking again; the map stays within the ${mb(LIMIT)} limit.`));
    if (opts.total > received) c.append(node("p", "getmap-note", `Transferred for this map across attempts: ${mb(opts.total)}.`));
    if (opts.detail) c.append(node("p", "getmap-note", opts.detail));
    if (opts.usableMapId) {
      const ready = node("div", "getmap-note getmap-strong");
      const isEnhanced = parts.some((p) => p.key === "map_data" || p.key === "landcover");
      const unfinishedWhat = isEnhanced ? "Enhanced preparation did not finish" : "remaining layers did not finish";
      const partialBasic = !opts.enhancedReady && opts.basicCoverage === "partial" && opts.basicChunksReady && opts.basicChunksTotal;
      const label = opts.enhancedReady
        ? opts.failed
          ? "Enhanced vector map ready — remaining layers did not finish."
          : "Enhanced vector map ready — preparing additional layers."
        : partialBasic
          ? opts.failed
            ? `Partial basic vector map ready (${opts.basicChunksReady} of ${opts.basicChunksTotal} areas verified) — ${unfinishedWhat}; open this partial basic map or inspect details.`
            : `Partial basic vector map ready (${opts.basicChunksReady} of ${opts.basicChunksTotal} areas verified) — saved in My Maps while remaining layers prepare.`
          : opts.failed
            ? `Basic vector map ready — ${unfinishedWhat}; open the verified basic map now or inspect details.`
            : "Basic vector map ready — saved in My Maps while remaining layers prepare.";
      ready.append(document.createTextNode(label + " "));
      const btn = node("button", "ghost-btn", "Open map");
      btn.type = "button";
      btn.onclick = () => {
        const id = opts.usableMapId;
        refreshMaps(id)
          .then(() => loadSavedMap(id))
          .catch(() => {});
      };
      ready.append(btn);
      c.append(ready);
    }
    if (!opts.failed) c.append(node("p", "getmap-note", "You can close this window; the download continues in Command. Stop download keeps verified data for next time."));
    return c;
  }

  function lock(on) {
    for (const e of document.querySelectorAll("#map-search, #search-map, #map-settings .map-radius-presets button, #map-search-results, #include-map-terrain, #prep-use-legacy"))
      e.disabled = on;
    $("map-settings").dataset.getmapBusy = String(on);
    for (const id of ["prep-legacy-fold", "map-preparation-status"]) {
      const e = $(id);
      if (!e) continue;
      if (on) {
        e.dataset.getmapHidden = String(e.hidden);
        e.hidden = true;
      } else if (e.dataset.getmapHidden !== undefined) {
        e.hidden = e.dataset.getmapHidden === "true";
        delete e.dataset.getmapHidden;
      }
    }
  }
  function persist() {
    const record = state.failed ? { failed: state.failed } : state.run ? { running: { mode: state.run.mode, key: state.run.key, request: state.run.request, id: state.run.id, components: state.run.components } } : null;
    if (record) localStorage.setItem("gnss-getmap-last", JSON.stringify(record));
    else localStorage.removeItem("gnss-getmap-last");
    localStorage.setItem("gnss-getmap-approved", JSON.stringify([...state.approved].slice(-20)));
  }

  // ---- start / retry / stop ----------------------------------------------
  async function start() {
    if (state.run) return stop();
    const retry = state.failed;
    const est = state.estimate;
    const job = retry || est;
    if (!job || job.data?.unsupported) return;
    // The single approval: pressing Download map for this exact acquisition.
    // Retry of the unchanged acquisition reuses it and asks nothing.
    state.approved.add(job.key);
    state.failed = null;
    const run = { mode: job.mode, key: job.key, request: job.request, components: job.components, id: retry?.id, estimate: job.data || {}, prior: retry?.parts || [], abort: new AbortController() };
    state.run = run;
    persist();
    lock(true);
    primary("Stop download", { primary: false });
    $("getmap-library-banner")?.remove();
    try {
      const result = run.mode === "enhanced" ? await runEnhanced(run) : await runLegacy(run);
      state.run = null;
      persist();
      lock(false);
      await finished(result);
    } catch (e) {
      state.run = null;
      lock(false);
      for (const p of [...(run.parts || []), ...(run.steps || [])]) {
        if (p.state !== "active") continue;
        p.state = "failed";
        // An aborted stream cannot report the final state kept by Command.
        if (run.abort.signal.aborted) p.retained = 0;
      }
      state.failed = {
        mode: run.mode,
        key: run.key,
        request: run.request,
        components: run.components,
        id: run.id,
        data: run.estimate,
        message: run.abort.signal.aborted ? null : e.message,
        diagnostic: e.diagnostic || run.diagnostic || null,
        usableMapId: e.usableMapId || run.usableMapId || null,
        enhancedReady: !!(e.enhancedReady || run.enhancedReady),
        basicCoverage: e.basicCoverage || run.basicCoverage || null,
        basicChunksReady: e.basicChunksReady || run.basicChunksReady || 0,
        basicChunksTotal: e.basicChunksTotal || run.basicChunksTotal || 0,
        deterministic: !!(e.deterministic || run.deterministic),
        pausedOnRestart: !!(e.pausedOnRestart || run.pausedOnRestart),
        parts: run.parts,
        steps: run.steps,
        total: run.total,
        stopped: run.abort.signal.aborted,
      };
      persist();
      showFailure();
    }
  }
  async function stop() {
    const run = state.run;
    if (!run) return;
    run.abort.abort();
    if (run.mode === "enhanced") {
      await fetch(run.stage === "tools" ? "/local/preparation-pack-download-cancel" : "/local/map-prepare-cancel", { method: "POST" }).catch(() => {});
    } else if (run.id) {
      await fetch(`/local/maps/${encodeURIComponent(run.id)}/acquire-cancel`, { method: "POST" }).catch(() => {});
    }
  }
  function preparationDiagnostic(st) {
    return st.basic_preview_error ? { ...st.diagnostic, basic_preview_error: st.basic_preview_error } : st.diagnostic || null;
  }
  function formatDiagnostic(message, diag) {
    const lines = [];
    if (message) lines.push(message);
    if (diag && typeof diag === "object") {
      if (diag.basic_preview_error) lines.push(`Basic preview: ${diag.basic_preview_error}`);
      if (diag.stage) lines.push(`Stage: ${diag.stage}`);
      if (diag.tool) lines.push(`Tool: ${diag.tool}${diag.strategy ? " (" + diag.strategy + ")" : ""} · exit ${diag.exit_code}${diag.reason ? " · " + diag.reason : ""}${diag.elapsed_ms ? " · " + diag.elapsed_ms + " ms" : ""}`);
      if (diag.pack_version) lines.push(`Pack: ${diag.pack_version}`);
      if (diag.source_name || diag.source_url) lines.push(`Source: ${diag.source_name || diag.source_url}${diag.source_bytes ? " (" + mb(diag.source_bytes) + ")" : ""}`);
      if (diag.source_sha256) lines.push(`Source SHA-256: ${diag.source_sha256}`);
      if (diag.quarantined) lines.push("Cache action: quarantined corrupt regional extract");
      if (diag.deterministic) lines.push("Retry guidance: deterministic failure on verified source");
      if (diag.stderr) lines.push(`Native stderr:\n${diag.stderr}`);
      if (Array.isArray(diag.attempts) && diag.attempts.length > 1) {
        lines.push("Attempts:");
        for (const a of diag.attempts) {
          lines.push(`  - ${a.tool || "tool"} [${a.strategy || "default"}] exit=${a.exit_code} reason=${a.reason || ""} (${a.elapsed_ms || 0} ms)`);
        }
      }
    }
    return lines.join("\n");
  }
  function showFailure() {
    const f = state.failed;
    const parts = f.parts || [];
    const c = renderProgress(parts, f.steps || [], {
      failed: true,
      total: f.total,
      usableMapId: f.usableMapId,
      enhancedReady: f.enhancedReady,
      basicCoverage: f.basicCoverage,
      basicChunksReady: f.basicChunksReady,
      basicChunksTotal: f.basicChunksTotal,
      title: f.stopped ? "Map download stopped" : f.pausedOnRestart ? "Map download paused on restart" : "Map download did not finish",
    });
    c.append(node("p", "getmap-note getmap-strong", f.stopped
      ? "You stopped the download."
      : f.pausedOnRestart
        ? `Command restarted while this map was in progress (${f.request.lat}, ${f.request.lon} · ${f.request.radius_m / 1000} km). Resume continues from the data already downloaded.`
        : `${plainCause(f.message)}`));
    c.append(
      node(
        "p",
        "getmap-note",
        "Your saved maps are unchanged. Retry uses verified areas and any partial source the provider can safely continue, with the original approval." +
          (f.usableMapId ? " Your verified map is ready in My Maps and can be opened now." : f.mode === "legacy" && f.id ? " The partly downloaded map stays in My Maps marked as partial until Retry completes it." : ""),
      ),
    );
    const tech = formatDiagnostic(f.message, f.diagnostic);
    if (tech) {
      const d = node("details", "getmap-technical");
      d.append(node("summary", undefined, "Technical details"), node("pre", undefined, tech));
      c.append(d);
    }
    primary(f.pausedOnRestart ? "Resume" : "Retry");
  }
  function plainCause(message) {
    const m = String(message || "");
    if (/restarted while/i.test(m))
      return "Command restarted while this map was in progress. Verified data was kept; press Resume to continue.";
    if (/map is ready for offline use; optional layers/i.test(m))
      return "Your vector map is ready for offline use, but optional elevation or land-cover layers could not be finished right now. Retry will only finish the missing layers.";
    if (/memory budget/i.test(m))
      return "Preparing this area exceeded the native memory limit. Try a smaller radius; verified data was kept.";
    if (/cached regional extract failed integrity/i.test(m))
      return "The cached regional extract failed verification and was quarantined. Retry will download a clean copy.";
    if (/same verified regional extract previously failed/i.test(m))
      return "This verified regional extract failed extraction on a previous attempt. Inspect Technical details or choose a smaller area.";
    if (/regional fallback/i.test(m) && /budget|exceeds|cache full/i.test(m))
      return "Overpass, the usual source of this map data, is unavailable, and the regional extract used instead is too large for the standard map engine to process for this area. Retry when Overpass is available again; the extract is kept and is not downloaded again.";
    if (/inconsistent resumed range|could not continue the retained partial|could not continue the partial/i.test(m))
      return "The map data provider could not continue the part already downloaded, so that part was discarded. Retry downloads it again from the start.";
    if (/cooldown/i.test(m)) return "A map data provider asked Command to wait before the next request. Retry in a minute.";
    if (/insufficient disk|disk space/i.test(m)) return "There is not enough free disk space on this computer for this map.";
    if (/regional source size unavailable/i.test(m))
      return "Command could not verify the size of the regional map data. Retry when the provider responds.";
    if (/no bounded regional source plan/i.test(m))
      return "Command could not find regional sources covering this area within the map limits. Try a smaller area.";
    if (/1 GB|approved map transfer limit/i.test(m)) return `This map would need more than its approved transfer limit of ${mb(LIMIT)}. Choose a smaller area.`;
    if (/interrupted|EOF|reset|timeout|deadline|dial|lookup|connection|unreachable|no data for/i.test(m))
      return "The connection to the map data provider was lost.";
    if (/HTTP 5\d\d|returned HTTP/i.test(m)) return "A map data provider is not responding properly right now.";
    if (/busy|another map preparation/i.test(m)) return "Another map download or import is running. Retry when it has finished.";
    return "The map could not be completed.";
  }

  // ---- legacy pipeline (Format 1, chunked) --------------------------------
  async function runLegacy(run) {
    const signal = run.abort.signal;
    if (!run.id) {
      const saved = await mapPost("map-jobs", { ...run.request, components: run.components, confirmed: true });
      run.id = saved.id;
      persist();
    }
    const manifest = await (await fetch(`/local/maps/${encodeURIComponent(run.id)}/manifest`)).json();
    // Persist the single approval once. A restarted or retried job already
    // has the approval and continues charging the same durable ledger.
    if ((manifest.transfer?.approved_bytes || 0) < LIMIT)
      await mapPost(`maps/${encodeURIComponent(run.id)}/approve-transfer`, { approved_bytes: LIMIT });
    const terrainWanted = Object.values(manifest.components || {}).some(Boolean);
    const est = run.estimate || {};
    const parts = [{ key: "vector", label: "Map data", expected: est.vector_bytes || 0, received: 0, state: "waiting" }];
    if (terrainWanted) parts.push({ key: "terrain", label: "Terrain & elevation", expected: est.terrain_bytes || 0, received: 0, state: "waiting" });
    run.parts = parts;
    run.steps = [];
    const draw = (detail) =>
      renderProgress(parts, [], {
        detail,
        total: run.total,
        usableMapId: run.usableMapId,
        basicCoverage: run.basicCoverage,
        basicChunksReady: run.basicChunksReady,
        basicChunksTotal: run.basicChunksTotal,
        enhancedReady: false,
      });
    let ledger = manifest.transfer?.received_bytes || 0;
    run.total = ledger;

    // Prefer Command-owned background acquisition so closing or reloading the
    // browser never stops the download (#124). Fall back to chunk streaming
    // only if a test harness has not mounted the /acquire endpoint.
    const bgStart = await fetch(`/local/maps/${encodeURIComponent(run.id)}/acquire`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ approved_bytes: LIMIT }),
    });
    if (bgStart.ok || bgStart.status === 409) {
      return followLegacy(run, parts, terrainWanted, draw);
    }
    if (bgStart.status !== 404) {
      const b = await bgStart.json().catch(() => ({}));
      throw Error(b.message || `HTTP ${bgStart.status}`);
    }

    let failure;
    for (const part of parts) {
      const base = ledger;
      const todo = manifest.chunks.filter((c) => {
        if (part.key === "terrain" && (c.bounds[1] < -56 || c.bounds[3] > 60)) return false;
        const needsProducts = part.key === "terrain" && Object.entries(manifest.components).some(([k, v]) => v && !c.terrain.dem_metadata?.components?.[k]);
        return c[part.key].status !== "complete" || needsProducts;
      });
      if (!todo.length) {
        part.state = "reused";
        draw();
        continue;
      }
      part.state = "active";
      let attempted = false;
      try {
        for (let i = 0, spacingRetry = false; i < todo.length; i++) {
          const c = todo[i];
          if (signal.aborted) throw Error("stopped");
          draw(`${part.label}: area ${i + 1} of ${todo.length}`);
          try {
            const response = await fetch(`/local/maps/${encodeURIComponent(run.id)}/chunks/${c.key}`, {
              method: "POST",
              headers: { "Content-Type": "application/json", Accept: "application/x-ndjson" },
              body: JSON.stringify({ layer: part.key }),
              signal,
            });
            if (!response.ok) throw Error((await response.json().catch(() => ({}))).message || `HTTP ${response.status}`);
            const reader = response.body.getReader(),
              decoder = new TextDecoder();
            let pending = "",
              done = false,
              overpass = false,
              last = 0;
            for (;;) {
              const { value, done: end } = await reader.read();
              pending += decoder.decode(value, { stream: !end });
              const lines = pending.split("\n");
              pending = lines.pop();
              for (const line of lines) {
                if (!line) continue;
                const ev = JSON.parse(line);
                if (ev.stage === "bounded Overpass request") overpass = true;
                if (ev.received_bytes) {
                  ledger = Math.max(ledger, ev.received_bytes);
                  part.received = ledger - base;
                  run.total = ledger;
                }
                if (typeof ev.source_retained_bytes === "number") part.retained = ev.source_retained_bytes;
                if (ev.stage === "failed") {
                  // the local one-request-per-ten-seconds spacing is not a failure:
                  // wait it out once and repeat the same area
                  if (/provider cooldown active/i.test(ev.error || "") && !spacingRetry) throw Object.assign(Error(ev.error), { spacing: true });
                  throw Error(ev.error || "map area failed");
                }
                if (ev.stage === "complete") done = true;
                if (performance.now() - last > 250) {
                  last = performance.now();
                  draw(`${part.label}: area ${i + 1} of ${todo.length}`);
                }
              }
              if (end) break;
            }
            if (!done) throw Error("response lost; verified areas are kept");
            attempted = overpass;
          } catch (e) {
            if (!e.spacing) throw e;
            spacingRetry = true;
            draw(`${part.label}: waiting for the provider's request spacing`);
            await wait(10500, signal);
            i--;
            continue;
          }
          spacingRetry = false;
          // the provider allows one vector request per ten seconds
          if (part.key === "vector" && attempted && i < todo.length - 1) {
            draw(`${part.label}: waiting for the provider's request spacing`);
            await new Promise((resolve, reject) => {
              const t = setTimeout(resolve, 10050);
              signal.addEventListener("abort", () => (clearTimeout(t), reject(Error("stopped"))), { once: true });
            });
          }
        }
        // nothing received over the network: served from verified local data
        part.state = part.received ? "done" : "reused";
      } catch (e) {
        part.state = "failed";
        failure = failure || e;
        if (signal.aborted) throw e;
        // the independent layer is still attempted so verified data grows
      }
      draw();
    }
    const final = await (await fetch(`/local/maps/${encodeURIComponent(run.id)}/manifest`)).json();
    const incomplete = final.chunks.some((c) => c.vector.status !== "complete" || (terrainWanted && !(c.bounds[1] < -56 || c.bounds[3] > 60) && c.terrain.status !== "complete"));
    if (failure || incomplete) {
      const cause = failure?.message || final.chunks.flatMap((c) => [c.vector.error, c.terrain.error]).find(Boolean) || "some map areas could not be acquired";
      throw Error(cause);
    }
    const voids = final.chunks.reduce((n, c) => n + (c.terrain.void_dem_cells || 0), 0);
    const unsupported = terrainWanted && final.chunks.some((c) => c.bounds[1] < -56 || c.bounds[3] > 60);
    const notes = [];
    if (voids) notes.push(`the elevation source has no data for ${voids.toLocaleString()} terrain cells (source voids)`);
    if (unsupported) notes.push("terrain is not available beyond 56° S – 60° N");
    return { id: run.id, notes, received: parts.reduce((n, p) => n + p.received, 0) };
  }

  function basicCounts(st) {
    return {
      basicCoverage: st.basic_coverage,
      basicChunksReady: st.basic_chunks_ready,
      basicChunksTotal: st.basic_chunks_total,
    };
  }

  async function followBasicCoverage(run, st) {
    if (!st.basic_chunks_ready) return;
    Object.assign(run, basicCounts(st));
    const id = st.basic_map_id || st.usable_map_id;
    // Refresh only the live radius manifest. Never activate a successor,
    // reset the camera or replace recorded assets during background work.
    if (id && activeMapID === id && offlineMap?.plan &&
        radiusManifest?.chunks.filter((c) => c.vector.status === "complete").length < st.basic_chunks_ready)
      await loadRadiusManifest(id).catch(() => {});
  }

  async function followLegacy(run, parts, terrainWanted, draw) {
    const signal = run.abort.signal;
    let refreshedForVector = false;
    for (;;) {
      await wait(700, signal);
      const d = await (await fetch(`/local/maps/${encodeURIComponent(run.id)}/acquire-status`)).json();
      const st = d.state;
      if (!st || typeof st === "string") throw Error("the map download is no longer running");
      run.total = st.received_bytes || d.transfer?.received_bytes || run.total || 0;
      if (st.vector_ready && (st.usable_map_id || st.map_id)) {
        run.usableMapId = st.usable_map_id || st.map_id;
        await followBasicCoverage(run, st);
        if (!refreshedForVector) {
          refreshedForVector = true;
          refreshMaps(activeMapID).catch(() => {});
        }
      }
      for (const p of parts) {
        const s = st.products?.[p.key];
        if (!s) continue;
        p.received = s.received_bytes || 0;
        p.retained = s.retained_bytes || 0;
        p.state = s.state === "done" ? (p.received ? "done" : "reused") : s.state;
      }
      draw(st.detail || "");
      if (st.stage === "complete") {
        const final = await (await fetch(`/local/maps/${encodeURIComponent(run.id)}/manifest`)).json().catch(() => null);
        const notes = [];
        if (final?.chunks) {
          const voids = final.chunks.reduce((n, c) => n + (c.terrain.void_dem_cells || 0), 0);
          const unsupported = terrainWanted && final.chunks.some((c) => c.bounds[1] < -56 || c.bounds[3] > 60);
          if (voids) notes.push(`the elevation source has no data for ${voids.toLocaleString()} terrain cells (source voids)`);
          if (unsupported) notes.push("terrain is not available beyond 56° S – 60° N");
        }
        return { id: st.map_id || run.id, notes, received: parts.reduce((n, p) => n + p.received, 0) };
      }
      if (st.stage === "failed" || st.stage === "cancelled" || st.stage === "paused") {
        const err = Error(st.error || "map download " + st.stage);
        err.usableMapId = st.usable_map_id || (st.vector_ready ? run.id : null);
        err.pausedOnRestart = !!st.paused_on_restart || st.stage === "paused";
        throw err;
      }
    }
  }

  // ---- enhanced pipeline (Format 2, -enhanced-map) ------------------------
  const wait = (ms, signal) =>
    new Promise((resolve, reject) => {
      const t = setTimeout(resolve, ms);
      signal.addEventListener("abort", () => (clearTimeout(t), reject(Error("stopped"))), { once: true });
    });
  async function runEnhanced(run) {
    const signal = run.abort.signal;
    const est = run.estimate || {};
    const parts = [];
    const toolsNeeded = !enhancedPrep.pack;
    if (toolsNeeded) parts.push({ key: "tools", label: "Preparation tools", expected: est.tools_download_bytes || 0, received: 0, state: "waiting" });
    parts.push(
      { key: "map_data", label: "Map data", expected: est.region_download_bytes || 0, received: 0, state: "waiting" },
      { key: "terrain", label: "Terrain & elevation", expected: est.dem_download_bytes || 0, received: 0, state: "waiting" },
      { key: "landcover", label: "Land cover", expected: est.landcover_download_bytes || 0, received: 0, state: "waiting" },
    );
    const steps = [
      { key: "features", label: "Processing map features", state: "waiting" },
      { key: "quality", label: "Checking map quality", state: "waiting" },
    ];
    // tools installed by an earlier attempt stay part of this acquisition
    const priorTools = run.prior.find((p) => p.key === "tools" && (p.state === "done" || p.received));
    if (!toolsNeeded && priorTools) parts.unshift({ ...priorTools, state: "reused", received: 0 });
    run.parts = parts;
    run.steps = steps;
    const draw = () =>
      renderProgress(parts, steps, {
        total: run.total,
        usableMapId: run.usableMapId,
        enhancedReady: run.enhancedReady,
        basicCoverage: run.basicCoverage,
        basicChunksReady: run.basicChunksReady,
        basicChunksTotal: run.basicChunksTotal,
      });
    if (toolsNeeded) {
      run.stage = "tools";
      const tools = parts[0];
      tools.state = "active";
      draw();
      const r = await fetch("/local/preparation-pack-download", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ ...run.request, approved_bytes: LIMIT }),
      });
      if (!r.ok && r.status !== 409) throw Error((await r.json().catch(() => ({}))).message || "tool download failed to start");
      for (;;) {
        await wait(900, signal);
        const st = await (await fetch("/local/preparation-pack-download-status")).json();
        tools.received = st.received_bytes || 0;
        if (st.total_bytes) tools.expected = Math.max(tools.expected, st.total_bytes);
        draw();
        if (st.stage === "complete") break;
        if (st.stage === "failed" || st.stage === "cancelled") throw Error(st.error || "preparation tool download " + st.stage);
      }
      tools.state = "done";
      await enhancedPackStatus();
      if (!enhancedPrep.pack) throw Error("preparation tools did not install");
    }
    run.stage = "map";
    const started = await fetch("/local/map-prepare", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ ...run.request, approved_bytes: LIMIT }),
    });
    const sbody = await started.json().catch(() => ({}));
    if (!started.ok) throw Error(sbody.message || `HTTP ${started.status}`);
    run.id = sbody.job;
    persist();
    return followEnhanced(run, parts, steps, draw);
  }
  async function followEnhanced(run, parts, steps, draw) {
    const signal = run.abort.signal;
    let lastUsable = run.usableMapId || "";
    for (;;) {
      await wait(900, signal);
      const d = await (await fetch("/local/map-prepare-status")).json();
      const st = d.state;
      if (!st || typeof st === "string") throw Error("the preparation is no longer running");
      run.total = st.received_bytes || 0;
      if (st.usable_map_id) {
        run.usableMapId = st.usable_map_id;
        run.enhancedReady = !!st.enhanced_ready;
        await followBasicCoverage(run, st);
        if (st.usable_map_id !== lastUsable) {
          lastUsable = st.usable_map_id;
          refreshMaps(activeMapID).catch(() => {});
        }
      }
      for (const p of parts) {
        const s = st.products?.[p.key];
        if (!s) continue;
        p.received = s.received_bytes || 0;
        p.retained = s.retained_bytes || 0;
        p.state = s.state === "done" ? (p.received ? "done" : "reused") : s.state === "absent" ? "absent" : s.state === "failed" ? "failed" : s.state;
      }
      for (const s of steps) {
        const x = st.products?.[s.key];
        if (x) s.state = x.state === "absent" ? "done" : x.state;
      }
      draw();
      if (st.stage === "complete") {
        const notes = (st.missing || []).length ? [`${st.missing.join(", ")} could not be prepared for this area and is absent`] : [];
        return { id: st.map_id, notes, received: parts.reduce((n, p) => n + p.received, 0) };
      }
      if (st.stage === "failed" || st.stage === "cancelled" || st.stage === "paused") {
        const err = Error(st.error || "preparation " + st.stage);
        err.diagnostic = preparationDiagnostic(st);
        err.usableMapId = st.usable_map_id || null;
        err.enhancedReady = !!st.enhanced_ready;
        err.basicCoverage = st.basic_coverage || null;
        err.basicChunksReady = st.basic_chunks_ready || 0;
        err.basicChunksTotal = st.basic_chunks_total || 0;
        err.deterministic = !!st.deterministic_failure;
        err.pausedOnRestart = !!st.paused_on_restart || st.stage === "paused";
        throw err;
      }
    }
  }

  // ---- completion ---------------------------------------------------------
  async function finished(result) {
    $("getmap-status")?.replaceChildren();
    clearPreview();
    state.estimate = null;
    invalidatePreparation(false);
    await refreshMaps(activeMapID).catch(() => {});
    // Update coverage for the open Legacy map without reactivating it or
    // changing the operator's viewport and map mode.
    if (result.id && result.id === activeMapID && offlineMap?.plan) {
      await loadRadiusManifest(result.id).catch(() => {});
    }
    $("tab-maps-library")?.click();
    const library = $("maps-library");
    const banner = node("div", "getmap-banner");
    banner.id = "getmap-library-banner";
    banner.setAttribute("role", "status");
    const tick = node("span", "getmap-tick");
    tick.setAttribute("aria-hidden", "true");
    tick.innerHTML = '<svg viewBox="0 0 24 24" width="14" height="14"><path d="M5 12.5l4.5 4.5L19 7.5"/></svg>';
    const text = node("div");
    const row = document.querySelector(`#saved-map-list .saved-map-row[data-map-id="${CSS.escape(result.id)}"]`);
    const name = row?.querySelector("strong")?.textContent || "The new map";
    text.append(
      node("b", undefined, "Map download finished"),
      node("small", undefined, `${name} is saved below. Your current map is unchanged; select the new map to use it.` + (result.notes.length ? ` Coverage limitation: ${result.notes.join("; ")}.` : "")),
    );
    banner.append(tick, text);
    library.querySelector(".map-list-heading")?.before(banner);
    if (row) {
      row.classList.add("getmap-new");
      const tag = row.querySelector(".map-row-tag");
      if (tag && !row.classList.contains("selected")) {
        tag.textContent = "New";
        tag.classList.remove("warn");
      }

    }
    requestAnimationFrame(() => banner.scrollIntoView({ block: "start" }));
    primary("Download map");
    state.lastFinished = result;
  }

  // ---- restore after reload / Command restart -----------------------------
  async function restore() {
    let last;
    try {
      last = JSON.parse(localStorage.getItem("gnss-getmap-last") || "null");
    } catch {}
    // Command owns the single active worker. A mode-specific status may
    // describe an older stopped job, even in a fresh browser.
    const current = await fetch("/local/map-acquisition-active")
      .then((r) => (r.ok ? r.json() : null))
      .catch(() => null);
    if (current?.active && (last?.running?.mode !== current.mode || last?.running?.id !== current.state.id))
      last = null;
    const job = last?.failed || last?.running || null;
    let isEnhanced = typeof enhancedPrep === "object" && enhancedPrep.capable === true;
    const needEnhanced = job ? job.mode === "enhanced" : current?.mode === "enhanced" || current?.state === "none";
    if (!current?.active && needEnhanced && typeof enhancedPrep === "object" && enhancedPrep.capable === undefined) {
      const cap = await fetch("/local/enhanced-map-capability")
        .then((r) => (r.ok ? r.json() : {}))
        .catch(() => ({}));
      isEnhanced = !!cap.enabled;
    }
    let selected = current?.active || !job ? current : null;
    // An empty cross-mode response can follow a Legacy completion.
    // Preserve Enhanced recovery via its independent status endpoint.
    if (!job && !current?.active && isEnhanced && current?.state === "none") {
      const { state: previous } = await fetch("/local/map-prepare-status")
        .then((r) => (r.ok ? r.json() : {}))
        .catch(() => ({}));
      if (previous?.id && (previous.stage === "cancelled" || previous.stage === "paused" || (previous.stage === "failed" && previous.recoverable)))
        selected = { mode: "enhanced", state: previous };
    }
    // A dashboard left open while Command was killed stored only its own
    // failed poll. Command's paused record for that job is the truth.
    if (last?.failed?.mode === "enhanced" && !last.failed.stopped && !current?.active && isEnhanced) {
      const { state: previous } = await fetch("/local/map-prepare-status")
        .then((r) => (r.ok ? r.json() : {}))
        .catch(() => ({}));
      if (previous?.id && previous.id === last.failed.id && (previous.paused_on_restart || previous.stage === "paused"))
        selected = { mode: "enhanced", state: previous };
    }
    const mode = selected?.mode || last?.running?.mode;
    const request = job?.request || (selected?.state?.centre && {
      lat: selected.state.centre[1], lon: selected.state.centre[0], radius_m: selected.state.radius_m,
    });
    if (request) {
      $("map-lat").value = request.lat;
      $("map-lon").value = request.lon;
      $("map-radius").value = request.radius_m;
      $("radius-unit").value = "1";
      if (!$("map-search").value) $("map-search").value = `${request.lat}, ${request.lon}`;
      // Discard the startup plan for the default coordinates. A recovered
      // selection must never show that plan's area count or preview.
      invalidatePreparation(false);
      $("map-preparation-status").textContent = `${request.radius_m} m radius`;
      // Reflect the worker's selection without firing a new estimate.
      const presets = document.querySelectorAll("#map-settings .map-radius-presets button");
      const preset = [...presets].find(b => b.dataset.radiusM === String(request.radius_m));
      for (const b of presets) b.setAttribute("aria-pressed", String(preset ? b === preset : !b.dataset.radiusM));
      $("radius-fields").hidden = !!preset;
      $("prep-use-legacy").checked = (mode || job?.mode) === "legacy";
      updatePrepMode();
    }
    if (mode === "enhanced" && (current?.active || isEnhanced)) {
      const d = selected || await (await fetch("/local/map-prepare-status")).json().catch(() => ({}));
      const st = d.state;
      if (st && typeof st === "object" && st.id) {
        const req = request || { lat: st.centre?.[1] || 0, lon: st.centre?.[0] || 0, radius_m: st.radius_m || 1000 };
        const parts = ["map_data", "terrain", "landcover"].map((k, i) => ({
          key: k,
          label: ["Map data", "Terrain & elevation", "Land cover"][i],
          expected: 0,
          received: st.products?.[k]?.received_bytes || 0,
          retained: st.products?.[k]?.retained_bytes || 0,
          state: st.products?.[k]?.state || "waiting",
        }));
        const steps = [
          { key: "features", label: "Processing map features", state: st.products?.features?.state || "waiting" },
          { key: "quality", label: "Checking map quality", state: st.products?.quality?.state || "waiting" },
        ];
        if (!["complete", "failed", "cancelled", "paused"].includes(st.stage)) {
          const run = { mode: "enhanced", key: job?.key || keyOf("enhanced", req, {}), request: req, components: {}, id: st.id, abort: new AbortController(), estimate: {}, usableMapId: st.usable_map_id || null, enhancedReady: !!st.enhanced_ready, basicCoverage: st.basic_coverage || null, basicChunksReady: st.basic_chunks_ready || 0, basicChunksTotal: st.basic_chunks_total || 0, parts, steps, total: st.received_bytes || 0 };
          state.run = run;
          lock(true);
          primary("Stop download", { primary: false });
          followEnhanced(run, parts, steps, () => renderProgress(parts, steps, { total: run.total, usableMapId: run.usableMapId, enhancedReady: run.enhancedReady, basicCoverage: run.basicCoverage, basicChunksReady: run.basicChunksReady, basicChunksTotal: run.basicChunksTotal }))
            .then(async (r) => {
              state.run = null;
              persist();
              lock(false);
              await finished(r);
            })
            .catch((e) => {
              state.run = null;
              lock(false);
              state.failed = { mode: "enhanced", key: run.key, request: req, components: {}, id: st.id, message: e.message, diagnostic: e.diagnostic || null, usableMapId: e.usableMapId || run.usableMapId || null, enhancedReady: !!(e.enhancedReady || run.enhancedReady), basicCoverage: e.basicCoverage || run.basicCoverage || null, basicChunksReady: e.basicChunksReady || run.basicChunksReady || 0, basicChunksTotal: e.basicChunksTotal || run.basicChunksTotal || 0, pausedOnRestart: !!e.pausedOnRestart, parts, steps, total: run.total, stopped: run.abort.signal.aborted };
              persist();
              showFailure();
            });
          return;
        }
        if (st.stage === "complete") {
          state.failed = null;
          persist();
          if (last?.running) {
            const notes = (st.missing || []).length ? [`${st.missing.join(", ")} could not be prepared for this area and is absent`] : [];
            await finished({ id: st.map_id || st.usable_map_id || st.id, notes, received: st.received_bytes || 0 });
          }
          return;
        }
        if (st.paused_on_restart || st.stage === "paused" || st.stage === "cancelled" || (st.stage === "failed" && st.recoverable)) {
          state.failed = { mode: "enhanced", key: job?.key || keyOf("enhanced", req, {}), request: req, components: {}, id: st.id, stopped: st.stage === "cancelled", message: st.error || "Command restarted while this map was in progress.", diagnostic: preparationDiagnostic(st), usableMapId: st.usable_map_id || null, enhancedReady: !!st.enhanced_ready, basicCoverage: st.basic_coverage || null, basicChunksReady: st.basic_chunks_ready || 0, basicChunksTotal: st.basic_chunks_total || 0, pausedOnRestart: !!st.paused_on_restart || st.stage === "paused", parts, steps, total: st.received_bytes || 0 };
          persist();
          showFailure();
          return;
        }
      }
    }
    if (mode === "legacy" && (selected || job?.id)) {
      const d = selected || await (await fetch(`/local/maps/${encodeURIComponent(job.id)}/acquire-status`)).json().catch(() => ({}));
      const st = d.state;
      if (st && typeof st === "object" && st.id) {
        const req = request || { lat: st.centre?.[1] || 0, lon: st.centre?.[0] || 0, radius_m: st.radius_m || 1000 };
        const components = st.components || job?.components || {};
        const terrainWanted = !!(st.products?.terrain || Object.values(components).some(Boolean));
        $("include-map-terrain").checked = terrainWanted;
        for (const k of terrainLayers) $("download-" + k).checked = !!components[k];
        const parts = [{ key: "vector", label: "Map data", expected: 0, received: st.products?.vector?.received_bytes || 0, state: st.products?.vector?.state || "waiting" }];
        if (terrainWanted) parts.push({ key: "terrain", label: "Terrain & elevation", expected: 0, received: st.products?.terrain?.received_bytes || 0, state: st.products?.terrain?.state || "waiting" });
        if (!["complete", "failed", "cancelled", "paused"].includes(st.stage)) {
          const run = { mode: "legacy", key: job?.key || keyOf("legacy", req, components), request: req, components, id: st.id, abort: new AbortController(), estimate: {}, usableMapId: st.usable_map_id || null, ...basicCounts(st), parts, steps: [], total: st.received_bytes || 0 };
          state.run = run;
          lock(true);
          primary("Stop download", { primary: false });
          followLegacy(run, parts, terrainWanted, (detail) => renderProgress(parts, [], { detail, total: run.total, usableMapId: run.usableMapId, basicCoverage: run.basicCoverage, basicChunksReady: run.basicChunksReady, basicChunksTotal: run.basicChunksTotal }))
            .then(async (r) => {
              state.run = null;
              persist();
              lock(false);
              await finished(r);
            })
            .catch((e) => {
              state.run = null;
              lock(false);
              state.failed = { mode: "legacy", key: run.key, request: req, components: run.components, id: st.id, message: e.message, usableMapId: e.usableMapId || run.usableMapId || null, basicCoverage: run.basicCoverage, basicChunksReady: run.basicChunksReady, basicChunksTotal: run.basicChunksTotal, pausedOnRestart: !!e.pausedOnRestart, parts, steps: [], total: run.total, stopped: run.abort.signal.aborted };
              persist();
              showFailure();
            });
          return;
        }
        if (st.stage === "complete") {
          state.failed = null;
          persist();
          if (last?.running) {
            await finished({ id: st.map_id || st.usable_map_id || st.id, notes: st.notes || [], received: st.received_bytes || 0 });
          }
          return;
        }
        if (st.paused_on_restart || st.stage === "paused" || st.stage === "cancelled" || (st.stage === "failed" && st.recoverable)) {
          state.failed = { mode: "legacy", key: job?.key || keyOf("legacy", req, components), request: req, components, id: st.id, stopped: st.stage === "cancelled", message: st.error || "Command restarted while this map was in progress.", usableMapId: st.usable_map_id || null, ...basicCounts(st), pausedOnRestart: !!st.paused_on_restart || st.stage === "paused", parts, steps: [], total: st.received_bytes || 0 };
          persist();
          showFailure();
          return;
        }
      }
    }
    if (!last || !job) return;
    state.failed = last.failed || { ...job, message: "The download was interrupted because Command or this page was closed.", parts: [], steps: [] };
    persist();
    showFailure();
  }

  // ---- place results as readable rows (the select stays the value owner) --
  function syncResults() {
    const select = $("map-search-results");
    let list = $("map-search-list");
    if (!list) {
      list = node("div", "getmap-results");
      list.id = "map-search-list";
      list.setAttribute("role", "listbox");
      list.setAttribute("aria-label", "Search results");
      select.after(list);
    }
    const options = [...select.options].filter((o) => o.value);
    if (!select.hidden) select.hidden = true;
    list.hidden = options.length < 2 || select.dataset.chosen === "1";
    list.replaceChildren();
    for (const o of options) {
      const [name, ...rest] = o.textContent.split(", ");
      const b = node("button");
      b.type = "button";
      b.setAttribute("role", "option");
      b.setAttribute("aria-selected", String(o.selected));
      b.append(node("strong", undefined, name), node("small", undefined, rest.join(", ")));
      b.onclick = () => {
        select.value = o.value;
        select.dataset.chosen = "1";
        select.dispatchEvent(new Event("change"));
        list.hidden = true;
        $("map-search").value = o.textContent;
      };
      list.append(b);
    }
  }
  function watchResults() {
    const select = $("map-search-results");
    if (!select) return;
    new MutationObserver(() => {
      delete select.dataset.chosen;
      syncResults();
    }).observe(select, { childList: true });
    new MutationObserver(syncResults).observe(select, { attributes: true, attributeFilter: ["hidden"] });
  }
  // Preview follows the selection: a changed centre or radius redraws the map
  // and the estimate shortly after the operator stops changing it.
  let previewTimer = 0;
  // An explicit preview (Download pressed before the scheduled one ran)
  // replaces the scheduled one, which would otherwise discard it.
  const unschedulePreview = () => clearTimeout(previewTimer);
  function schedulePreview() {
    clearTimeout(previewTimer);
    previewTimer = setTimeout(() => {
      if (state.run || $("map-shape")?.value !== "circle" || !$("map-settings")?.open) return;
      for (const id of ["map-lat", "map-lon", "map-radius"]) if ($(id).value === "" || !$(id).checkValidity()) return;
      previewRadius().catch(showError);
    }, 450);
  }

  return { syncResults, watchResults, schedulePreview, unschedulePreview, drawPreview, clearPreview, estimate, start, stop, reset, restore, keyOf, get busy() { return !!state.run; }, get runId() { return state.run?.id || state.failed?.id || null; }, get last() { return state.lastFinished || null; }, get failed() { return state.failed; }, get armed() { return !!(state.estimate?.data || state.failed); }, mb };
})();
globalThis.GetMap = GetMap;
GetMap.watchResults();
// Opening Maps & Layers shows the preview and size for the current selection.
new MutationObserver(() => {
  const d = $("map-settings");
  if (d.open && !GetMap.busy && !GetMap.failed && !document.querySelector(".getmap-tiles img, .getmap-offline")) GetMap.schedulePreview();
}).observe($("map-settings"), { attributes: true, attributeFilter: ["open"] });
GetMap.restore().catch(() => {});
