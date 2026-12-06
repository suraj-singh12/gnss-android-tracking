/* Native Command smoke acceptance for issue #99: real process, SQLite restart,
 * official managed preparation-pack acquisition and native pack executables.
 * This is CI-runner native execution, not consumer-hardware or physical-field evidence. */
"use strict";
const assert=require("node:assert/strict"),fs=require("node:fs"),os=require("node:os"),path=require("node:path"),net=require("node:net");
const {spawn,spawnSync}=require("node:child_process"),{once}=require("node:events");
const fixture=JSON.parse(fs.readFileSync(path.join(__dirname,"../../protocol/fixtures/history-batch-v1/request.json"))).messages[0];
const binary=process.env.GNSS_COMMAND_BINARY;assert(binary&&fs.existsSync(binary),"GNSS_COMMAND_BINARY missing");
const work=process.env.GNSS_NATIVE_WORK||fs.mkdtempSync(path.join(os.tmpdir(),"gnss-native-acceptance-"));fs.mkdirSync(work,{recursive:true});
const database=path.join(work,"command.sqlite");
const progress=m=>console.log(`[native-smoke] ${m}`);
const report={source_revision:process.env.SOURCE_REVISION||"working-tree",platform:process.platform,arch:process.arch,ci_runner_native_execution:true,consumer_hardware:false,physical_network:false};
let command,reportWritten=false;
process.on("exit",()=>{if(!reportWritten){try{fs.mkdirSync(work,{recursive:true});fs.writeFileSync(path.join(work,"native-command-smoke.json"),JSON.stringify(report,null,2))}catch{}}});
function writeReport(){fs.writeFileSync(path.join(work,"native-command-smoke.json"),JSON.stringify(report,null,2));reportWritten=true}
async function port(){const s=net.createServer();s.listen(0,"127.0.0.1");await once(s,"listening");const p=s.address().port;await new Promise(r=>s.close(r));return p}
async function wait(check,timeout=60000,interval=250){const end=Date.now()+timeout;while(Date.now()<end){if(await check())return;await new Promise(r=>setTimeout(r,interval))}throw Error("timed out")}
async function start(phone,local,flags=[]){command=spawn(binary,["-db",database,"-ingest-listen",phone.slice(7),"-dashboard-listen",local.slice(7),...flags],{stdio:["ignore","ignore",fs.openSync(path.join(work,"command.log"),"a")]});command.exitPromise=once(command,"exit");await wait(async()=>{try{return(await fetch(local+"/local/state")).ok}catch{return false}})}
async function stop(){if(command&&command.exitCode===null){if(process.platform==="win32")spawnSync("taskkill",["/pid",String(command.pid),"/t","/f"],{stdio:"ignore"});else command.kill("SIGINT");const result=await Promise.race([command.exitPromise.then(()=>"exit"),new Promise(r=>setTimeout(()=>r("timeout"),10000))]);if(result!=="exit")throw Error("Command did not stop within the native smoke timeout")}command=null}
(async()=>{
 assert(!fs.existsSync(database),"use a fresh native acceptance directory");
 const phone=`http://127.0.0.1:${await port()}`,local=`http://127.0.0.1:${await port()}`;
 report.db_path=database;progress("starting command");await start(phone,local);progress("command started");
 const m=structuredClone(fixture);m.device_id="99999999-9999-4999-8999-999999999999";m.party.id="NativeSmoke";m.message_id="99999999-0000-4000-8000-000000000001";m.sequence=1;m.observation.observation_id=m.message_id;m.observation.tracking_session_id="99999999-aaaa-4aaa-8aaa-aaaaaaaaaaaa";
 const body=JSON.stringify(m),began=performance.now(),ingest=await fetch(phone+"/api/v1/messages",{method:"POST",headers:{"Content-Type":"application/json"},body});
 const ackText=await ingest.text();assert.equal(ingest.status,200,ackText);const ack=JSON.parse(ackText);assert.equal(ack.message_id,m.message_id);report.initial_live_ack_ms=performance.now()-began;progress("ingest acked");
 progress("stopping for restart");await stop();progress("restarting");await start(phone,local);
 await wait(async()=>{const state=await(await fetch(local+"/local/state")).json();return Object.values(state.devices||{}).some(d=>d.device_id===m.device_id||d.snapshot?.party?.id==="NativeSmoke")},15000,250);
 report.offline_restart_party_preserved=true;progress("restart durability verified");
 // #111: the default launch refuses enhanced preparation; pack acquisition runs under -enhanced-map
 const gated=await fetch(local+"/local/preparation-pack-download",{method:"POST"});report.default_launch_pack_download={status:gated.status,body:await gated.text()};assert.equal(gated.status,403,report.default_launch_pack_download.body);assert.match(report.default_launch_pack_download.body,/enhanced_map_disabled/);progress("default launch refuses enhanced preparation");
 await stop();progress("restarting with -enhanced-map");await start(phone,local,["-enhanced-map"]);
 assert.equal((await(await fetch(local+"/local/enhanced-map-capability")).json()).enabled,true,"enhanced capability missing under -enhanced-map");
 const rel=await(await fetch(local+"/local/preparation-pack-release")).json();report.pack_release={target:rel.target,version:rel.version,managed:rel.managed,bytes:rel.bytes};assert.equal(rel.managed,true,"managed release unavailable for this native target");
 const startPack=await fetch(local+"/local/preparation-pack-download",{method:"POST"});report.pack_start={status:startPack.status,body:await startPack.text()};assert.equal(startPack.status,200,report.pack_start.body);progress("official pack acquisition started");
 const packBegan=performance.now();
 await wait(async()=>{const x=await(await fetch(local+"/local/preparation-pack-download-status")).json();report.pack_download=x;return["complete","failed","cancelled"].includes(x.stage)},600000,1000);
 assert.equal(report.pack_download.stage,"complete",JSON.stringify(report.pack_download));report.pack_acquire_ms=performance.now()-packBegan;progress("official pack installed");
 const packs=await(await fetch(local+"/local/preparation-pack")).json();assert(packs.active?.valid,"no valid active pack");report.active_pack=packs.active;
 const root=path.join(path.dirname(database),"packs",packs.active.dir),bin=path.join(root,"bin"),ext=process.platform==="win32"?".exe":"";
 for(const tool of ["osmium","ogr2ogr","gdalwarp","gdal_translate","gdaladdo","gdaldem","gnss-mvt-repair"])assert(fs.existsSync(path.join(bin,tool+ext)),tool+" missing");
 const env={...process.env,GDAL_DATA:path.join(root,"share","gdal"),PROJ_DATA:path.join(root,"share","proj"),PROJ_NETWORK:"OFF"};
 const gdal=spawnSync(path.join(bin,"ogr2ogr"+ext),["--version"],{env,encoding:"utf8",timeout:30000});assert.equal(gdal.status,0,gdal.stderr+gdal.stdout);report.gdal_version=gdal.stdout.trim();
 const repair=spawnSync(path.join(bin,"gnss-mvt-repair"+ext),[],{env,encoding:"utf8",timeout:30000});assert.match(repair.stderr+repair.stdout,/usage/i);report.native_pack_executables=true;progress("native pack executables verified");
 await stop();
 report.passed=true;
})().catch(e=>{report.error=e.stack;process.exitCode=1}).finally(async()=>{await stop().catch(()=>{});writeReport();console.log(JSON.stringify(report,null,2));if(!process.exitCode&&!process.env.GNSS_NATIVE_WORK)fs.rmSync(work,{recursive:true,force:true});});
