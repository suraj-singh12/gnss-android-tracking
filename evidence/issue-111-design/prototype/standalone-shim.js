// Standalone prototype shim (#111): the app scripts are not present, so tab
// switching and a state picker are emulated here. SIMULATION ONLY.
(() => {
  const dialog = document.querySelector("#map-settings");
  if (dialog.open) dialog.close();
  dialog.showModal();
  dialog.addEventListener("cancel", (e) => e.preventDefault());
  const tabs = [...dialog.querySelectorAll(".map-task-tabs [role=tab]")];
  for (const t of tabs)
    t.addEventListener("click", () => {
      const id = t.id.replace(/^tab-/, "");
      for (const o of tabs) {
        const on = o === t;
        o.setAttribute("aria-selected", String(on));
        const panel = document.getElementById(o.id.replace(/^tab-/, "") + "-panel");
        if (panel) panel.hidden = !on;
        const det = document.getElementById(o.id.replace(/^tab-/, ""));
        if (det) det.open = on;
      }
      dialog.dataset.mapTab = id;
    });
  const labels = { search: "1 Search results", preview: "2 Preview", estimate: "3 Size & approval", offline: "2b Preview offline", over: "3b Over 1 GB limit", progress: "4 Downloading", exceeded: "4b Above estimate", processing: "4c Processing", failed: "5 Failed · Retry", done: "6 Finished · My Maps" };
  const bar = document.createElement("nav");
  bar.style.cssText = "position:fixed;left:8px;top:64px;z-index:2147483647;display:grid;gap:4px;padding:8px;background:#fff7d6;border:1px solid #e2c766;border-radius:10px;font:12px system-ui;max-width:170px";
  bar.innerHTML = "<b style='color:#6b5000'>Proposal states (simulation)</b>";
  for (const n of P111.names) {
    const b = document.createElement("button");
    b.textContent = labels[n] || n;
    b.style.cssText = "text-align:left;padding:4px 8px;border-radius:6px;border:1px solid #d9c27a;background:#fff;cursor:pointer;min-height:0;height:auto;font-size:12px";
    b.onclick = () => P111.show(n);
    bar.append(b);
  }
  dialog.append(bar);
  // the download button sim: Download map → progress → (Retry from failed) etc.
  document.querySelector("#download-map").addEventListener("click", () => {
    const t = document.querySelector("#download-map").textContent;
    if (/^Download map ·/.test(t)) P111.show("progress");
    else if (t === "Retry") P111.show("progress");
    else if (t === "Stop download") P111.show("preview");
  });
  P111.show("preview");
})();
