// #111 design proposal renderer — SIMULATION.
// Injected into the real Command dashboard (enhanced launch) so the proposed
// Get a Map states render with the app's own style.css, dialog and tokens.
// It does not download, prepare or store anything. Figures come from a real
// /local/map-prepare-estimate for Connaught Place, 5 km (2 Dec 2026).
(() => {
  const T = window.__P111_TILES; // {tiles:[{src,left,top}], mpp, W, H}
  const F = {
    place: "Connaught Place, New Delhi",
    coords: "28.6318° N, 77.2194° E",
    radius: "5 km",
    tools: 48, data: 226, terrain: 13, cover: 126, // MB rounded: macOS tools 47.7 + estimate 225.7/12.6/125.8
  };
  const total = 412; // 411.8 MB unrounded
  const $ = (s) => document.querySelector(s);
  const h = (tag, attrs = {}, ...kids) => {
    const e = document.createElement(tag);
    for (const [k, v] of Object.entries(attrs)) {
      if (k === "class") e.className = v;
      else if (k === "style") e.style.cssText = v;
      else e.setAttribute(k, v);
    }
    for (const k of kids) e.append(k?.nodeType ? k : document.createTextNode(k));
    return e;
  };
  const css = `
  #map-settings .p111-results{display:grid;gap:6px;margin:-4px 0 14px}
  #map-settings .p111-results button{display:block;width:100%;text-align:left;padding:9px 12px;border:1px solid var(--line);border-radius:10px;background:var(--surface);min-height:0;height:auto}
  #map-settings .p111-results button:hover{background:var(--hover)}
  #map-settings .p111-results strong{display:block;font-size:13px}
  #map-settings .p111-results small{display:block;margin-top:2px;font-size:11.5px;color:var(--muted);white-space:normal;overflow-wrap:anywhere}
  #map-settings .p111-preview{position:relative;height:${T.H}px;border-radius:10px;overflow:hidden;border:1px solid var(--line);background:#e8ece9}
  #map-settings .p111-preview img{position:absolute;width:256px;height:256px;user-select:none}
  #map-settings .p111-preview svg{position:absolute;inset:0;width:100%;height:100%}
  #map-settings .p111-chip{position:absolute;top:10px;left:10px;padding:4px 9px;border-radius:12px;background:rgba(255,255,255,.94);color:var(--ink);font-size:11px;font-weight:650;box-shadow:0 1px 3px rgba(0,0,0,.15)}
  #map-settings .p111-attr{position:absolute;right:0;bottom:0;padding:2px 7px;background:rgba(255,255,255,.88);font-size:10.5px;color:#333;border-top-left-radius:6px}
  #map-settings .p111-scale{position:absolute;right:12px;bottom:24px;font-size:10.5px;color:#222;text-align:center}
  #map-settings .p111-scale i{display:block;height:5px;border:1.5px solid #222;border-top:0;margin-top:2px}
  #map-settings .p111-label{position:absolute;left:12px;bottom:12px;padding:8px 11px;border-radius:9px;background:var(--surface);box-shadow:0 1px 4px rgba(0,0,0,.18);max-width:60%}
  #map-settings .p111-label strong{display:block;font-size:12.5px;white-space:nowrap;overflow:hidden;text-overflow:ellipsis}
  #map-settings .p111-label small{display:block;color:var(--muted);font-size:11px;margin-top:2px}
  #map-settings .p111-offline{position:absolute;inset:12px 12px auto auto;max-width:46%;padding:8px 11px;border-radius:9px;background:var(--surface);box-shadow:0 1px 4px rgba(0,0,0,.15);font-size:11.5px;color:var(--ink)}
  #map-settings .p111-card{margin:16px 0;padding:14px 16px;border:1px solid var(--line);border-radius:12px;background:var(--surface)}
  #map-settings .p111-card.error{background:var(--error-surface);border-color:#e9c3bf}
  #map-settings .p111-head{display:flex;justify-content:space-between;align-items:baseline;gap:12px;margin-bottom:10px}
  #map-settings .p111-head b{font-size:13px}
  #map-settings .p111-head .p111-total{font-size:18px;font-weight:700;white-space:nowrap}
  #map-settings .p111-rows{display:grid;grid-template-columns:1fr auto;gap:6px 12px;margin:0;font-size:12.5px}
  #map-settings .p111-rows dt{color:var(--ink)} #map-settings .p111-rows dt small{display:inline;color:var(--muted);font-size:11.5px;margin:0 0 0 6px}
  #map-settings .p111-rows dd{margin:0;text-align:right;white-space:nowrap}
  #map-settings .p111-note{margin:10px 0 0;font-size:11.5px;color:var(--muted)}
  #map-settings .p111-bar{display:flex;gap:3px;height:10px;margin:4px 0 10px}
  #map-settings .p111-seg{position:relative;border-radius:3px;background:#dde5e1;overflow:hidden;min-width:18px}
  #map-settings .p111-seg.done{background:var(--green)}
  #map-settings .p111-seg.active{background:#f3dfbd}
  #map-settings .p111-seg.active>i{position:absolute;inset:0 auto 0 0;background:#d98a1c}
  #map-settings .p111-seg.active.step>i{width:100%;background:repeating-linear-gradient(45deg,#d98a1c 0 6px,#e8a54a 6px 12px)}
  #map-settings .p111-seg.failed>i{position:absolute;inset:0 auto 0 0;background:var(--danger)}
  #map-settings .p111-legend{list-style:none;margin:0;padding:0;display:grid;grid-template-columns:1fr auto;gap:5px 12px;font-size:12px}
  #map-settings .p111-legend li{display:contents}
  #map-settings .p111-legend span{display:flex;align-items:center;gap:7px}
  #map-settings .p111-legend span::before{content:"";width:9px;height:9px;border-radius:2px;background:#dde5e1;flex:none}
  #map-settings .p111-legend .done span::before{background:var(--green)}
  #map-settings .p111-legend .active span::before{background:#d98a1c}
  #map-settings .p111-legend .failed span::before{background:var(--danger)}
  #map-settings .p111-legend em{font-style:normal;color:var(--muted);text-align:right;white-space:nowrap}
  #map-settings .p111-banner{display:flex;gap:10px;align-items:flex-start;margin:0 0 14px;padding:12px 14px;border-radius:12px;background:var(--greenwash);color:var(--ink)}
  #map-settings .p111-banner .tick{flex:none;width:22px;height:22px;border-radius:50%;background:var(--green);color:#fff;display:grid;place-items:center;font-size:13px;font-weight:700}
  #map-settings .p111-banner b{display:block;font-size:13.5px}
  #map-settings .p111-banner small{display:block;font-size:12px;color:var(--muted);margin-top:2px}
  #map-settings .saved-map-row.p111-new{outline:2px solid var(--green);outline-offset:-2px;border-radius:10px}
  .p111-sim{display:block;width:fit-content;margin:6px 0 0;padding:3px 9px;border-radius:8px;background:#fff7d6;color:#6b5000;font-size:11px;font-weight:650}
  `;
  function ensureStyle() {
    if (!$("#p111-style")) document.head.append(h("style", { id: "p111-style" }, css));
  }
  function clear() {
    document.querySelectorAll("[data-p111]").forEach((e) => e.remove());
    document.querySelectorAll("[data-p111-hidden]").forEach((e) => { e.hidden = false; e.style.removeProperty("display"); e.removeAttribute("data-p111-hidden"); });
    document.querySelectorAll(".p111-new").forEach((e) => e.classList.remove("p111-new"));
    for (const id of ["#map-search", "#search-map"]) if ($(id)) $(id).disabled = false;
    document.querySelectorAll(".map-radius-presets button").forEach((b) => (b.disabled = false));
  }
  const hide = (e) => { if (e && !e.hasAttribute("data-p111-hidden")) { e.hidden = true; e.style.setProperty("display", "none", "important"); e.setAttribute("data-p111-hidden", ""); } };
  const mark = (e) => (e.setAttribute("data-p111", ""), e);
  const tab = (id) => $("#tab-" + id).click();
  const sim = (text) => { const head = document.querySelector("#map-title").parentElement; head.append(mark(h("span", { class: "p111-sim" }, "Proposed design · simulation — " + text))); return document.createTextNode(""); };
  const footerPrimary = (label, opts = {}) => {
    const b = $("#download-map");
    b.dataset.p111Label ??= b.textContent;
    b.textContent = label;
    b.disabled = !!opts.disabled;
  };
  function preview(mode) {
    const box = mark(h("div", { class: "p111-preview", role: "img", "aria-label": `Map preview of ${F.place}, ${F.radius} radius` }));
    const r = 5000 / T.mpp;
    if (mode === "online") {
      for (const t of T.tiles) box.append(h("img", { src: t.src, alt: "", style: `left:${t.left}px;top:${t.top}px` }));
      box.append(h("span", { class: "p111-chip" }, "Preview only · online map, not part of the download"));
      const km = 2000 / T.mpp;
      box.append(h("div", { class: "p111-scale", style: `width:${km.toFixed(0)}px` }, "2 km", h("i")));
      box.append(h("span", { class: "p111-attr" }, "© OpenStreetMap contributors"));
    } else {
      box.style.background = "repeating-linear-gradient(0deg,transparent 0 31px,#dfe6e2 31px 32px),repeating-linear-gradient(90deg,transparent 0 31px,#dfe6e2 31px 32px),#f4f6f5";
      box.append(h("span", { class: "p111-offline" }, h("b", {}, "Map preview needs internet. "), "The circle shows the area to scale; everything else works offline."));
    }
    const svg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
    svg.innerHTML = `<circle cx="${T.W / 2}" cy="${T.H / 2}" r="${r}" fill="rgba(23,101,76,.16)" stroke="#17654c" stroke-width="2.5" stroke-dasharray="7 5"/><circle cx="${T.W / 2}" cy="${T.H / 2}" r="4" fill="#17654c" stroke="#fff" stroke-width="2"/>`;
    svg.setAttribute("viewBox", `0 0 ${T.W} ${T.H}`);
    svg.setAttribute("preserveAspectRatio", "xMidYMid slice");
    box.append(svg);
    box.append(h("div", { class: "p111-label" }, h("strong", {}, F.place), h("small", {}, `${F.coords} · ${F.radius} radius · 79 km²`)));
    const host = $(".map-selection-preview");
    [...host.children].forEach(hide);
    host.prepend(box);
  }
  function estimateCard(variant) {
    const over = variant === "over";
    const t = over ? "1.3 GB" : `${total} MB`; // shown with ≈
    const rows = over
      ? [["Map data", "Southern Zone region extract", "1,080 MB"], ["Terrain & elevation", "4 tiles", "50 MB"], ["Land cover", "1 tile", "126 MB"]]
      : [["Preparation tools", "one-time, macOS", `${F.tools} MB`], ["Map data", "Northern Zone region extract", `${F.data} MB`], ["Terrain & elevation", "1 tile", `${F.terrain} MB`], ["Land cover", "1 tile", `${F.cover} MB`], ["Already on this Command", "verified cache, reused", "0 MB"]];
    const dl = h("dl", { class: "p111-rows" });
    for (const [a, b, c] of rows) dl.append(h("dt", {}, a, h("small", {}, b)), h("dd", {}, c));
    const card = mark(h("section", { class: "p111-card" + (over ? " error" : ""), "aria-label": "Download size" },
      h("div", { class: "p111-head" }, h("b", {}, "Download size"), h("span", { class: "p111-total" }, (over ? "" : "≈ ") + t)),
      dl,
      over
        ? h("p", { class: "p111-note", style: "color:var(--danger);font-weight:600" }, "This area needs more than the 1 GB limit for one map. Choose a smaller radius or a centre away from the region boundary.")
        : h("p", { class: "p111-note" }, "Needs about 504 MB of disk; 212 GB free. Download map approves this once: if the area needs more than estimated, Command continues without asking again, up to the 1 GB limit per map.")));
    return card;
  }
  const segs = [
    ["Preparation tools", F.tools], ["Map data", F.data], ["Terrain & elevation", F.terrain], ["Land cover", F.cover],
  ];
  function progressCard(p) {
    // p: {done: index of segments fully done, activeMB, step, failed, extra}
    const bar = h("div", { class: "p111-bar", role: "progressbar", "aria-valuemin": "0", "aria-valuemax": String(total), "aria-valuenow": String(p.receivedMB), "aria-label": "Map download progress" });
    const legend = h("ul", { class: "p111-legend" });
    segs.forEach(([name, mb], i) => {
      let cls = i < p.done ? "done" : i === p.done && !p.step ? (p.failed ? "failed" : "active") : "";
      const seg = h("div", { class: "p111-seg " + cls, style: `flex:${mb} 1 0` });
      if (cls === "active" || cls === "failed") seg.append(h("i", { style: `width:${Math.min(100, (p.activeMB / mb) * 100).toFixed(1)}%` }));
      bar.append(seg);
      const right = cls === "done" ? `${mb} MB` : cls === "active" ? (p.extra ? `${p.activeMB} MB · estimate was ${mb} MB` : `${p.activeMB} of ${mb} MB`) : cls === "failed" ? `stopped at ${p.activeMB} MB` : `waiting · ${mb} MB`;
      legend.append(h("li", { class: cls }, h("span", {}, name), h("em", {}, right)));
    });
    for (const [i, name] of ["Processing map features", "Checking map quality"].entries()) {
      const cls = p.step === undefined ? "" : i < p.step ? "done" : i === p.step ? "active" : "";
      const seg = h("div", { class: "p111-seg step " + cls, style: "flex:0 0 44px" });
      if (cls === "active") seg.append(h("i"));
      bar.append(seg);
      legend.append(h("li", { class: cls }, h("span", {}, name), h("em", {}, cls === "active" ? "in progress" : cls === "done" ? "done" : "after download")));
    }
    return [bar, legend];
  }
  function progress(p) {
    const [bar, legend] = progressCard(p);
    const headline = p.failed
      ? h("b", {}, "Map download stopped")
      : p.step !== undefined
        ? h("b", {}, `Downloaded ${p.receivedMB} MB · ${p.step === 0 ? "processing map features" : "checking map quality"}`)
        : h("b", {}, p.extra ? `${p.receivedMB} MB downloaded · estimate was ${total} MB` : `${p.receivedMB} MB of ${total} MB`);
    const right = p.failed || p.step !== undefined ? "" : p.extra ? "" : `${Math.floor((p.receivedMB / total) * 100)}%`;
    const card = mark(h("section", { class: "p111-card" + (p.failed ? " error" : ""), "aria-live": "polite" },
      h("div", { class: "p111-head" }, headline, h("span", { class: "p111-total", style: "font-size:15px" }, right)),
      bar, legend));
    if (p.extra) card.append(h("p", { class: "p111-note", style: "color:var(--ink)" }, `This area needs ${p.extra} MB more than estimated. Command continues without asking again; the map stays within the 1 GB limit.`));
    if (p.failed) {
      card.append(h("p", { class: "p111-note", style: "color:var(--ink);font-size:12.5px" }, "Map data could not be downloaded: the connection to download.geofabrik.de was lost."));
      card.append(h("p", { class: "p111-note" }, `Nothing was added to My Maps and your existing maps are unchanged. The ${p.receivedMB} MB already verified is kept, so Retry continues from there without asking for approval again.`));
      const d = h("details", { class: "p111-note" }, h("summary", {}, "Technical details"), h("pre", { style: "white-space:pre-wrap;font-size:11px;margin:6px 0 0" }, "map data: unexpected EOF after 137 363 456 bytes (HTTP 200, Content-Length 236 693 408); resume offset retained"));
      card.append(d);
    } else if (p.step === undefined) {
      card.append(h("p", { class: "p111-note" }, "You can close this window; the download continues. Stop download keeps verified data for next time."));
    }
    return card;
  }
  function getMapBase(mode) {
    tab("map-preparation");
    $("#map-search").value = F.place;
    preview(mode);
    hide($(".map-optional-terrain")); // enhanced maps always include terrain & land cover
    hide($("#map-search-results"));
    hide($("#map-preparation-status"));
  }
  const states = {
    search() {
      tab("map-preparation");
      $("#map-search").value = "Connaught Place";
      // real /local/map-search results for "Connaught Place", 2 Dec 2026
      const results = [
        ["Connaught Place", "New Delhi, Delhi, 110001, India"],
        ["康樂廣場 Connaught Place", "政府山 Government Hill, 中環 Central, 中西區 Central and Western District, 香港島 Hong Kong Island, 香港 Hong Kong, 中国"],
        ["康樂廣場 Connaught Place", "中環 Central, 中西區 Central and Western District, 香港島 Hong Kong Island, 香港 Hong Kong, 中国"],
      ];
      const list = mark(h("div", { class: "p111-results", role: "listbox", "aria-label": "Search results" }));
      for (const [name, ctx] of results) list.append(h("button", { type: "button", role: "option" }, h("strong", {}, name), h("small", {}, ctx)));
      $(".map-search-row").after(list);
      $(".map-selection-preview").before(sim("3 real search results; choosing one sets the centre and shows the preview"));
      const host = $(".map-selection-preview");
      [...host.children].forEach(hide);
      host.prepend(mark(h("div", { class: "p111-preview", style: "display:grid;place-items:center;background:#f4f6f5" }, h("span", { class: "muted", style: "font-size:12.5px" }, "Choose a place or enter coordinates to see the area on a map."))));
      hide($(".map-optional-terrain")); hide($("#prep-legacy-fold"));
      footerPrimary("Download map", { disabled: true });
    },
    preview() {
      getMapBase("online");
      $(".map-selection-preview").before(sim("live OSM preview of the selected area"));
      $("#prep-legacy-fold").before(estimateCard());
      footerPrimary(`Download map · ${total} MB`);
    },
    estimate() {
      states.preview();
      $(".p111-card").scrollIntoView({ block: "end" });
    },
    offline() {
      getMapBase("offline");
      $(".map-selection-preview").before(sim("preview when the online map cannot be reached"));
      $("#prep-legacy-fold").before(estimateCard());
      footerPrimary(`Download map · ${total} MB`);
    },
    over() {
      getMapBase("online");
      $(".map-selection-preview").before(sim("estimate above the 1 GB hard limit (illustrative figures)"));
      $("#prep-legacy-fold").before(estimateCard("over"));
      footerPrimary("Download map", { disabled: true });
      $(".p111-card").scrollIntoView({ block: "end" });
    },
    progress() {
      getMapBase("online");
      $(".map-selection-preview").before(sim("one approval given; one progress bar from real bytes"));
      $("#map-search").disabled = true; $("#search-map").disabled = true;
      document.querySelectorAll(".map-radius-presets button").forEach((b) => (b.disabled = true));
      $(".map-radius-presets").after(progress({ done: 1, activeMB: 131, receivedMB: F.tools + 131 }));
      footerPrimary("Stop download");
      hide($("#prep-legacy-fold"));
      $("#download-map").classList.remove("primary");
      $(".p111-card").scrollIntoView({ block: "end" });
    },
    exceeded() {
      states.progress();
      document.querySelectorAll("[data-p111].p111-card").forEach((e) => e.remove());
      $(".p111-sim").textContent = "Proposed design · simulation — download needs more than estimated: no new prompt";
      $(".map-radius-presets").after(progress({ done: 3, activeMB: 145, receivedMB: 431, extra: 19 }));
      $(".p111-card").scrollIntoView({ block: "end" });
    },
    processing() {
      states.progress();
      document.querySelectorAll("[data-p111].p111-card").forEach((e) => e.remove());
      $(".p111-sim").textContent = "Proposed design · simulation — download done; processing stages have no byte count, so no percentage";
      $(".map-radius-presets").after(progress({ done: 4, step: 0, receivedMB: total }));
      $(".p111-card").scrollIntoView({ block: "end" });
    },
    failed() {
      getMapBase("online");
      $(".map-selection-preview").before(sim("failure stays on Get a Map with Retry"));
      $(".map-radius-presets").after(progress({ done: 1, activeMB: 131, receivedMB: F.tools + 131, failed: true }));
      footerPrimary("Retry");
      hide($("#prep-legacy-fold"));
      $("#download-map").classList.add("primary");
      $(".p111-card").scrollIntoView({ block: "end" });
    },
    done() {
      tab("maps-library");
      const list = $("#saved-map-list");
      const row = list.firstElementChild.cloneNode(true);
      mark(row);
      row.classList.add("p111-new");
      row.querySelector("strong").textContent = "Connaught Place, New Delhi · 5 km";
      row.querySelector("small").textContent = "Enhanced · 498 MB · just now";
      const tag = row.querySelector(".map-row-tag");
      tag.textContent = "New"; tag.classList.remove("warn");
      list.prepend(row);
      $("#saved-map-count").textContent = "2 saved maps · click a map to use it";
      $("#maps-library .map-list-heading").before(sim("completion switches to My Maps; the new map is not activated"),
        mark(h("div", { class: "p111-banner", role: "status" }, (() => { const t = h("span", { class: "tick", "aria-hidden": "true" }); t.innerHTML = '<svg viewBox="0 0 24 24" width="14" height="14" fill="none" stroke="#fff" stroke-width="3" stroke-linecap="round" stroke-linejoin="round"><path d="M5 12.5l4.5 4.5L19 7.5"/></svg>'; return t; })(),
          h("div", {}, h("b", {}, "Map download finished"), h("small", {}, "Connaught Place · 5 km is saved below. Your current map is unchanged; select the new map to use it.")))));
    },
  };
  window.P111 = { show(name) { ensureStyle(); clear(); const b = $("#download-map"); if (b.dataset.p111Label) { b.textContent = b.dataset.p111Label; b.disabled = false; b.classList.add("primary"); } states[name](); }, names: Object.keys(states) };
})();
