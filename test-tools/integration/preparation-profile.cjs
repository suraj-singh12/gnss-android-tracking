/* Opt-in native preparation replay for the existing 20+1 HTTP/browser benchmark. */
"use strict";
const assert = require("node:assert/strict");
const fs = require("node:fs");
const os = require("node:os");
const path = require("node:path");
const { spawn, execFileSync } = require("node:child_process");
const { json } = require("./map-acquisition-support.cjs");

async function fixture(mode, work, wait, environment) {
  assert(["idle", "active"].includes(mode));
  assert.equal(process.platform, "linux", "This profile uses Linux procfs accounting");
  const pack = path.resolve(process.env.GNSS_ISSUE113_PACK);
  const config = path.join(work, "provider.json");
  fs.cpSync(pack, path.join(work, "packs", path.basename(pack)), { recursive: true, verbatimSymlinks: true });
  const command = spawn(process.env.GNSS_SYNC_REFERENCE_BINARY, ["-test.run=^TestPreparationProfileServer$", "-test.v", "-test.timeout=20m"], {
    cwd: path.join(__dirname, "../../command/internal/core"),
    env: { ...environment, GNSS_PREPARATION_PROFILE_CONFIG: config },
    stdio: ["ignore", fs.openSync(path.join(work, "command.log"), "w"), "inherit"],
  });
  try {
    await wait(() => fs.existsSync(config) || command.exitCode !== null, 90000);
    assert.equal(command.exitCode, null, "The replay server failed to start");
    const inputs = JSON.parse(fs.readFileSync(config));
    return { command, ...inputs, profile: { mode, inputs, database: path.join(work, "command.sqlite"), stages: {}, samples: 0,
      host: { release: os.release(), arch: os.arch(), cpus: os.availableParallelism(), total_ram_bytes: os.totalmem(),
        cgroup_memory_max: fs.readFileSync("/sys/fs/cgroup/memory.max", "utf8").trim(), cgroup_cpu_max: fs.readFileSync("/sys/fs/cgroup/cpu.max", "utf8").trim() } } };
  } catch (error) { command.kill("SIGINT"); throw error; }
}

const request = { lat: 39.745, lon: -75.548, radius_m: 10000 };
async function prepare(local, profile, kind, wait) {
  const estimateStart = performance.now();
  const estimate = await json(local, "map-prepare-estimate", request);
  const started = performance.now();
  const detail = profile[kind] = { estimate_ms: started-estimateStart, estimate };
  const job = await json(local, "map-prepare", { ...request, approved_bytes: 1000000000 });
  const changes = [];
  await wait(async () => {
    const { state } = await json(local, "map-prepare-status");
    if (state.id !== job.job) return false;
    if (changes.at(-1)?.detail !== state.detail || changes.at(-1)?.stage !== state.stage)
      changes.push({ ms: performance.now()-started, detail: state.detail, stage: state.stage });
    detail.stage = state.stage;
    detail.status = state;
    assert(!["failed", "cancelled"].includes(state.stage), JSON.stringify(state));
    return state.stage === "complete";
  }, 180000, 50);
  Object.assign(detail, { preparation_ms: performance.now()-started, changes });
  detail.content = JSON.parse(execFileSync("python3", ["-c", `
import hashlib, json, sqlite3, struct, sys
c = sqlite3.connect('file:'+sys.argv[1]+'?mode=ro', uri=True)
mid = sys.argv[2]
doc = json.loads(c.execute('SELECT data FROM offline_maps WHERE id=?',(mid,)).fetchone()[0])
gterr = c.execute('SELECT data FROM offline_terrain WHERE map_id=?',(mid,)).fetchone()[0]
start = 12 + struct.unpack('>I',gterr[8:12])[0]
print(json.dumps({'map_rows': c.execute("SELECT count(*) FROM offline_maps WHERE id LIKE 'prepared-%'").fetchone()[0],
  'staging_rows': c.execute("SELECT count(*) FROM offline_maps WHERE id LIKE 'prep-%'").fetchone()[0],
  'map_tile_bytes': c.execute('SELECT sum(length(data)) FROM offline_map_tiles').fetchone()[0],
  'products': doc['products'], 'gterr_samples_sha256': hashlib.sha256(gterr[start:]).hexdigest()}))`, profile.database, detail.status.map_id], { encoding: "utf8" }));
}

function alloc(root) {
  let bytes = 0;
  for (const entry of fs.readdirSync(root, { withFileTypes: true, recursive: true })) {
    if (!entry.isFile()) continue;
    try { bytes += fs.statSync(path.join(entry.parentPath || entry.path, entry.name)).blocks * 512; } catch { /* transient file */ }
  }
  return bytes;
}

function measure(pid, database, profile) {
  // Some procfs mounts omit task/<tid>/children. Enumerate PPids instead.
  const processes = new Map();
  for (const name of fs.readdirSync("/proc")) {
    if (!/^\d+$/.test(name)) continue;
    try {
      const stat = fs.readFileSync(`/proc/${name}/stat`, "utf8");
      const fields = stat.slice(stat.lastIndexOf(") ")+2).split(" ");
      const parent = Number(fields[1]);
      const list = processes.get(parent) || [];
      list.push({ pid: Number(name), cpu_ticks: Number(fields[11])+Number(fields[12])+Number(fields[13])+Number(fields[14]) });
      processes.set(parent, list);
    } catch { /* process exited */ }
  }
  const pending = [pid], seen = new Set();
  let rss = 0, childrenRSS = 0, children = 0, threads = 0;
  while (pending.length) {
    const next = pending.pop();
    if (seen.has(next)) continue;
    seen.add(next);
    const root = `/proc/${next}`;
    try {
      const status = fs.readFileSync(root+"/status", "utf8");
      const mem = Number(status.match(/^VmRSS:\s+(\d+)/m)?.[1] || 0) * 1024;
      rss += mem;
      threads += Number(status.match(/^Threads:\s+(\d+)/m)?.[1] || 0);
      if (next !== pid) { childrenRSS += mem; children++; }
      for (const child of processes.get(next) || []) pending.push(child.pid);
    } catch { /* process exited */ }
  }
  profile.samples++;
  const content = fs.readFileSync("/proc/meminfo", "utf8");
  const available = Number(content.match(/^MemAvailable:\s+(\d+)/m)?.[1] || 0) * 1024;
  profile.host_mem_available_min_bytes = Math.min(profile.host_mem_available_min_bytes || available, available);
  profile.peak_tree_rss_bytes = Math.max(profile.peak_tree_rss_bytes || 0, rss);
  profile.peak_children_rss_bytes = Math.max(profile.peak_children_rss_bytes || 0, childrenRSS);
  profile.peak_children = Math.max(profile.peak_children || 0, children);
  profile.peak_threads = Math.max(profile.peak_threads || 0, threads);
  const processRecord = [...processes.values()].flat().find(entry => entry.pid === pid);
  if (processRecord) profile.command_tree_cpu_ticks = processRecord.cpu_ticks;
  try { profile.peak_work_bytes = Math.max(profile.peak_work_bytes || 0, alloc(database+".prep-work")); } catch { /* work not started */ }
  const stage = profile.warm?.stage || "idle";
  const slot = profile.stages[stage] ||= { samples: 0, peak_tree_rss_bytes: 0 };
  slot.samples++;
  slot.peak_tree_rss_bytes = Math.max(slot.peak_tree_rss_bytes, rss);
}

module.exports = { fixture, prepare, measure };
