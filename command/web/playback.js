"use strict";
(() => {
  const $ = (id) => document.getElementById(id),
    ns = "http://www.w3.org/2000/svg";
  let travelRequest = 0,
    recordingContext = true,
    recordIntent = false,
    recordingIdentity;
  window.OperationalModes = {
    update: updateMode,
    get showRecording() {
      return recordingContext && recordingInProgress();
    },
  };
  let travel,
    suspended = false,
    suspendedLayout,
    suspendedInspection,
    travelMap,
    travelBasis;
  const recordingInProgress = () => {
    const r = window.recordingLiveState?.()?.recording;
    return !!(r?.active || r?.status === "active" || r?.status === "paused");
  };
  const locked = () => !window.recordingLiveState?.() || recordingInProgress();
  const lockReason = () =>
    !window.recordingLiveState?.()
      ? "Waiting for Command recording state before historical navigation."
      : "Stop or discard the ongoing recording before historical navigation.";
  let active = false,
    session,
    frame,
    position = 0,
    playing = false,
    speed = 1,
    lastTick = 0,
    busy = false,
    revision = 0;
  let follow = true,
    angle = 0,
    anchorEnhanced,
    travelEnhanced,
    travelPinnedMap,
    travelPinFailed,
    selected,
    filters = new Map(),
    epochs = {},
    transform = [0, 0, 1],
    layers = {},
    savedLayout,
    savedAppearance;
  const api = async (url, signal) => {
    const r = await fetch(url, { signal });
    const data = await r.json();
    if (!r.ok) throw Error(data.message || "Recording unavailable");
    return data;
  };
  const label = (tag, value, cls) => {
    const e = document.createElement(tag);
    e.textContent = value;
    if (cls) e.className = cls;
    return e;
  };
  const clock = (s) => {
    s = Math.max(0, Math.floor(s));
    return `${Math.floor(s / 60)}:${String(s % 60).padStart(2, "0")}`;
  };
  function interruptionDuration(seconds) {
    const hours = Math.floor(seconds / 3600),
      minutes = Math.floor((seconds % 3600) / 60),
      secs = Number((seconds % 60).toFixed(1));
    return `${hours ? hours + "h " : ""}${minutes ? minutes + "m " : ""}${secs}s`;
  }
  function locationAt(t) {
    if (travel) return { wall: Date.parse(travel.start) + t * 1000 };
    let wall = Date.parse(session.metadata.started_at),
      elapsed = 0;
    for (const g of session.groups) {
      if (t < g.Offset) return { wall: wall + (t - elapsed) * 1000 };
      if (t < g.Offset + 4)
        return { wall: Math.max(wall, Date.parse(g.From) - 1), notice: g };
      wall = Math.max(wall, Date.parse(g.SkipUntil));
      elapsed = g.Offset + 4;
    }
    return {
      wall: Math.min(
        Date.parse(session.metadata.cutoff_at),
        wall + (t - elapsed) * 1000,
      ),
    };
  }
  function inspection(title, content) {
    $("historical-title").textContent = title;
    $("historical-content").replaceChildren(
      typeof content === "string" ? label("pre", content) : content,
    );
    if (!$("historical-inspection").open)
      $("historical-inspection").showModal();
  }
  // SVG evidence is passive geometry only. Never execute stored DOM handlers or
  // resolve an external URL from a recording. Pinned data images are permitted.
  function viewportTransform(current, basis) {
    const a = basis?.viewport,
      v = current?.viewport;
    if (
      !a ||
      !v ||
      !Number.isFinite(a.scale) ||
      !Number.isFinite(v.scale) ||
      v.scale <= 0
    )
      return [0, 0, 1];
    const z = a.scale / v.scale;
    return [
      (v.cx - a.cx) * a.scale + basis.width / 2 - (current.width / 2) * z,
      (a.cy - v.cy) * a.scale + basis.height / 2 - (current.height / 2) * z,
      z,
    ];
  }
  const pinnedClipMetadata = new Map();
  async function restorePinnedClips(checkpoint, signal) {
    if (!checkpoint?.common?.map_svg) return;
    const c = checkpoint.common,
      map = geometry(c.map_svg),
      references = [...map.querySelectorAll("[clip-path]")]
        .map(
          (n) => n.getAttribute("clip-path").match(/^url\(#([^()]+)\)$/)?.[1],
        )
        .filter(Boolean),
      missing = new Set(
        references.filter(
          (id) => !map.querySelector(`[id="${CSS.escape(id)}"]`),
        ),
      );
    if (!missing.size) return;
    const v = c.viewport,
      clips = [];
    let mapWrap = 0;
    if (v && Number.isFinite(v.scale))
      for (const hash of checkpoint.assets || []) {
        let metadata = pinnedClipMetadata.get(hash);
        if (metadata === undefined) {
          const response = await fetch(
            `/local/presentation/saved?id=${encodeURIComponent(session.metadata.id)}&asset=${encodeURIComponent(hash)}`,
            { signal },
          );
          if (!response.ok) continue;
          const reader = response.body.getReader(),
            chunks = [];
          let bytes = 0,
            tooLarge = false;
          for (;;) {
            const part = await reader.read();
            if (part.done) break;
            bytes += part.value.length;
            if (bytes > 32 * 1024 * 1024) {
              tooLarge = true;
              await reader.cancel();
              break;
            }
            chunks.push(part.value);
          }
          metadata = null;
          if (!tooLarge) {
            const buffer = new Uint8Array(bytes);
            let offset = 0;
            for (const chunk of chunks) {
              buffer.set(chunk, offset);
              offset += chunk.length;
            }
            try {
              const data = JSON.parse(new TextDecoder().decode(buffer));
              if (
                Array.isArray(data.core_bounds) &&
                data.core_bounds.length === 4 &&
                data.core_bounds.every(Number.isFinite) &&
                typeof data.chunk_key === "string" &&
                data.chunk_key.length <= 256 &&
                /^[A-Za-z0-9_.:-]+$/.test(data.chunk_key)
              )
                metadata = {
                  core_bounds: data.core_bounds,
                  chunk_key: data.chunk_key,
                };
              if (Number.isFinite(data.plan?.request?.lon))
                metadata = { ...(metadata || {}), wrap: data.plan.request.lon };
            } catch {}
          }
          pinnedClipMetadata.set(hash, metadata);
          if (pinnedClipMetadata.size > 8192)
            pinnedClipMetadata.delete(pinnedClipMetadata.keys().next().value);
        }
        if (Number.isFinite(metadata?.wrap)) mapWrap = metadata.wrap;
        if (metadata?.chunk_key && missing.has("clip-" + metadata.chunk_key))
          clips.push(metadata);
      }
    if (v && clips.length) {
      const previousWrap = GeoMap.setWrap(mapWrap);
      try {
        for (const metadata of clips) {
          radiusClip(map, metadata, (p) => [
            (p[0] - v.cx) * v.scale + c.width / 2,
            c.height / 2 - (p[1] - v.cy) * v.scale,
          ]);
          missing.delete("clip-" + metadata.chunk_key);
        }
      } finally {
        GeoMap.setWrap(previousWrap);
      }
    }
    if (missing.size) {
      checkpoint.asset_warnings = [
        ...(checkpoint.asset_warnings || []),
        "Some legacy recorded map clipping definitions are unavailable; affected layers are not substituted.",
      ];
      for (const node of map.querySelectorAll("[clip-path]")) {
        const id = node
          .getAttribute("clip-path")
          .match(/^url\(#([^()]+)\)$/)?.[1];
        if (missing.has(id)) node.remove();
      }
    }
    c.map_svg = map.innerHTML;
  }
  function geometry(source) {
    const doc = new DOMParser().parseFromString(
      `<svg xmlns="${ns}">${source || ""}</svg>`,
      "image/svg+xml",
    );
    const group = document.createElementNS(ns, "g");
    const allowed = new Set([
      "svg",
      "g",
      "defs",
      "path",
      "circle",
      "ellipse",
      "rect",
      "line",
      "polyline",
      "polygon",
      "text",
      "tspan",
      "image",
      "clippath",
      "lineargradient",
      "radialgradient",
      "stop",
      "pattern",
      "mask",
    ]);
    for (const e of [...doc.querySelectorAll("*")]) {
      if (!allowed.has(e.localName.toLowerCase())) {
        e.remove();
        continue;
      }
      for (const a of [...e.attributes]) {
        const v = a.value.trim();
        if (
          a.name.toLowerCase().startsWith("on") ||
          a.name === "style" ||
          (a.name === "style" && /[<>]|url\(\s*[^#]/i.test(v)) ||
          (/href$/i.test(a.name) &&
            !v.startsWith("#") &&
            !/^data:image\/(png|jpeg|webp);base64,/i.test(v)) ||
          (/url\(/i.test(v) && !/^url\(\s*#[A-Za-z0-9_.:-]+\s*\)$/.test(v))
        )
          e.removeAttribute(a.name);
      }
    }
    for (const e of [...doc.documentElement.children])
      group.append(document.importNode(e, true));
    return group;
  }
  function identity(p, id) {
    const party = p.device?.snapshot?.party || p.identity;
    return party?.id || party?.name || id;
  }
  function permitted(id) {
    return (
      frame?.checkpoint?.parties?.[id]?.visible === true &&
      filters.get(id) !== false &&
      (!travel ||
        !$("travel-offline").checked ||
        travel.contacts?.[id] === "healthy")
    );
  }
  function detail() {
    const root = $("selected-detail");
    root.replaceChildren();
    const p = frame?.checkpoint?.parties?.[selected];
    root.append(label("p", "Historical · READ ONLY", "historical-party"));
    if (!p?.visible || !permitted(selected)) {
      root.append(label("p", "Select a permitted historical party."));
      return;
    }
    root.append(
      label("h2", identity(p, selected)),
      label(
        "p",
        `${travel ? "Capture playhead" : "Displayed at"}: ${new Date(frame.presentation_at).toLocaleString(undefined, { timeZoneName: "short" })}`,
      ),
    );
    const d = p.device || {},
      fix = d.location?.fix || d.snapshot?.fix || {};
    const facts = [
      [
        "Original fix",
        fix.observed_at
          ? new Date(fix.observed_at).toLocaleString(undefined, {
              timeZoneName: "short",
            })
          : "Unavailable",
      ],
      [
        "Qualified distance",
        d.total_m == null
          ? "Unavailable"
          : d.total_m >= 1000
            ? `${(d.total_m / 1000).toFixed(2)} km`
            : `${d.total_m.toFixed(1)} m`,
      ],
      [
        "Accuracy at time",
        fix.horizontal_accuracy_m == null
          ? "Unavailable"
          : `± ${fix.horizontal_accuracy_m} m`,
      ],
      [
        "GNSS quality",
        (d.gnss_condition || "Unavailable").replaceAll("_", " "),
      ],
      [
        "Command contact",
        (d.contact_condition || "Unavailable").replaceAll("_", " "),
      ],
      [
        "Battery",
        d.snapshot?.health?.battery_percent == null
          ? "Unavailable"
          : `${d.snapshot.health.battery_percent}%`,
      ],
    ];
    const dl = label("dl", "", "historical-values");
    for (const [key, value] of facts)
      dl.append(label("dt", key), label("dd", value));
    root.append(dl);
    if (p.panel) {
      const extra = document.createElement("details");
      extra.append(
        label("summary", "Original displayed panel"),
        label("pre", p.panel, "historical-detail"),
      );
      root.append(extra);
    }
    const quality = label("button", "Quality at this time ›");
    quality.onclick = () => showQuality();
    root.append(quality);
    root.append(
      label(
        "p",
        `${travel ? "Retained range parties" : "Included parties"} ${session.metadata.included.length} of ${session.metadata.total_parties}`,
      ),
      label(
        "small",
        travel
          ? "Unknown gaps remain unknown. View filters do not modify retained originals."
          : "Evidence gaps remain marked. View preferences do not modify the recording.",
      ),
    );
  }
  function showQuality() {
    const policy = frame?.checkpoint?.common.policy || {},
      dl = label("dl", "", "historical-values");
    for (const [key, value] of Object.entries(policy))
      dl.append(
        label("dt", key.replaceAll("_", " ")),
        label(
          "dd",
          typeof value === "object" ? JSON.stringify(value) : String(value),
        ),
      );
    inspection(
      travel
        ? "Travel Back policy snapshot · READ ONLY"
        : "Historical quality · READ ONLY",
      dl,
    );
  }
  function responsivePanels() {
    const main = document.querySelector("main");
    if (
      innerWidth <= 800 &&
      !main.classList.contains("parties-closed") &&
      !main.classList.contains("details-closed")
    )
      main.classList.add("parties-closed");
    $("toggle-parties").setAttribute(
      "aria-expanded",
      String(!main.classList.contains("parties-closed")),
    );
    $("close-details").setAttribute(
      "aria-expanded",
      String(!main.classList.contains("details-closed")),
    );
  }
  function repaint() {
    if (!active) return;
    responsivePanels();
    const root = $("tracks");
    root.replaceChildren();
    const checkpoint = frame?.checkpoint;
    $("no-parties").hidden = true;
    $("devices").replaceChildren();
    $("count").textContent = checkpoint
      ? `${Object.keys(checkpoint.parties).filter((id) => permitted(id)).length} / ${Object.keys(checkpoint.parties).length}`
      : "0";
    if (!checkpoint) {
      $("playback-evidence").hidden = true;
      $("playback-sos").hidden = true;
      $("playback-status").textContent =
        "Unverified presentation evidence · no recorded rendered state yet";
      globalThis.PlaybackEnhanced?.update({ enhanced: null });
      detail();
      return;
    }
    const c = checkpoint.common || {},
      basis = travel ? c : follow ? c : anchor || c,
      w = basis.width || 1280,
      h = basis.height || 720;
    root.setAttribute("viewBox", `0 0 ${w} ${h}`);
    root.setAttribute("preserveAspectRatio", "xMidYMid meet");
    const world = document.createElementNS(ns, "g");
    world.id = "historical-world";
    world.setAttribute(
      "transform",
      `translate(${transform[0]} ${transform[1]}) scale(${transform[2]}) rotate(${angle} ${w / 2} ${h / 2})`,
    );
    const evidence = document.createElementNS(ns, "g");
    if (!follow && !travel) {
      const [dx, dy, z] = viewportTransform(c, basis);
      evidence.setAttribute("transform", `translate(${dx} ${dy}) scale(${z})`);
    }
    const map = geometry(
      travel ? c.map_svg : follow ? c.map_svg : (inspectorMap ?? c.map_svg),
    );
    for (const child of map.querySelectorAll("[data-layer]"))
      if (layers[child.dataset.layer] === false) child.remove();
    world.append(map);
    // Enhanced reconstruction (#96): re-render the recorded cartography from
    // the pinned revision beneath this frozen evidence, following the same
    // basis frame the map geometry came from.
    const enhancedBasis = travel ? travelEnhanced : follow ? checkpoint.enhanced : (anchorEnhanced ?? checkpoint.enhanced);
    const enhancedViewport = travel
      ? (travelMap?.viewport || travelBasis)
      : (follow ? c.viewport : (anchor?.viewport || c.viewport));
    globalThis.PlaybackEnhanced?.update({
      enhanced: enhancedBasis,
      viewport: enhancedViewport,
      width: w,
      height: h,
      transform,
      angle,
      // Inspection consistency: the appearance follows the frame whose
      // enhanced evidence is actually reconstructed — the anchor frame when
      // its enhanced evidence is in effect, otherwise the advancing playback
      // frame. Mixing one frame's style variant with another frame's evidence
      // rebuilds the reconstruction into an appearance that evidence never had.
      night: (travel
        ? travelMap?.appearance
        : follow
          ? checkpoint.common?.appearance
          : (anchorEnhanced ? anchor?.appearance : checkpoint.common?.appearance)) === "night",
    })?.then?.(() => {
      if (frame?.checkpoint) updateEvidence(frame.checkpoint);
    });
    for (const [id, p] of Object.entries(checkpoint.parties)) {
      const card = label(
          "section",
          "",
          "historical-party" + (!p.visible ? " locked" : ""),
        ),
        row = label("label", identity(p, id));
      const check = document.createElement("input");
      check.type = "checkbox";
      check.checked = permitted(id);
      check.disabled = !p.visible || follow;
      check.setAttribute("aria-label", `Show ${identity(p, id)}`);
      check.onchange = () => {
        filters.set(id, check.checked);
        repaint();
      };
      row.append(check);
      // Workspace search/filters: Online = a qualified position in this view
      // (Travel Back: at the playhead; saved recording: in the frozen state).
      const located =
        p.visible && !!(travel ? p.device?.location?.fix : p.device?.current_position);
      card.dataset.search = `${identity(p, id)} ${p.device?.snapshot?.party?.name || ""} ${id}`.toLowerCase();
      card.dataset.contact = located ? "healthy" : "historical";
      card.dataset.attention = String(p.visible && !located);
      if (id === selected) card.classList.add("historical-selected");
      if (p.device?.track_color)
        card.style.setProperty("--track", p.device.track_color);
      const meta = p.visible ? [] : ["Unselected · locked by original visibility"];
      card.append(row);
      const choose = label("button", identity(p, id), "historical-party-name");
      choose.setAttribute("aria-label", `Details for ${identity(p, id)}`);
      choose.disabled = !p.visible;
      choose.onclick = () => {
        selected = id;
        document.querySelector("main").classList.remove("details-closed");
        for (const other of $("devices").querySelectorAll(
          ".historical-selected",
        ))
          other.classList.remove("historical-selected");
        card.classList.add("historical-selected");
        responsivePanels();
        detail();
      };
      row.firstChild?.remove();
      row.prepend(choose);
      if (p.device?.snapshot?.party?.name) meta.push(p.device.snapshot.party.name);
      if (p.visible)
        meta.push(
          travel && !p.device?.location?.fix
            ? "No qualified fix yet"
            : `Historic position · ${new Date(frame.presentation_at).toLocaleTimeString()}`,
        );
      card.append(label("small", meta.join(" · "), "party-meta"));
      $("devices").append(card);
      if (permitted(id)) {
        const g = geometry(p.svg);
        g.dataset.historicalParty = id;
        evidence.append(g);
      }
    }
    world.append(evidence);
    root.append(world);
    const excluded = Object.entries(session.metadata.participation || {})
      .filter(([id]) => !session.metadata.included.includes(id))
      .map(([id, p]) => ({ ...p, device_id: id }));
    // The frozen full manifest supplies permitted excluded identities only.
    if (excluded.length) {
      $("devices").append(label("p", "Excluded · metadata only"));
      for (const p of excluded)
        $("devices").append(
          label(
            "div",
            p.party?.id || p.device_id || p.device || "Excluded party",
            "historical-party locked",
          ),
        );
    }
    const alerts = Object.entries(checkpoint.parties).flatMap(([id, p]) =>
      permitted(id) ? p.sos || [] : [],
    );
    $("playback-sos").hidden = !alerts.length;
    $("playback-sos").textContent = alerts.length
      ? `● Recording SOS · ${alerts.length} historical notification${alerts.length > 1 ? "s" : ""}`
      : "";
    // The tag names what the frame actually recorded. Enhanced evidence
    // (enhancedBasis, resolved above) is the truthful map claim for enhanced
    // frames — calling them "Blank canvas" misrepresents the recording even
    // when reconstruction is honestly suppressed (the evidence surface then
    // carries the suppression disclosure).
    $("map-mode-label").textContent = travel
      ? travelEnhanced?.map_id
        ? "Enhanced offline map · view snapshot"
        : map.querySelector('[data-layer="offline-map"]')
          ? "Offline geographic map · view snapshot"
          : "Blank canvas"
      : enhancedBasis?.map_id
        ? "Enhanced offline map · recorded revision"
        : checkpoint.map_id
          ? "Offline geographic map · recorded revision"
          : "Blank canvas";
    updateEvidence(checkpoint);
    detail();
  }
  // Time can advance within a single checkpoint while crossing an evidence
  // boundary; update the status even when no new frame fetch is necessary.
  function updateEvidence(checkpoint) {
    if (travel) {
      $("playback-status").textContent = `Qualified distance ${Object.entries(
        checkpoint.parties || {},
      )
        .reduce(
          (n, [id, p]) => n + (permitted(id) ? p.device?.total_m || 0 : 0),
          0,
        )
        .toFixed(
          1,
        )} m · Unknown gaps preserved` +
        (travelPinFailed
          ? " · Enhanced map revision could not be pinned; cartographic reconstruction unavailable — positions and operational evidence are unaffected."
          : "") +
        (globalThis.PlaybackEnhanced?.status
          ? " · " + globalThis.PlaybackEnhanced.status
          : "");
      return;
    }
    const trailing = session.metadata.trailing_unverified_interval;
    const wall = locationAt(position).wall;
    const intervals = [
      trailing,
      ...(session.facts || [])
        .filter((f) => f.Kind === "unverified")
        .map((f) => f.Data),
    ].filter(Boolean);
    const limitations = intervals.filter(
      (f) => Date.parse(f.from) <= wall && Date.parse(f.until) >= wall,
    );
    $("playback-evidence").hidden = !limitations.length;
    if (limitations.length) {
      const format = (value) =>
        value
          ? new Date(value).toLocaleString(undefined, { timeZoneName: "short" })
          : "unknown";
      $("playback-evidence-detail").textContent =
        limitations
          .map(
            (item) =>
              `${item.reason || "Reason unavailable"} · ${format(item.from)} – ${format(item.until)}`,
          )
          .join("; ") +
        ". Presentation status does not determine GNSS validity.";
    }
    $("playback-status").textContent =
      (follow
        ? "Frozen display · original recorded viewport"
        : "INSPECTION VIEW — MODIFIED DURING PLAYBACK") +
      " · read-only evidence" +
      (checkpoint.asset_warnings?.length
        ? " · " + checkpoint.asset_warnings.join(" ")
        : "") +
      (globalThis.PlaybackEnhanced?.status
        ? " · " + globalThis.PlaybackEnhanced.status
        : "");
  }
  let inspectorMap, anchor;
  let controller;
  async function seek(t, explicit = true) {
    if (!session) return;
    position = Math.max(0, Math.min(session.duration, t));
    const target = locationAt(position);
    if (travel) {
      frame = travelFrame(target.wall);
      repaint();
      $("playback-seek").value = position;
      $("playback-elapsed").textContent =
        `${clock(position)} / ${clock(session.duration)}`;
      $("presentation-time").textContent = new Date(
        target.wall,
      ).toLocaleString();
      return;
    }
    $("playback-seek").value = position;
    $("playback-elapsed").textContent =
      `${clock(position)} / ${clock(session.duration)}`;
    $("presentation-time").textContent = new Date(target.wall).toLocaleString(
      undefined,
      { timeZoneName: "short" },
    );
    $("playback-notice").hidden = !target.notice;
    if (target.notice) {
      $("playback-notice").replaceChildren(
        label(
          "strong",
          `${target.notice.Kind} · ${interruptionDuration(target.notice.Duration)}`,
        ),
        label("small", "4-second playback notice · no invented frames"),
      );
    }
    if (
      !explicit &&
      frame?.checkpoint &&
      (!frame.next_at?.Valid || target.wall < frame.next_at.Float64) &&
      target.wall >= Date.parse(frame.presentation_at)
    ) {
      updateEvidence(frame.checkpoint);
      return;
    }
    if (explicit) {
      frame = undefined;
      repaint();
      $("playback-status").textContent = "Loading saved presentation…";
    }
    const token = ++revision;
    controller?.abort();
    controller = new AbortController();
    busy = true;
    try {
      const next = await api(
        `/local/presentation/playback?id=${encodeURIComponent(session.metadata.id)}&at=${Math.floor(target.wall)}`,
        controller.signal,
      );
      if (token !== revision || !active) return;
      await restorePinnedClips(next.checkpoint, controller.signal);
      if (token !== revision || !active) return;
      if (explicit) {
        filters.clear();
        epochs = {};
        transform = [0, 0, 1];
        angle = 0;
      }
      for (const [id, epoch] of Object.entries(next.visibility_epochs || {})) {
        if (epochs[id] !== epoch) filters.delete(id);
      }
      epochs = next.visibility_epochs || {};
      const previous = frame;
      frame = next;
      if (!follow && (explicit || !anchor)) {
        anchor = next.checkpoint?.common;
        inspectorMap = anchor?.map_svg;
        anchorEnhanced = next.checkpoint?.enhanced;
      }
      if (follow && next.checkpoint) {
        selected = next.checkpoint.common.selected_party;
        transform = [0, 0, 1];
        angle = 0;
        layers = {};
        const panels = next.checkpoint.common.panels;
        if (
          panels &&
          (explicit ||
            JSON.stringify(panels) !==
              JSON.stringify(previous?.checkpoint?.common?.panels))
        ) {
          const main = document.querySelector("main");
          main.classList.toggle("parties-closed", !panels.parties);
          main.classList.toggle("details-closed", !panels.details);
        }
      }
      if (!next.checkpoint?.parties?.[selected]?.visible) selected = undefined;
      repaint();
    } catch (e) {
      if (e.name !== "AbortError") {
        playing = false;
        $("playback-status").textContent =
          "Playback unavailable · " + e.message;
      }
    } finally {
      if (token === revision) busy = false;
    }
  }
  async function open(metadata) {
    travelRequest++;
    if (locked()) throw Error(lockReason());
    const data = await api(
      `/local/presentation/playback?id=${encodeURIComponent(metadata.id)}`,
    );
    if (locked()) throw Error(lockReason());
    travel = undefined;
    $("travel-settings").hidden = true;
    $("follow-label").hidden = false;
    delete document.body.dataset.historyMode;
    $("historical-mode").textContent = "● VIEWING RECORDING";
    $("historical-authority").textContent = "Read-only evidence";
    $("timeline-authority").textContent = "Presentation time";
    $("playback-timeline").setAttribute(
      "aria-label",
      "Recording presentation timeline",
    );
    $("playback-seek").setAttribute("aria-label", "Presentation timeline");
    session = data;
    session.metadata = { ...data.metadata, name: metadata.name };
    if (!active) {
      savedLayout = document.querySelector("main").className;
      savedAppearance = document.documentElement.dataset.appearance;
    }
    suspended = false;
    $("historical-return").hidden = true;
    active = true;
    updateMode();
    $("snapshot-receipt").hidden = true;
    document.body.classList.remove("historical-suspended");
    document.body.classList.add("playback");
    $("playback-rail").hidden =
      $("playback-timeline").hidden =
      $("playback-status").hidden =
        false;
    $("playback-name").textContent = metadata.name;
    $("playback-start").textContent =
      `Actual Start ${new Date(data.metadata.started_at).toLocaleString(undefined, { timeZoneName: "short" })}`;
    $("playback-seek").max = data.duration;
    follow = true;
    $("follow-original").checked = true;
    $("follow-state").textContent = "ON";
    playing = false;
    frame = undefined;
    speed = 1;
    $("playback-speed").value = "1";
    await seek(0);
  }
  function exit() {
    travelRequest++;
    playing = false;
    active = false;
    updateMode();
    travel = undefined;
    travelEnhanced = undefined;
    travelPinFailed = false;
    travelBasis = undefined;
    suspended = false;
    $("historical-return").hidden = true;
    $("travel-settings").hidden = true;
    revision++;
    controller?.abort();
    document.body.classList.remove("playback", "historical-suspended");
    for (const id of [
      "playback-rail",
      "playback-timeline",
      "playback-status",
      "playback-evidence",
      "playback-notice",
      "playback-sos",
    ])
      $(id).hidden = true;
    $("tracks").removeAttribute("viewBox");
    document.querySelector("main").className = savedLayout;
    frame = undefined;
    session = undefined;
    globalThis.PlaybackEnhanced?.detach();
    // Release the Travel Back pin on exit (#96) — idempotent, best-effort;
    // startup sweeps ephemeral pins regardless.
    if (travelPinnedMap) {
      fetch("/local/enhanced-map-pin", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ map_id: travelPinnedMap, release: true }),
      }).catch(() => {});
      travelPinnedMap = undefined;
    }
    window.dispatchEvent(new Event("resize"));
    window.restoreLiveDashboard();
  }
  $("exit-playback").onclick = exit;
  $("playback-seek").oninput = () => {
    playing = false;
    seek(Number($("playback-seek").value));
  };
  $("playback-first").onclick = () => seek(0);
  $("playback-last").onclick = () => {
    playing = false;
    seek(session.duration);
  };
  $("playback-play").onclick = () => {
    if (position >= session.duration) seek(0);
    playing = !playing;
    lastTick = performance.now();
    $("playback-play").textContent = playing ? "Ⅱ" : "▷";
    $("playback-play").setAttribute("aria-label", playing ? "Pause" : "Play");
  };
  $("playback-speed").onchange = () =>
    (speed = Number($("playback-speed").value));
  $("follow-original").onchange = () => {
    follow = $("follow-original").checked;
    $("follow-state").textContent = follow ? "ON" : "OFF";
    if (!follow) {
      anchor = frame?.checkpoint?.common;
      inspectorMap = anchor?.map_svg;
      transform = [0, 0, 1];
      angle = 0;
    }
    if (follow) {
      filters.clear();
      layers = {};
      transform = [0, 0, 1];
      angle = 0;
      selected = frame?.checkpoint?.common.selected_party;
      const panels = frame?.checkpoint?.common.panels;
      if (panels) {
        const main = document.querySelector("main");
        main.classList.toggle("parties-closed", !panels.parties);
        main.classList.toggle("details-closed", !panels.details);
      }
    }
    repaint();
  };
  const factTime = (value) =>
    value && Number.isFinite(Date.parse(value))
      ? new Date(value).toLocaleString([], { day: "numeric", month: "short", hour: "2-digit", minute: "2-digit", second: "2-digit", hour12: false })
      : "—";
  const factWords = (text) => {
    const value = String(text || "").replaceAll("_", " ").trim();
    return value ? value[0].toUpperCase() + value.slice(1) : "";
  };
  function travelFacts() {
    let diagnostics = {};
    try {
      diagnostics = JSON.parse($("travel-diagnostics").textContent || "{}");
    } catch {}
    const decisions = Object.entries(diagnostics.decisions || {}).sort((a, b) => b[1] - a[1]);
    const excluded = decisions.reduce((sum, [reason, n]) => (reason === "accepted" ? sum : sum + n), 0);
    return {
      title: "Travel Back facts",
      subtitle: `${$("context-title").textContent || "Capture range"} · Read only`,
      stats: [
        ["From", factTime(travel.start)],
        ["To", factTime(travel.end)],
        ["Excluded", String(excluded)],
      ],
      sections: [
        {
          title: "History",
          rows: [
            {
              title: diagnostics.background_projection_error
                ? "Qualification error"
                : diagnostics.background_projection_pending
                  ? "Qualifying newer observations"
                  : "Qualified history up to date",
              detail: diagnostics.background_projection_error || "Snapshot is fixed until Refresh.",
              tone: diagnostics.background_projection_error ? "danger" : diagnostics.background_projection_pending ? "warn" : "",
            },
          ],
        },
        {
          title: "Quality decisions",
          rows: decisions.map(([reason, n]) => ({ title: factWords(reason), aside: String(n) })),
          empty: "No observations were excluded in this range.",
        },
      ],
      raw: { label: "Diagnostics", text: $("travel-diagnostics").textContent },
    };
  }
  function recordingFacts() {
    const meta = session.metadata,
      groups = session.groups || [];
    return {
      title: "Recording facts",
      subtitle: `${meta.name || "Saved recording"} · Read only`,
      stats: [
        ["Started", factTime(meta.started_at)],
        ["Cut off", factTime(meta.cutoff_at)],
        ["Parties", `${(meta.included || []).length} of ${meta.total_parties ?? "—"}`],
      ],
      sections: [
        {
          title: "Interruptions",
          rows: groups.map((g) => ({
            title: `${factTime(g.From)} – ${factTime(g.Until)}`,
            detail: factWords(g.Kind),
            aside: interruptionDuration(g.Duration || 0),
          })),
          empty: "Recorded without interruption.",
        },
        {
          title: "Limitations",
          rows: (meta.limitations || []).map((text) => ({ title: text })),
          empty: "None recorded.",
        },
      ],
      raw: {
        label: `Underlying facts · ${(session.facts || []).length}`,
        text: JSON.stringify(session.facts || [], null, 2),
      },
    };
  }
  $("playback-facts").onclick = () => (travel || session) && window.showFacts(travel ? travelFacts() : recordingFacts());
  function addRecordedLayer(kind) {
    const c = frame.checkpoint.common,
      source = geometry(c.map_svg),
      nodes = [...source.querySelectorAll(`[data-layer="${kind}"]`)];
    if (!nodes.length)
      throw Error(
        "This layer was not available in the recorded presentation at this time.",
      );
    const group = document.createElementNS(ns, "g"),
      [dx, dy, z] = viewportTransform(c, anchor || c);
    group.setAttribute("transform", `translate(${dx} ${dy}) scale(${z})`);
    for (const def of source.querySelectorAll("defs,clipPath"))
      group.append(def.cloneNode(true));
    for (const node of nodes) group.append(node.cloneNode(true));
    const base = geometry(inspectorMap ?? (anchor || c).map_svg);
    base.append(group);
    inspectorMap = base.innerHTML;
  }
  async function preparePinnedTerrain(kind) {
    const current = frame,
      token = revision,
      c = anchor || current.checkpoint.common,
      group = document.createElementNS(ns, "g"),
      v = c.viewport;
    if (!v) throw Error("No recorded geographic viewport is available.");
    const xy = (p) => [
      (p[0] - v.cx) * v.scale + c.width / 2,
      c.height / 2 - (p[1] - v.cy) * v.scale,
    ];
    let found = false;
    for (const hash of current.checkpoint.assets || []) {
      const response = await fetch(
        `/local/presentation/saved?id=${encodeURIComponent(session.metadata.id)}&asset=${encodeURIComponent(hash)}`,
      );
      if (!response.ok)
        throw Error(
          "Pinned map/terrain asset unavailable; no current-library substitute is used.",
        );
      const bytes = await response.arrayBuffer();
      if (bytes.byteLength > 32 * 1024 * 1024)
        throw Error(
          "Pinned terrain asset exceeds the interactive inspection memory limit.",
        );
      let data;
      try {
        data = Terrain.isGTerr(bytes)
          ? Terrain.decodeGTerr(bytes)
          : JSON.parse(new TextDecoder().decode(bytes));
      } catch {
        continue;
      }
      if (data.samples && data.bounds && data.rows && data.columns) {
        const prepared = Terrain.prepare(
          data,
          data.contour_interval_m || 10,
          [],
        );
        window.PinnedTerrainRenderer[kind](
          group,
          prepared,
          xy,
          document.documentElement.dataset.appearance === "night",
        );
        found = true;
      }
      if (token !== revision || follow || !active) return;
      await new Promise((r) => setTimeout(r, 0));
    }
    if (!found)
      throw Error(
        "No pinned terrain samples were available to Command in this frame.",
      );
    const original = geometry(inspectorMap ?? c.map_svg);
    for (const old of original.querySelectorAll(`[data-layer="${kind}"]`))
      old.remove();
    original.append(group);
    inspectorMap = original.innerHTML;
  }
  const controls = new Set([
    "open-quality",
    "open-map",
    "open-layers",
    "inspect-history",
    "focus-party",
    "fit",
    "zoom-in",
    "zoom-out",
    "open-control",
    "toggle-parties",
    "collapse-parties",
    "toggle-details",
    "close-details",
  ]);
  function fit(id) {
    const root = $("tracks"),
      g = id
        ? root.querySelector(`[data-historical-party="${CSS.escape(id)}"]`)
        : null;
    let boxes = g
      ? [g.getBBox()]
      : [...root.querySelectorAll("[data-historical-party]")].map((n) =>
          n.getBBox(),
        );
    boxes = boxes.filter((b) => b.width || b.height);
    const basis = travel
        ? frame.checkpoint.common
        : anchor || frame.checkpoint.common,
      [dx, dy, ratio] = viewportTransform(frame.checkpoint.common, basis);
    boxes = boxes.map((b) => ({
      x: b.x * ratio + dx,
      y: b.y * ratio + dy,
      width: b.width * ratio,
      height: b.height * ratio,
    }));
    if (!boxes.length) return;
    const x = Math.min(...boxes.map((b) => b.x)),
      y = Math.min(...boxes.map((b) => b.y)),
      w = Math.max(...boxes.map((b) => b.x + b.width)) - x,
      h = Math.max(...boxes.map((b) => b.y + b.height)) - y,
      c = basis;
    angle = 0;
    const z =
      Math.min(c.width / Math.max(w, 100), c.height / Math.max(h, 100)) * 0.65;
    transform = [
      c.width / 2 - (x + w / 2) * z,
      c.height / 2 - (y + h / 2) * z,
      z,
    ];
    repaint();
  }
  document.addEventListener(
    "click",
    (event) => {
      if (!active) return;
      const button = event.target.closest("button");
      if (!button || !controls.has(button.id)) return;
      event.stopImmediatePropagation();
      event.preventDefault();
      const id = button.id;
      for (
        let menu = button.closest(".menu");
        menu;
        menu = menu.parentElement?.closest(".menu")
      ) {
        if (!menu.classList.contains("header-menu-root") || innerWidth <= 1250)
          menu.open = false;
      }
      if (
        [
          "toggle-parties",
          "collapse-parties",
          "toggle-details",
          "close-details",
        ].includes(id)
      ) {
        const main = document.querySelector("main"),
          left = id.includes("parties"),
          key = left ? "parties-closed" : "details-closed";
        if (id === "close-details") main.classList.add(key);
        else main.classList.toggle(key);
        if (innerWidth <= 800 && !main.classList.contains(key))
          main.classList.add(left ? "details-closed" : "parties-closed");
        repaint();
      } else if (id === "open-quality") showQuality();
      else if (id === "inspect-history") {
        if (!selected) return;
        const device = frame?.checkpoint?.parties?.[selected]?.device;
        const name = device?.snapshot?.party?.id || "Selected party";
        if (travel)
          window.showHistorySnapshot(`${name} · Capture range`, {
            points: (travel.points || []).filter((p) => p.device_id === selected),
            decisions: travel.decisions.filter((d) => d.device_id === selected),
            original_observations: travel.originals.filter((o) => o.message.device_id === selected),
          });
        else {
          const fix = device?.location?.fix;
          window.showFacts({
            title: "History",
            subtitle: `${name} · At this moment · Read only`,
            stats: [
              ["Contact", factWords(device?.contact_condition) || "—"],
              ["GNSS", factWords(device?.gnss_condition) || "—"],
              ["Distance", Number.isFinite(device?.total_m) ? distance(device.total_m) : "—"],
            ],
            sections: [
              {
                title: "Last position",
                rows: fix
                  ? [{ title: `${fix.latitude.toFixed(5)}, ${fix.longitude.toFixed(5)}`, detail: [fix.horizontal_accuracy_m != null ? `±${fix.horizontal_accuracy_m} m` : "", factTime(fix.observed_at)].filter(Boolean).join(" · ") }]
                  : [],
                empty: "No qualified position at this moment.",
              },
            ],
            raw: { label: "Party snapshot", text: JSON.stringify(frame?.checkpoint?.parties?.[selected] || {}, null, 2) },
          });
        }
      }
      else if (id === "open-control")
        inspection(
          "Historical · READ ONLY",
          "Exit playback to operate live phone controls.",
        );
      else if (id === "open-map" || id === "open-layers") {
        const content = label(
          "div",
          "Pinned original map/terrain geometry. No downloads or live map changes.",
        );
        for (const name of [
          "offline-map",
          "hillshade",
          "contours",
          "coverage",
        ]) {
          const row = label("label", name),
            check = document.createElement("input");
          check.type = "checkbox";
          check.checked =
            layers[name] ??
            !!geometry(
              inspectorMap ?? frame.checkpoint.common.map_svg,
            ).querySelector(`[data-layer="${name}"]`);
          check.disabled = follow;
          check.onchange = async () => {
            layers[name] = check.checked;
            if (
              check.checked &&
              ["offline-map", "hillshade", "contours", "coverage"].includes(
                name,
              ) &&
              !geometry(
                inspectorMap ?? frame.checkpoint.common.map_svg,
              ).querySelector(`[data-layer="${name}"]`)
            ) {
              check.disabled = true;
              try {
                if (["offline-map", "coverage"].includes(name))
                  addRecordedLayer(name);
                else await preparePinnedTerrain(name);
              } catch (e) {
                layers[name] = false;
                check.checked = false;
                inspection("Historical map limitation", e.message);
              } finally {
                check.disabled = follow;
              }
            }
            repaint();
          };
          row.append(check);
          content.append(row);
        }
        const rotation = label("label", "Rotation");
        const slider = document.createElement("input");
        slider.type = "range";
        slider.min = "0";
        slider.max = "360";
        slider.value = angle;
        slider.disabled = follow;
        slider.oninput = () => {
          angle = Number(slider.value);
          repaint();
        };
        rotation.append(slider);
        content.append(rotation);
        inspection("Historical layers · READ ONLY", content);
      } else if (!follow) {
        if (id === "fit") fit();
        else if (id === "focus-party") fit(selected);
        else {
          transform[2] *= id === "zoom-in" ? 1.25 : 0.8;
          repaint();
        }
      }
    },
    true,
  );
  let drag;
  const root = $("tracks");
  root.addEventListener(
    "pointerdown",
    (e) => {
      if (!active) return;
      e.stopImmediatePropagation();
      if (!follow) {
        drag = [e.clientX, e.clientY, ...transform];
        root.setPointerCapture(e.pointerId);
      }
    },
    true,
  );
  root.addEventListener(
    "pointermove",
    (e) => {
      if (!active) return;
      e.stopImmediatePropagation();
      if (drag && !follow) {
        const scale =
          (frame?.checkpoint?.common.width || root.clientWidth) /
          root.clientWidth;
        transform = [
          drag[2] + (e.clientX - drag[0]) * scale,
          drag[3] + (e.clientY - drag[1]) * scale,
          drag[4],
        ];
        repaint();
      }
    },
    true,
  );
  root.addEventListener(
    "pointerup",
    (e) => {
      if (active) {
        e.stopImmediatePropagation();
        drag = undefined;
      }
    },
    true,
  );
  root.addEventListener(
    "wheel",
    (e) => {
      if (!active) return;
      e.stopImmediatePropagation();
      e.preventDefault();
      if (!follow) {
        transform[2] *= e.deltaY < 0 ? 1.1 : 1 / 1.1;
        repaint();
      }
    },
    { capture: true, passive: false },
  );
  root.addEventListener(
    "keydown",
    (e) => {
      if (!active) return;
      e.stopImmediatePropagation();
      if (!follow) {
        if (e.key === "ArrowLeft") transform[0] += 30;
        if (e.key === "ArrowRight") transform[0] -= 30;
        if (e.key === "ArrowUp") transform[1] += 30;
        if (e.key === "ArrowDown") transform[1] -= 30;
        if (e.key === "+") transform[2] *= 1.1;
        if (e.key === "-") transform[2] /= 1.1;
        repaint();
      }
    },
    true,
  );
  window.addEventListener("resize", () => {
    if (active) repaint();
  });
  function tick(now) {
    if (active) {
      const icon = playing ? "Ⅱ" : "▷";
      if ($("playback-play").textContent !== icon)
        $("playback-play").textContent = icon;
      $("playback-play").setAttribute("aria-label", playing ? "Pause" : "Play");
    }

    if (playing && active && !busy) {
      const delta = Math.min((now - lastTick) / 1000, 0.25) * speed;
      seek(position + delta, false);
      if (position >= session.duration) playing = false;
    }
    lastTick = now;
    requestAnimationFrame(tick);
  }
  requestAnimationFrame(tick);
  function travelFrame(wall) {
    const parties = {},
      points = travel.points.filter(
        (p) => Date.parse(p.fix.observed_at) <= wall,
      );
    const project = (f) => GeoMap.project(f.longitude, f.latitude);
    const all = travel.points.map((p) => project(p.fix));
    const bounds = all.reduce(
      (b, p) => [
        Math.min(b[0], p[0]),
        Math.max(b[1], p[0]),
        Math.min(b[2], p[1]),
        Math.max(b[3], p[1]),
      ],
      [Infinity, -Infinity, Infinity, -Infinity],
    );
    const xs = [bounds[0], bounds[1]],
      ys = [bounds[2], bounds[3]];
    let cx = all.length ? (Math.min(...xs) + Math.max(...xs)) / 2 : 0;
    let cy = all.length ? (Math.min(...ys) + Math.max(...ys)) / 2 : 0;
    let scale = all.length
      ? Math.min(
          1000 / Math.max(100, Math.max(...xs) - Math.min(...xs)),
          550 / Math.max(100, Math.max(...ys) - Math.min(...ys)),
        )
      : 1;
    const width = travelMap?.width || 1200,
      height = travelMap?.height || 700;
    if (travelMap?.viewport && (travelMap.map_svg || travelEnhanced))
      ({ cx, cy, scale } = travelMap.viewport);
    else if (travelBasis) ({ cx, cy, scale } = travelBasis);
    else travelBasis = { cx, cy, scale };
    const xy = (f) => {
      const p = project(f);
      return [
        (p[0] - cx) * scale + width / 2,
        height / 2 - (p[1] - cy) * scale,
      ];
    };
    for (const o of travel.originals) {
      const m = o.message;
      if (!parties[m.device_id])
        parties[m.device_id] = {
          visible: true,
          identity: m.party,
          device: {
            ...travel.styles?.[m.device_id],
            snapshot: { party: m.party },
          },
          svg: "",
        };
    }
    const segments = new Map();
    for (const p of points) {
      const party = parties[p.device_id];
      if (!party) continue;
      const key = p.device_id + "/" + p.segment_id,
        list = segments.get(key) || [];
      list.push(xy(p.fix));
      segments.set(key, list);
      party.device.location = { fix: p.fix };
      party.device.total_m = p.cumulative_m;
    }
    for (const [key, list] of segments) {
      const id = key.split("/")[0],
        party = parties[id];
      const color = /^#[0-9a-f]{6}$/i.test(party.device.track_color || "")
        ? party.device.track_color
        : "#245fa5";
      const dash = /^[0-9 .]*$/.test(party.device.track_dash || "")
        ? party.device.track_dash || ""
        : "";
      party.svg += `<polyline fill="none" stroke="${color}" stroke-dasharray="${dash}" stroke-width="2" points="${list.map((p) => p.join(",")).join(" ")}"/>`;
      const p = list.at(-1);
      party.svg += `<circle cx="${p[0]}" cy="${p[1]}" r="4" fill="${color}"/>`;
    }
    if ($("travel-raw").checked)
      for (const o of travel.originals) {
        const m = o.message,
          party = parties[m.device_id];
        if (!party || Date.parse(m.fix.observed_at) > wall) continue;
        const p = xy(m.fix);
        party.svg += `<circle cx="${p[0]}" cy="${p[1]}" r="3" fill="none" stroke="#999"/>`;
      }
    return {
      presentation_at: new Date(wall).toISOString(),
      checkpoint: {
        common: {
          width,
          height,
          map_svg: travelMap?.map_svg || "",
          policy: travel.policy,
          viewport: { cx, cy, scale },
        },
        parties,
      },
    };
  }
  async function refreshTravel() {
    const request = ++travelRequest;
    if (locked()) throw Error(lockReason());
    const start = new Date($("travel-start").value).toISOString(),
      end = new Date($("travel-end").value).toISOString();
    const next = await api(
      `/local/travel-back?start=${encodeURIComponent(start)}&end=${encodeURIComponent(end)}`,
    );
    if (locked()) throw Error(lockReason());
    if (request !== travelRequest) return;
    revision++;
    controller?.abort();
    busy = false;
    const oldWall = travel ? locationAt(position).wall : Date.parse(start);
    if (!active) {
      const appliedState = window.recordingAppliedState?.();
      travelMap = appliedState?.common;
      travelEnhanced = appliedState?.enhanced;
      travelBasis = undefined;
    }
    travel = next;
    // Pin the applicable enhanced revision for the session duration (#96):
    // backend-enforced, atomic against deletion, released on exit. Acquisition
    // is confirmed before the reconstruction is used — an unpinned revision
    // could be deleted mid-session — and failure degrades honestly to the
    // overlay evidence with disclosure.
    const enh = travelEnhanced;
    if (enh?.map_id) {
      let acquired = false;
      try {
        const r = await fetch("/local/enhanced-map-pin", {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({ map_id: enh.map_id }),
        });
        acquired = r.ok;
      } catch {}
      if (request !== travelRequest) {
        // Superseded by exit or re-entry while the pin call was in flight:
        // release immediately so the race never leaks a reference.
        if (acquired)
          fetch("/local/enhanced-map-pin", {
            method: "POST",
            headers: { "Content-Type": "application/json" },
            body: JSON.stringify({ map_id: enh.map_id, release: true }),
          }).catch(() => {});
        return;
      }
      if (acquired) {
        travelPinnedMap = enh.map_id;
        travelPinFailed = false;
      } else {
        travelEnhanced = undefined;
        travelPinFailed = true;
      }
    }
    travel.styles = next.styles;
    travel.contacts = next.contacts;
    travel.receivedCount = next.retained_observation_count;
    session = {
      duration: (Date.parse(end) - Date.parse(start)) / 1000,
      groups: [],
      metadata: {
        started_at: start,
        cutoff_at: end,
        included: [...new Set(next.originals.map((o) => o.message.device_id))],
        total_parties: new Set(next.originals.map((o) => o.message.device_id))
          .size,
      },
    };
    if (!active) {
      savedLayout = document.querySelector("main").className;
      savedAppearance = document.documentElement.dataset.appearance;
    }
    suspended = false;
    $("historical-return").hidden = true;
    active = true;
    updateMode();
    follow = false;
    playing = false;
    document.body.classList.remove("historical-suspended");
    document.body.classList.add("playback");
    for (const id of [
      "playback-rail",
      "playback-timeline",
      "playback-status",
      "travel-settings",
    ])
      $(id).hidden = false;
    $("follow-label").hidden = true;
    document.body.dataset.historyMode = "travel";
    $("historical-mode").textContent = "● TRAVEL BACK";
    $("historical-authority").textContent = "Read-only reconstruction";
    $("timeline-authority").textContent = "Original GNSS capture time";
    $("playback-timeline").setAttribute(
      "aria-label",
      "Travel Back capture timeline",
    );
    $("playback-seek").setAttribute(
      "aria-label",
      "Original GNSS capture timeline",
    );
    $("playback-name").textContent = "Retained history";
    $("playback-start").textContent = "Capture range";
    $("travel-diagnostics").textContent = JSON.stringify(
      {
        policy: next.policy,
        background_projection_pending: next.projection_pending,
        background_projection_error: next.projection_error,
        decisions: next.decisions.reduce((counts, d) => {
          counts[d.reason] = (counts[d.reason] || 0) + 1;
          return counts;
        }, {}),
      },
      null,
      2,
    );
    $("travel-pending").textContent =
      "Snapshot established · Refresh View to include later stored data";
    $("playback-seek").max = session.duration;
    await seek((oldWall - Date.parse(start)) / 1000);
  }
  // Capture range dialog (V5.14): date popover plus 24-hour time per bound. The
  // hidden #travel-start/#travel-end hold the applied local range.
  const pad2 = (n) => String(n).padStart(2, "0");
  const localStamp = (d) =>
    `${d.getFullYear()}-${pad2(d.getMonth() + 1)}-${pad2(d.getDate())}T${pad2(d.getHours())}:${pad2(d.getMinutes())}:00`;
  const months = ["January", "February", "March", "April", "May", "June", "July", "August", "September", "October", "November", "December"];
  const formatDay = (iso) => {
    const [y, m, d] = iso.split("-").map(Number);
    return `${d} ${months[m - 1].slice(0, 3)} ${y}`;
  };
  const travelRangeFields = ["travel-start", "travel-end", "travel-offline", "travel-raw"];
  let travelRangeSaved = null, picker = null;
  function closeCalendar() {
    $("travel-calendar").hidden = true;
    if (picker) picker.open = null;
    for (const w of ["from", "to"]) $(`travel-${w}-date`).setAttribute("aria-expanded", "false");
  }
  function renderCalendar(which) {
    const [y, m] = picker[which + "Month"].split("-").map(Number);
    const offset = (new Date(y, m - 1, 1).getDay() + 6) % 7;
    const cells = Math.ceil((offset + new Date(y, m, 0).getDate()) / 7) * 7;
    const today = localStamp(new Date()).slice(0, 10);
    const days = [];
    for (let i = 0; i < cells; i++) {
      const d = new Date(y, m - 1, i - offset + 1), iso = localStamp(d).slice(0, 10);
      const cls = ["calendar-day", iso.slice(0, 7) !== picker[which + "Month"] && "other-month", iso === picker[which] && "selected", iso === today && "today"].filter(Boolean).join(" ");
      days.push(`<button type="button" class="${cls}" data-date="${iso}" aria-pressed="${iso === picker[which]}" aria-label="${formatDay(iso)}">${d.getDate()}</button>`);
    }
    $("travel-calendar").innerHTML =
      `<div class="calendar-toolbar"><span class="calendar-month">${months[m - 1]} ${y}</span><div class="calendar-nav"><button type="button" class="calendar-arrow" data-shift="-1" aria-label="Previous month">‹</button><button type="button" class="calendar-arrow" data-shift="1" aria-label="Next month">›</button></div></div>` +
      `<div class="calendar-weekdays" aria-hidden="true">${["M", "T", "W", "T", "F", "S", "S"].map((x) => `<span>${x}</span>`).join("")}</div>` +
      `<div class="calendar-days">${days.join("")}</div>` +
      `<div class="calendar-bottom"><span class="calendar-guidance">${which === "from" ? "Start" : "End"} date</span><button type="button" data-date="${today}">Today</button></div>`;
  }
  function positionCalendar(which) {
    const pop = $("travel-calendar"), box = $("travel-range").getBoundingClientRect();
    const anchor = $(`travel-${which}-date`).getBoundingClientRect();
    const width = Math.min(300, box.width - 20);
    pop.style.width = width + "px";
    const h = pop.offsetHeight;
    let top = anchor.bottom + 8 - box.top;
    if (anchor.bottom + 8 + h > innerHeight - 10) top = Math.max(10 - box.top, anchor.top - 8 - h - box.top);
    pop.style.left = Math.min(Math.max(anchor.left, box.left + 10), box.right - 10 - width) - box.left + "px";
    pop.style.top = top + "px";
  }
  function toggleCalendar(which) {
    const next = picker.open === which ? null : which;
    closeCalendar();
    if (!next) return;
    picker.open = next;
    $("travel-calendar").hidden = false;
    $(`travel-${next}-date`).setAttribute("aria-expanded", "true");
    renderCalendar(next);
    positionCalendar(next);
    $("travel-calendar").querySelector(".calendar-day.selected")?.focus();
  }
  for (const w of ["from", "to"]) $(`travel-${w}-date`).onclick = () => toggleCalendar(w);
  $("travel-calendar").onclick = (event) => {
    // Re-rendering detaches the clicked button, so keep the outside-click check away.
    event.stopPropagation();
    const button = event.target.closest("button"), which = picker?.open;
    if (!button || !which) return;
    if (button.dataset.shift) {
      const [y, m] = picker[which + "Month"].split("-").map(Number);
      picker[which + "Month"] = localStamp(new Date(y, m - 1 + Number(button.dataset.shift), 1)).slice(0, 7);
      renderCalendar(which);
      positionCalendar(which);
      return;
    }
    picker[which] = button.dataset.date;
    picker[which + "Month"] = button.dataset.date.slice(0, 7);
    $(`travel-${which}-date-text`).textContent = formatDay(button.dataset.date);
    $("travel-range-error").textContent = "";
    closeCalendar();
    $(`travel-${which}-date`).focus();
  };
  $("travel-range").addEventListener("click", (event) => {
    if (picker?.open && !event.target.closest("#travel-calendar, .capture-date-button")) closeCalendar();
  });
  $("travel-range").addEventListener("cancel", (event) => {
    if (!picker?.open) return;
    event.preventDefault();
    const which = picker.open;
    closeCalendar();
    $(`travel-${which}-date`).focus();
  });
  function openTravelRange() {
    $("travel-range-error").textContent = "";
    travelRangeSaved = travelRangeFields.map((id) => [id, $(id).value, $(id).checked]);
    picker = { open: null };
    for (const [w, id] of [["from", "travel-start"], ["to", "travel-end"]]) {
      const value = $(id).value;
      picker[w] = value.slice(0, 10);
      picker[w + "Month"] = value.slice(0, 7);
      $(`travel-${w}-date-text`).textContent = formatDay(picker[w]);
      $(`travel-${w}-time`).value = value.slice(11, 16);
    }
    closeCalendar();
    $("travel-range").showModal();
  }
  // Entering Travel Back asks for the capture range first, as in the design;
  // Cancel leaves the current mode untouched.
  $("open-travel").onclick = () => {
    if (locked()) return;
    if (!$("travel-start").value) {
      const end = new Date();
      end.setSeconds(0, 0);
      end.setMinutes(end.getMinutes() + 1);
      $("travel-end").value = localStamp(end);
      $("travel-start").value = localStamp(new Date(end - 3600000));
    }
    openTravelRange();
  };
  $("travel-refresh").onclick = () =>
    refreshTravel().catch((e) => alert(e.message));
  $("travel-range-open").onclick = openTravelRange;
  // Range and filter edits apply only through Apply range; Cancel restores them.
  $("travel-range").addEventListener("close", () => {
    closeCalendar();
    for (const [id, value, checked] of travelRangeSaved || []) {
      $(id).value = value;
      $(id).checked = checked;
    }
    travelRangeSaved = null;
  });
  $("travel-range-form").onsubmit = async (event) => {
    event.preventDefault();
    const time = /^(?:[01]\d|2[0-3]):[0-5]\d$/;
    const from = $("travel-from-time").value.trim(), to = $("travel-to-time").value.trim();
    if (!time.test(from) || !time.test(to)) {
      $("travel-range-error").textContent = "Use a valid 24-hour time in HH:MM format (for example, 11:21).";
      return;
    }
    const start = `${picker.from}T${from}:00`, end = `${picker.to}T${to}:00`;
    if (start >= end) {
      $("travel-range-error").textContent = "The end must be later than the start.";
      return;
    }
    $("travel-start").value = start;
    $("travel-end").value = end;
    try {
      await refreshTravel();
      travelRangeSaved = null;
      $("travel-range").close();
    } catch (e) {
      $("travel-range-error").textContent = e.message;
    }
  };
  function updateMode() {
    if (travel) {
      const count = Object.values(
        window.recordingLiveState?.()?.devices || {},
      ).reduce((n, d) => n + (d.durably_received_observations || 0), 0);
      if (count > travel.receivedCount)
        $("travel-pending").textContent =
          "New stored observations available · Refresh View";
    }
    const lock = locked();
    const identity = window.recordingLiveState?.()?.recording?.recording_id;
    if (identity && identity !== recordingIdentity) {
      recordingIdentity = identity;
      recordingContext = true;
    }
    $("operational-mode").textContent = active
      ? travel
        ? "TRAVEL BACK"
        : "VIEWING RECORDING"
      : (recordingInProgress() && recordingContext) || recordIntent
        ? "RECORDING LIVE"
        : "LIVE";
    const current = $("operational-mode").textContent;
    for (const [id, mode] of [
      ["mode-live", "LIVE"],
      ["mode-recording", "RECORDING LIVE"],
      ["mode-library", "VIEWING RECORDING"],
      ["mode-travel", "TRAVEL BACK"],
    ])
      $(id).setAttribute("aria-pressed", String(mode === current));
    for (const id of [
      "open-travel",
      "open-library",
      "mode-library",
      "mode-travel",
      "historical-return",
    ]) {
      $(id).disabled = !!lock;
      $(id).title = lock ? lockReason() : "";
    }
  }
  setInterval(updateMode, 500);
  $("mode-live").onclick = () => {
    recordingContext = false;
    recordIntent = false;
    updateMode();
    if (active) exit();
    else window.restoreLiveDashboard();
  };
  $("mode-recording").onclick = () => {
    recordingContext = true;
    recordIntent = true;
    updateMode();
    if (active) exit();
    else window.restoreLiveDashboard();
    if (!locked()) $("start").click();
  };
  $("mode-library").onclick = () => {
    if (locked()) return;
    recordIntent = false;
    $("open-library").click();
  };
  $("mode-travel").onclick = () => {
    if (locked()) return;
    recordIntent = false;
    $("open-travel").click();
  };
  $("historical-return").onclick = () => {
    if (!suspended || locked()) return;
    suspended = false;
    document.body.classList.remove("historical-suspended");
    active = true;
    updateMode();
    document.body.classList.remove("historical-suspended");
    document.body.classList.add("playback");
    document.querySelector("main").className = suspendedLayout;
    if (suspendedInspection) $("historical-inspection").showModal();
    for (const id of ["playback-rail", "playback-timeline", "playback-status"])
      $(id).hidden = false;
    $("travel-settings").hidden = !travel;
    $("historical-return").hidden = true;
    repaint();
  };
  window.HistoricalPlayback = {
    suspend() {
      if (!active) return;
      suspendedLayout = document.querySelector("main").className;
      suspendedInspection = $("historical-inspection").open;
      $("historical-inspection").close();
      playing = false;
      revision++;
      controller?.abort();
      busy = false;
      suspended = true;
      document.body.classList.add("historical-suspended");
      active = false;
      updateMode();
      document.body.classList.remove("playback");
      for (const id of [
        "playback-rail",
        "playback-timeline",
        "playback-status",
        "playback-evidence",
        "playback-sos",
        "playback-notice",
        "travel-settings",
      ])
        $(id).hidden = true;
      $("historical-return").hidden = false;
      $("historical-return").textContent = travel
        ? "Go Back to Travel Back"
        : "Go Back to Recording";
      window.restoreLiveDashboard();
    },
    get active() {
      return active;
    },
    open,
    repaint,
    seek,
    exit,
    get id() {
      return session?.metadata.id;
    },
    get position() {
      return position;
    },
  };
  updateMode();
})();
