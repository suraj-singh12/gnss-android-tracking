# Android → Command field acceptance

**Not executed in cloud.** This is the canonical Issue #4 real-device runbook.
Use a trusted local Wi-Fi LAN, outdoor GNSS sky view and reasonably correct Android
and laptop date/time. No SIM/mobile data or internet is required. Do not record
passwords or secrets. Repeater roaming and the 4+ hour/OEM campaign remain Issue #7.

## Run record

Copy/fill setup details for each run. Keep both exported ZIPs with the record;
receipt/count/config/recording timestamps are captured automatically.

| Item | Value |
| --- | --- |
| Operator / date / evidence directory | |
| Phone model / Android version | |
| Battery optimisation / unrestricted / OEM background/autostart settings | |
| Battery Saver / Low Power Standby / thermal or low-battery warnings | |
| App commit / local reporting interval | |
| Command OS / commit | |
| Command LAN address / SQLite file | |
| Router/repeater setup / SSID (no password) | |
| Mobile data disabled / SIM absent or unused | |
| Phone/laptop clock check | |

## Start

Use the matched acceptance artifacts from the reported GitHub Actions run. The APK,
macOS ARM64 binary and Windows AMD64 binary must share the manifest's **full source
revision**. Compare SHA-256 checksums with `SHA256SUMS` before installation. Transfer
`app-debug.apk` to the phone and open it to install; allow installation by that file
manager/browser only when Android asks. No Android development tools or ADB are
required. Preserve/drain existing pending history and export diagnostics before any
reinstall needed because debug signing differs; never uninstall with pending data.

On macOS, extract the matching binary and run from Terminal:

```sh
chmod +x gnss-command-darwin-arm64
./gnss-command-darwin-arm64 -ingest-listen :8080 -dashboard-listen 127.0.0.1:8081 -db ./field-command.sqlite
```

On Windows, extract the matching binary and run from PowerShell:

```powershell
.\gnss-command-windows-amd64.exe -ingest-listen :8080 -dashboard-listen 127.0.0.1:8081 -db .\field-command.sqlite
```

Keep the same SQLite file across Command restarts. Allow phone ingestion through
local OS firewall rules for the private field LAN (on macOS allow the Command
binary's incoming connections and confirm reachability from the phone browser as in
"macOS: letting phones reach Command" in [command/README.md](../command/README.md); do not
disable the firewall); dashboard controls remain
loopback-only. Developers may instead build both apps from the same clean commit
with the build commands in the Android and Command READMEs.

Open `http://127.0.0.1:8081` on the laptop.

On Android configure Party ID/name, Command base URL
`http://<laptop-LAN-IP>:8080` (**not** localhost, dashboard port or API path), local
reporting interval **10 seconds**. On each open/resume, check **Field readiness**:
precise permission, system GPS, notifications (including the Tracking channel),
Battery Saver and battery background policy are listed independently. Missing
runtime permissions are requested while the Activity is visible; use the listed
Settings actions for GPS, blocked permissions/notifications or power settings.
Returning from Settings refreshes readiness. Battery optimization exemption is
only an Android allowlist signal; it does not certify every OEM's Unrestricted UI.

Wait until **Loading settings…** becomes **Start Tracking**, then tap **once**.
Expect **Starting…**, followed by **Tracking active** after durable service startup.
If a prerequisite is missing, the screen explains the required action; that explicit
Start remains pending through permission/Settings returns and completes only while
the Activity is resumed. Returning without a pending Start never starts tracking.
Stop Tracking cancels pending startup; closing the Activity before service handoff
cancels it. A configuration change while settings are still saving shows an explicit
cancellation instruction rather than starting with possibly unsaved settings.
Confirm the ongoing notification.
Before the run, use the dedicated-phone setup below and record the settings.
Start while the Activity is visible (modern Android restricts background
location-FGS starts). Do not force-stop or swipe away
the service notification during the sustained test.
If precise location is denied, confirm a clear explanation and no tracking start.

The current phone screen shows GNSS quality/age rather than coordinates. To capture
phone-side coordinate evidence after obtaining a fix, use the debug app's saved
snapshot (no production diagnostic endpoint required). Force-stop before copying,
so the database and any WAL file cannot change during extraction:

```sh
adb shell am force-stop org.gnss.tracking
adb exec-out run-as org.gnss.tracking tar -C databases -cf - . > phone-databases.tar
mkdir phone-evidence
tar -xf phone-databases.tar -C phone-evidence
```

Open `phone-evidence/tracking.db` in a local SQLite viewer, keeping any WAL alongside
it. Read `SELECT json FROM outbox ORDER BY sequence DESC LIMIT 1;` and compare the
saved `fix` coordinate/time with Command. Retain this evidence; then reopen the app
and explicitly Start Tracking before the sustained test. This optional developer
evidence tool is not a field product/runtime dependency.

## Required dedicated-phone setup

- Android Settings → Apps → GNSS Tracking → Battery: **Unrestricted** (or allow
  background activity / do not optimize, depending on firmware). The app's
  **Battery/background settings** button opens its standard Android app settings;
  exemptions are never requested/applied automatically. Record actual settings,
  not just whether an app warning disappeared.
- **Battery Saver and Ultra/Extreme Power Saving: Off** throughout acceptance.
  Disable Low Power Standby if available and it restricts this app. Charge before
  the run; keep the phone cool, with adequate storage. Do not bypass thermal safety.
- Allow precise location **while using the app**, enable system Location/GPS, and
  allow notifications. Start Tracking from the visible Activity and verify its
  ongoing notification before closing it. Background-location permission is not
  required for this user-started location FGS and is not requested.
- Vendor controls: Xiaomi/Redmi/POCO—allow background autostart and no battery
  restriction; Oppo/Realme/OnePlus—allow background activity/auto launch and disable
  app freeze; Vivo/iQOO—allow background power use/autostart; Samsung—remove from
  sleeping/deep sleeping apps and use Never sleeping where offered; Motorola/other
  vendors—disable app background restriction/freezer where offered. Labels and
  availability vary; record the phone's actual controls. Autostart permission does
  **not** mean this app implements reboot startup.
- Do not force-stop, reboot, use vendor task cleaners or dismiss tracking through
  a system active-app Stop control during the screen-off stage. Swipe-away behavior
  can differ by OEM: test separately and label it, rather than conflating with Back.
  Force-stop/reboot require reopening and explicitly Start Tracking. Sticky process
  reclaim may recover, but is not guaranteed by this app on every OS/OEM.

The app warns about measured Battery Saver, enabled Low Power Standby, severe
thermal status or battery optimization. No warning is a hardware guarantee, and
an Android optimization allowlist does not describe every OEM power policy.
See [GNSS-INVESTIGATION.md](GNSS-INVESTIGATION.md) for the platform/code assessment.

## Execute and record

Run the sustained screen-off stage on battery with USB disconnected; charging
and ADB can change sleep behavior. Preserve Command evidence before attaching
ADB to diagnose a failure, since attaching can wake the phone.

Perform the actions and retain brief action outcomes/setup notes. The two ZIPs
capture counts, receipt/capture/observation timestamps, queue changes, retries,
configuration convergence and recording boundaries automatically. Assess evidence
afterward as **PASS/FAIL/INCONCLUSIVE**; continuously watching Last seen, ACKs,
counters or SQLite is unnecessary. Screenshots are optional corroboration, especially
for real geometry. Never edit the operational DB or expose raw inspection on the
phone listener. See **Preserve the complete field evidence** below for export.

| Stage | Procedure and expected evidence | PASS/FAIL/INCONCLUSIVE + evidence |
| --- | --- | --- |
| 1 Discovery / startup | Start Command then phone as above. Verify one deliberate Start tap, visible Starting → Active, and no extra service start from repeated taps. Check each readiness action and return from Settings; no automatic start without an explicit pending Start. New device appears dynamically with correct Party labels; record device UUID. | |
| 2 Outdoor fix | Obtain GNSS fix. Compare phone saved GNSS coordinates (extraction above) with Command `location.fix` in local state and timestamps. Accuracy/unavailable fields must be honest. Fresh UI shows Accuracy/Fix age; a >30 s old observation shows Last fix age/Last known accuracy, or Unavailable if never measured. With no observation it shows Last fix: None. Stale metadata must not become a current Command fix. | |
| 3 Local cadence | Keep default 10 s as a baseline, then save local **5 s**. Allow several steady reporting cycles at each setting; verify receipt cadence, advancing times and ACK/queue progress afterward from the ZIPs. GNSS callbacks must not flood packets. | |
| 4 Activity closed + screen off GNSS | Close Activity using Back, then lock/switch screen off; remain outdoors with sky view and move for **at least 30 minutes** at local 5 s. Do not reopen the app during this period. The retained evidence must show: `gnss_condition` remains fresh, native `observed_at` advances, capture/ACK/contact remain healthy, no unexplained gaps. Unlock without opening Activity and check again on Command. Reopening must not be needed to restore fixes. Note battery use; start/end and continuity evidence are retained automatically. | |
| 5 Remote override | Save local 15 s, close Activity and lock screen. On Command device card Set **5 s**. Confirm ACK adoption, effective 5 s and eventual settings-applied state; leave it running for several cycles without opening Activity; analyze receipt cadence/freshness afterward. Also check existing 30 s override. Delivery waits for the next request/ACK. | |
| 6 Local edit + Clear override | With the 5 s override active, change phone local to 15 s: effective stays 5. Close Activity/lock again. Command device-card Clear override: effective returns to 15, reports resume that cadence and settings converge. Both configurations and their adoption/cadence are retained in the exports. | |
| 7 Offline movement | Start Recording before moving. Break or disable phone Wi-Fi for several minutes while moving. Continue the route; Android automatically preserves GNSS state and real pending-count growth. | |
| 8 Recovery priority | Restore Wi-Fi without internet. Continue moving after restoration. Inspect exports later: first post-gap capture should be current-like, then older backlog follows; Android pending must fall to zero. No live queue watching is required. | |
| 9 Reconciled route | After drain, accepted history follows observation-time movement. Check sensible turns/reversals, no backwards arrival-order edge, inflated/doubled distance or spurious connector across bad GNSS. Provisional distance may be revised during rebuild. | |
| 10 Command restart | Stop Command process while phone continues tracking/moving; restart the same executable/database/address. Exports preserve Android queue growth/drain, Command open boundaries, matching retry identities/original receipts, and unchanged unique rows/distance on duplicate ACKs. | |
| 11 Stop Recording | Stop current Recording; continue moving/reporting. Live coordinate changes while recorded geometry/distance stays stopped once pre-stop backlog is drained. Late pre-stop observations may legitimately reconcile closed history. | |
| 12 Resume | Resume and move again. Same recording gains a new segment. First resumed point adds no connector/distance from stopped position; subsequent movement adds only within-segment distance. | |
| 13 Clear Recording | Clear, cancel once to verify confirmation; Clear and confirm. Tracks/distance disappear; live device and remote configuration remain. Subsequent reports/old backlog cannot resurrect cleared recording. | |
| 14 Retained state | Reopen Activity; verify no second service and retained identity/settings. If safely testing process interruption, record separately; permitted sticky recovery is platform-dependent. Force-stop/reboot require explicit Start Tracking. | |

A stage fails if reports stop unexpectedly, pending data disappears, a current fix
is falsely fresh, config never converges, identity changes, or distance duplicates/
connects stopped periods. Missing evidence is **INCONCLUSIVE**, not PASS. Preserve
both exported ZIPs and brief action order/outcomes; no failure-time timestamp or
SQLite extraction is needed. For a GNSS continuity failure note whether unlocking
versus opening Activity restored fixes. Historical evidence is already frozen
automatically; **ADB is not required at the moment of failure**. Follow the GPSTest
comparison below before
opening our Activity. Afterward, open GNSS Tracking → **Export diagnostics** →
choose a local folder in Android Files → Save. Share the resulting
`gnss-diagnostics-<UTC timestamp>.zip` with the run record for analysis. This works
offline and does not stop tracking, restart GNSS or clear saved incidents. Keep the
original ZIP; share via USB later or any operator-selected sharing mechanism.
If export fails, retry after freeing storage/enabling Android Files; incidents
remain private. Canceling the picker does not change tracking.

The bundle contains `manifest.json` (format, app version/source revision, Android
API, retention limits and writer/drop counters), rotating `timeline-*.jsonl`, and
`incident-*/summary.json`, `pre.jsonl`, `events-*.jsonl`. Normal health is sampled
once/30 s; policy/state changes are recorded on observation (maintenance checks
every second) and lifecycle/native transitions immediately. Incidents retain
~5 minutes of pre-context, callbacks/events and 2-second health samples throughout
the failure, then ~5 minutes after a fresh accepted location. Six recent incidents,
seven-day retention, 4 MiB rolling timeline, 4 MiB incident event history and
32 MiB total bound storage. Pre-context is additionally bounded to 1 MiB/1200
records. Long/high-volume incidents retain their start/summary/pre-context and
recent events; `truncated` explicitly flags discarded middle history. Reboot/kill
can lose the in-memory pre-buffer or unflushed queue; `interrupted`, record drops,
IO failures and gaps must be treated as missing evidence, never proof of health.

No coordinates, altitude, Party/device identity, Command address, SSID/password,
raw packets or database contents are exported. Accuracy/satellite counts, app
version, service-generation IDs and timing/policy evidence are included. Command
screenshots/database evidence are separate and may contain operational identities
or coordinates; send only intentionally selected evidence.

Optional developer extraction later (USB/ADB may wake the phone):

```sh
adb exec-out run-as org.gnss.tracking tar -C files -cf - diagnostics > gnss-diagnostics-files.tar
adb logcat -d -s GnssTracking:I > gnss-logcat.txt
adb shell dumpsys location > location-state.txt
adb shell dumpsys activity services org.gnss.tracking > service-state.txt
adb shell dumpsys power > power-state.txt
adb shell cmd appops get org.gnss.tracking FINE_LOCATION > location-appops.txt
```

A live developer copy may end with an incomplete JSONL record; ignore that final
line. The in-app export reads sanitized complete records on the writer. Platform
dumps are optional corroboration and can include unrelated apps: redact those
before sharing. The obsolete single `gnss-diagnostics.json` is not the recorder or
part of the export. Existing installations may retain that old file.

| Question | Evidence / interpretation |
| --- | --- |
| Service alive / recreated? | Ongoing notification, `dumpsys activity services`, `serviceGeneration`, `startReason` user_start/sticky_restart, sample UTC/elapsed times. A history sample proves state at that time, not present liveness. |
| Source requested? | `source.registered`, `source.statusRegistered`, `source.registrations`; compare `dumpsys location` GPS requests. App registration flags are not proof the system is delivering callbacks. |
| CPU protection / power gate? | `wakeLockHeld`, `wakeRenewals`, `power.deviceIdle`, `interactive`, optimization status, Saver, location-power mode, Low Power Standby, thermal status and process importance. Held locks can be ignored by Doze/standby. Modes: 0 unchanged; 1 GPS disabled screen-off; 2 all disabled screen-off; 3 foreground-only; 4 throttle screen-off. Unsupported API values are null. |
| Callback stream alive? | Separate `locationCallbackAgeMs` and `gnssCallbackAgeMs` plus counters; `source.engineRunning`, `satellitesTotal`/`satellitesUsed`; `CALLBACK_SILENCE` records ≥5 min without Location or (when registered) GNSS status independently. Legacy `callbacksQuiet` still reports neither stream. This flag does **not** diagnose a stall or restart anything: no sky view can also cause silence. |
| Measurements usable/fresh? | `fixMeasurementAgeMs`, `fixAvailable`, `source.rejectedObservations`/`lastRejection`. Recent callback with old/bad measurement time is not a fresh fix. Satellite/acquisition callbacks never refresh coordinates. GPS enabled is not a fix. |
| Permission/policy? | `power.precisePermission`, raw `fineLocationAppOp` plus platform appops/location dump. MODE_FOREGROUND (4) is conditional, not a grant of effective access. Logcat may report a background-started FGS without location access. |
| Incident duration / native recovery? | `FIX_BECAME_STALE`, `FIRST_LOCATION_AFTER_STALE`, `GNSS_RECOVERED`; summary before/after counters, `recoveredAt` and elapsed duration. Recovery requires a real accepted Location measurement ≤30 s old with GPS/precise permission present; satellites alone do not recover it. A relapse resets the post-context window; events preserve each transition. |
| Reporter/sender/store alive? | `reportingIterationAgeMs`, `senderIterationAgeMs`, `savedSnapshotAgeMs`, `loopError` / `source.error` (last errors, not necessarily ongoing) versus healthy Command receipts. A maintenance sample gap can be scheduling/process/power/disk trouble, not automatically GNSS failure. |

### GPSTest comparison when GNSS becomes stale

Use GPSTest already installed before the offline run; record its version. This
comparison does not replace the sustained test and does not prove an app/OEM cause.

1. Keep our foreground service running outdoors. When Command shows healthy
   contact but old/no GNSS, note the symptom; Command receipts and Android incidents already preserve the timing/state.
   **Do not reopen GNSS Tracking or restart its service.**
2. Unlock only, then open **GPSTest**, leaving our Activity closed. Note whether
   GPSTest obtains a real fix. Let both run for several minutes; exported native
   callback and receipt chronology will show whether/when our service recovered.
3. Close GPSTest and observe Command again **without reopening our Activity**.
   Note action order. Only after that comparison, open GNSS Tracking, then
   minimize/reopen it if needed. Our Activity transitions/recovery are recorded.
   Do not stop tracking or restart the listener to collect evidence.
4. After ~5 minutes of post-recovery context (or much later the same day), use
   **Export diagnostics**. Compare the frozen incident before/during GPSTest:
   service generation/registrations, Location versus GNSS callback counters/ages,
   engine/satellites, measurement age, provider, lock, power/process/AppOp and
   sender/reporting progress. `FIRST_LOCATION_AFTER_STALE` identifies the native
   callback that restored a fresh measurement; HTTP contact alone does not.
   Attach the ZIP to the Issue #4 test report or analysis conversation, with phone/
   Android/GPSTest versions, brief action order and the Command field-report ZIP. No live ADB
   is needed; opening the Activity later does not overwrite the frozen incident.

Continuous poor fixes or absent callbacks indoors do not justify automatic source
restart. If callbacks vanish outdoors while service/provider/lock remain present,
compare power/AppOp/engine history before attributing the cause to an OEM.
A wake lock is CPU protection, not a GNSS hardware or Doze exemption guarantee.
Stop Tracking on
Android explicitly when finished; saved pending messages remain for next start.

Issue #4 is field-accepted only after the above hardware run passes. JVM tests
prove application state/HTTP behavior, not GNSS radio, Wi-Fi routing, screen-off,
OEM battery management or router/repeater behavior.

## Later Android hardening (Issue #7)

Repeat on supported API/OEM devices, with default and altered battery settings,
notification denial, disabled/obstructed GNSS and recovery, safe low-storage tests,
and process interruption. Verify explicit save failures, retained pending messages,
nullable telemetry, honest stale/no-fix status and no automatic force-stop/reboot
startup promise. Run repeater roaming and 4+ hour endurance separately from this
30-minute integration milestone.

## Preserve the complete field evidence

Build/install Android and Command from the same frozen clean PR #11 product SHA.
Verify Android `build.sourceRevision` and Command `build.source_revision` match
in the ZIP manifests; a workflow-only APK build commit must not replace the product checkout. Do not reuse an older APK.

Run the physical actions above without continuously watching counters or using a
stopwatch. After the run, choose Android **Export diagnostics** and save its ZIP;
choose Command **Export field-test report** on the loopback dashboard and save the
ZIP beside it. Export does not stop tracking, restart GNSS, clear queues/incidents
or change recording. Keep setup details and the two files for analysis, even if the
GNSS failure was noticed long after it began; ADB is optional.

Android automatically records real pending-count changes: offline growth, drain,
zero and unavailable/error. It observes Room asynchronously while the Activity is
closed; null is not zero. Command automatically captures unique receipt chronology,
retry/conflict attempts, first receipt after each gap, capture/observation chronology,
older backlog, monotonic live state, config requests/offered ACKs/echoes and actual
receipt cadence, plus recording operations/windows/accepted segments/distance.
Use a local **30 s → Command override 5 s → Clear → 30 s** cadence exercise, allowing
at least four steady reports in each phase. Clear and restart are persisted evidence,
not operator-written timestamps. Command's automatic assessments are conservative;
phone queue drain needs the Android ZIP. A gap proves missing Command receipts,
not that the physical Wi-Fi radio was off.

Send both ZIPs with phone/OS/network setup and brief action outcomes for analysis.
Android excludes operational identity/location; Command includes device/message/
recording identifiers for correlation, but excludes coordinates, Party labels,
network addresses, raw payloads, database files and secrets. Do not publish bundles
indiscriminately. Recorder retention limits still apply; export promptly after a run.
Real GNSS/GPSTest activation, screen-off/Doze/OEM effects and physical offline/reconnect
behaviour remain physical acceptance; no automated verdict substitutes for these.

## Issue #5 SOS acceptance — separate from Issue #4 physical testing

**Do not install/deploy Issue #5 builds while Issue #4 remains under physical
acceptance.** PR #11 / `8fbcabbc2443aae75178a50160ee1248830611dd` is the frozen Issue #4
candidate. This SOS branch is independently based on it; GNSS stall remains unresolved.
Run the following only after scheduling separate SOS acceptance on an authorized
candidate. Automated results cannot establish physical-key/locked-screen reliability.

Minimum physical SOS tests (retain Android and Command ZIP exports afterwards):

1. Configure Party and the isolated local Wi-Fi receiver; Start Tracking. Tap SOS
   once: no activation. Hold SOS briefly: immediate detection, then saved status,
   then Command-received only after a valid ACK. Confirm the Command event/party/time
   and test audible enablement, blocked audio, speaker volume and keyboard ACK.
2. Enable the foreground triple Volume Up checkbox. One/two presses, holds, slow
   triples and mixed Volume Down must not activate. Three short presses within
   1.5 seconds must activate once. Verify ordinary volume controls still work.
   Record manufacturer/model, Android version, pattern timing and actual outcome.
   Lock/off the screen and foreground another app: this adapter is unsupported
   there; do not depend on it or claim a pass. Open/unlock and use on-screen SOS.
3. Disconnect Wi-Fi, activate SOS, hide the Activity while Tracking stays active,
   and restore Wi-Fi after an extended outage with accumulated ordinary reports.
   Confirm the same event reaches Command before backlog, then current tracking
   and old backlog continue. Use the automatic evidence instead of observing the
   exact reconnect moment. No communication path means no transmission.
4. Disable GPS or wait until the known Issue #4 stall produces stale GNSS; activate
   SOS. It must save/deliver immediately with unavailable or honestly aged last-known
   location, preserving accuracy and original time. Do not open GPSTest to manufacture
   a fresh location result for this test. SOS does not fix that stall.
5. Stop Command during activation, restart it against the same database, and confirm
   delivery eventually occurs. Acknowledge that event, reload the browser and restart
   Command again: the acknowledgement time and first receipt must remain unchanged.
6. Rapidly trigger again within three seconds: no second logical emergency. Activate
   deliberately after three seconds: a distinct event. Start/Stop/Resume/Clear Command
   Recording: both emergency events and individual acknowledgements remain intact.
7. Recreate the phone process using an approved test procedure while an SOS is pending;
   reopen/Start Tracking if Android does not restore the service. Verify exact event
   survival/delivery and record whether OS recovery actually occurred. Repeat with
   screen off/Doze/OEM battery policy on intended hardware. Force-stop/reboot/OEM kill
   provide no automatic-transmission guarantee; explicitly restart when needed.
8. Export both reports soon after the run. Review all six SOS assessments and exact
   evidence; missing data, no competing backlog, no retry, no restart or truncated
   history must remain INCONCLUSIVE. Physical-key scope remains a hardware item;
   exporter file-picker behavior and browser speakers also require a real device.

These tests cover field behavior only within the supported trigger scope. The
original Issue #5 desired locked-screen physical activation remains an explicit
acceptance limitation, not a capability inferred from unit/emulator tests.
## Offline rectangle and historical reconciliation retest

Use the matched APK and Command assets from the same final product SHA. The temporary
workflow commit must not become either application's source identity. Verify both
ZIP manifests afterward; keep every run's Android diagnostics and Command report.
Use GPSTest only for the previously described A/B acquisition investigation.

1. Use an **offline router** (no internet/SIM dependency), outdoor sky view, correct
   clocks and the dedicated-phone power settings above. Start tracking once, local
   5 seconds. Start Command Recording. Close Activity and lock the screen.
2. Walk the first rectangle side, leave/break Wi-Fi coverage, walk the remaining
   sides outside coverage, then return while the phone remains locked. Do not
   reopen Activity just to provoke association. If it does not rejoin, record that
   operational fact, then deliberately unlock/open and identify that intervention.
3. Command should show a recent **live marker** promptly, independently of incomplete
   recording/history. Healthy contact without current position is not success.
   Historical GNSS should reconcile before old routine status history. Fresh
   markers and changing track geometry while history arrives are provisional.
4. Continue until recovery/drain has had time to complete; export both bundles.
   Pending GNSS/SOS/routine and delivered counts are captured automatically. No
   manual packet-counting/stopwatch is required. Command cannot certify phone
   pending=0 without the Android export. Truncation/drop/error means missing evidence.
5. Change quality deliberately; verify the **full current recording** reprojects
   from retained raw observations. Stop/Resume boundaries remain; there must be no
   connector/distance over a stopped interval. Clear must not be resurrected by
   subsequent backlog. Neither quality nor Clear deletes raw evidence.
6. Repeat once with Command restarted on the same SQLite file during drain. With
   the combined PR #12 candidate, also raise its supported SOS trigger offline;
   verify SOS transport/operator evidence independently of track acceptance.

Correlate Android `queueByType` (`pending`, `gnss`, `sos`, `routine`, `blocked`,
`deliveredGnss`, `deliveredSos`, `deliveredRoutine`) with Command per-type unique/
delayed counters. `network.radioEnabled` is not association; `routeAvailable` is
not Command reachability; `internetValidated=false` is expected on an offline LAN.
IP-family booleans contain no IP addresses. `sender` carries elapsed attempt/ACK/
retry timestamps and HTTP status; REPORT_ACK_ACCEPTED follows durable acceptance.
Android report `reference` matches Command `report_reference` (SHA-256 of message
UUID). Events separate saved snapshot, send attempt, retry, and valid ACK. This proves packet delivery. Also inspect `collection` submission/save/failure/
overflow counts for native observation commits; uncommitted memory is not durable.

Keep adequate phone/laptop disk space. There is no automatic raw/SOS eviction.
Storage failures are operational failures shown by the app/export; never clear an
outbox to improve counters. Diagnostics have bounded retention and are evidence,
not a complete backup of location data. PASS/FAIL/INCONCLUSIVE assessments concern
only their stated evidence and never certify physical Wi-Fi/GNSS automatically.

For the collection/cadence amendment, repeat with **30 s current reporting** while
GNSS callbacks continue near 1 Hz. Walk several distinct turns between reporting
ticks, including offline movement. Intermediate measurements must survive phone
persistence reopen, arrive as history, and reappear under changed quality settings.
Command receipt cadence excludes nonadvancing history rather than claiming 1 s live
reporting. Verify both source revisions match the combined PR #12 product commit.
Record actual DB growth and battery use over the run; the 1 Hz durable history adds
IO compared with the previous interval-only snapshot collection. Preserve exports
before APK upgrades; v2 Room is an additive upgrade, not an automatic downgrade.


## Final matched-candidate acceptance

Use Android and Command assets from the same reconciled PR #12 SHA; verify their export
revision fields match before testing. Preserve the existing database (v1 migrates to v2);
do not install an older APK over v2 or clear data containing evidence. Temporary CI
debug keys can differ between builds: if Android rejects an update for a signing
mismatch, export existing diagnostics and drain pending data to the previous matched
Command before any deliberate reinstall. Keep that Command database/evidence. Do not
uninstall a phone holding unacknowledged history; signing/release packaging remains #7.

1. Outdoors, Start Tracking once. Confirm a new Android source session. Close Activity,
   lock the screen and move for at least 30 minutes on an offline LAN, without SIM.
2. Use local 30-second live cadence while native collection is approximately 1 Hz. Walk
   turns between live updates; retain/export diagnostics, not handwritten counters.
3. Set override 5 seconds, then clear it. Export verifies requested/delivered/converged
   settings and receipt cadence separately from high-resolution historical delivery.
4. Leave Wi-Fi coverage while locked, continue moving, and return without touching the
   phone. Verify actual automatic reassociation, fresh live display ahead of backlog,
   oldest-block recovery and eventual contiguous receipt/phone pending-zero evidence.
5. Repeat outages before the first backlog drains. Compare final qualified route/distance
   with raw Diagnostic view. Change each quality switch; raw counts must not shrink.
6. Test Recording From Beginning of retained history and From Now, delayed history, Stop/move/Resume,
   no connector, then confirmed Clear. Unrelated Android sessions must remain separate.
7. Raise SOS offline and during recovery. Confirm immutable delivery and separate operator
   acknowledgment. Restart Command mid-sync; exports must show duplicate receipt without
   duplicate observations/distance. Stop/Start Android creates a new source session.
8. Export both bundles later. Record PASS/FAIL with evidence. Contact alone is not GNSS;
   stale phone queue information is not present queue state. Unresolved/collection loss is
   incomplete history even if later sequences arrived. Projection error is not synchronized.

If GNSS stalls, retain the existing GPSTest A/B procedure without reopening our Activity.
Physical Wi-Fi reassociation/GNSS/OEM power/battery remain acceptance requirements; automated
integration does not establish them. Extended endurance/repeater campaigns remain Issue #7.

For the combined PR #12 acceptance build, retain this same native-history procedure and the SOS checks above. Trigger SOS while backlog is draining; it must receive the next opportunity after one bounded in-flight request. Export both reports after reconnect/restart and confirm original SOS identity/receipt plus separate operator ACK. No GNSS listener restart or acquisition strategy change is included.

## Generic Android Physical Button Acceptance

Use the normal integrated GNSS Tracking application: open **Diagnostics →
Diagnostic tools → Physical Button Test**, expand it, then choose **Start Test**.
This is an Activity-only diagnostic using public Android key delivery. It supports
ordinary compatible Android devices without manufacturer-specific dependencies.
The test is not a background or locked-screen detector.

1. With the screen on and the diagnostic Activity visible, press Volume Up three
   times and Volume Down three times. Confirm each delivered press displays a
   non-repeat `DOWN` (one actual press) and normally a matching `UP`. Confirm no
   new SOS event is created while the test is listening.
2. Choose **Stop Test**, then verify the existing supported triple-Volume-Up SOS
   adapter is available again. Do not use the experiment as a substitute for the
   protected on-screen SOS control.
3. Start again, press a key, then press Home. Reopen Diagnostics and confirm the
   run is marked interrupted/inconclusive, retained events remain readable, and
   normal SOS key handling has been restored.
4. Lock or turn off the screen. Report background, locked-screen and screen-off
   volume-key detection as **MECHANISM UNAVAILABLE**; an absent event is not a
   negative hardware result. No MediaSession or accessibility/key interception is
   used to manufacture a result.
5. Export Diagnostics and retain `physical-button-report.json` with the device
   manufacturer/model and Android release/API. Record the actual hardware, key,
   delivery state and any device-specific observation. Automated tests do not
   establish physical-device acceptance.

Use `DETECTED` only for an observed delivered event, `NOT_DETECTED` only after a
complete uninterrupted visible-Activity test, and `INCONCLUSIVE` for pause,
restart, unavailable data or record loss. The integrated APK uses the normal
application ID `org.gnss.tracking`; it does not migrate, delete or overwrite data
from the former separate `org.gnss.tracking.buttontest` experiment.

## Issue #21: genuine 24-hour offline route reconstruction

Use a separate acceptance handset or a compatible signer; retain the existing
Room and Command databases. Export phone/Command diagnostics before the run and
record the exact embedded source revisions and SHA-256 of all applications. Do
not equate Robolectric, cross-builds or CI with physical GNSS/OEM/Windows acceptance.

1. Verify Android and Command UTC/timezone against a trusted clock. Record any
   uncertainty. Configure the existing LAN endpoint and normal quality policy;
   record all eight controls. Start Android tracking and confirm durable GNSS
   observation counters advance. Use five stable device identities where available.
2. Shut down Command (or isolate its receiver) for an actual 24 hours. Leave phone
   capture active through screen-off and normal movement, including stationary
   intervals/turns. On one handset Stop Tracking, wait, then Start a second session.
   Record session boundaries and any storage/collection-loss warning; do not clear
   pending observations or reinstall the application.
3. Before reconnecting, start Command **From Beginning**, including a run with no
   connected phones/session reports. Save a screenshot of the empty recording.
   Connect phones in stages, including a late device and one reporting no fix.
   Preserve original timestamps; do not change clock settings to force eligibility.
4. Observe per-device durable receipt, recording eligibility, rejection reasons,
   qualified point/section count, earliest received measurement and projection
   pending/failed/completed. Save intermediate screenshots and both applications'
   diagnostic ZIPs. A zero-pending phone report or transport ACK alone is not a pass.
   Keep unknown/offline backlog explicitly unknown; record unresolved/missing entries.
5. After transfer, use **Fit parties** and inspect the full route, each session and
   known stopped/invalid/missing interval. No connector or distance should span those
   boundaries. Record original accepted observation IDs/segments/unrounded totals
   from Command evidence against the retained original capture evidence, using the
   same selected policy; repeat an explicit quality edit and export its revision.
6. Stop Command Recording, continue moving, Resume, reconnect delayed history and
   verify the stopped interval remains excluded. In a separate **From Now** recording,
   send saved older history: it must remain durable raw and outside its boundary.
   Confirmed Clear removes recording geometry while retaining raw data and SOS.
7. Restart Command against the same database during and after recovery, and reopen
   Android without removing Room. Compare IDs, receipt counts and final geometry/
   distance. Exercise SOS reception/operator ACK normally during recovery. Export
   final diagnostics/screenshots and report durations/volumes and any errors.

A physical pass requires the actual 24-hour elapsed run and retained evidence. If
only fewer devices or a shorter interval were tested, state that exact limitation.
Consistent clock skew into the past cannot be established by the wire protocol;
report uncertain boundary attribution instead of substituting receipt time. This
checklist validates reconstruction and diagnosis, not Issue #22 bulk-transfer speed
or Issue #23 native Windows performance.

## Issue #22 Tracking OFF and fleet acceptance — hardware pending

Retain real observations, Stop Tracking and record provider/committed counts. With
the app visible choose Sync All Now; verify queued/ACKed/unresolved facts against
Command raw IDs and confirm **zero new GNSS fixes** and Tracking still OFF. Pause
mid-transfer, retain the same IDs, resume and interrupt Wi-Fi three times. Kill/reopen
the app and restart Command using the same databases; only rows lacking durable
receipts should retry. Repeat with the screen locked/off and UI backgrounded,
checking the dataSync notification/Pause action, five-hour app budget and Android
15 aggregate budget. Record actual OS suspension rather than assuming execution.
Automatic OFF transfer alone remains visible-app work; manual drain explicitly
starts its permitted transfer lifetime. Validate notification-denied and FGS-start-
denied paths, zero location-provider listeners, process kill, timeout and battery/OEM
restrictions. Software service simulations do not certify those physical states.
Reboot/force-stop require reopening; do not start GNSS merely to deliver old rows.

Run 1/5/20 physical phones and join a 21st with retained history. Keep a disconnected
phone explicitly unknown. During recovery trigger SOS, send real live fixes on
tracking phones, change recording modes and quality policy. Compare exact retained
IDs, route sections and unrounded distance with chronological reconstruction.
Record request/byte density, Wi-Fi capacity, storage throughput and native OS/CPU;
no universal 30-second guarantee is implied. Dense seven-day twenty-phone acceptance
requires sufficient disk/RAM and cannot be inferred from sparse software fixtures.


With Tracking OFF and a user-started saved-data foreground transfer, queue a new SOS,
interrupt its ACK, then pause history from the notification and lock/background the
phone. History selection must stop; the existing foreground lifetime must continue
retrying the saved SOS (no location listener), within OS/app budgets. After its durable
ACK, the paused transfer must stop. Repeat with GNSS history already drained but SOS
waiting for its retry deadline. Robolectric covers lifecycle/Room policy only; actual
screen-lock/radio/OEM execution still requires this handset acceptance step.

## Issue #24 physical adaptive acceptance — NOT TESTED

Use a signing-compatible upgrade or separate handset; preserve pending evidence.
Verify OFF on fresh install and upgrade, dense callback/commit counts, then explicitly
opt in in Settings. Export diagnostics for OFF/ON, policy changes while tracking,
Activity recreation, process kill/sticky recovery, screen-off and Stop/Start. Verify
one listener, original timestamps, live freshness, immediate freshest-real-fix SOS,
priority delivery under backlog, offline/reconnect and low-storage failures. Never
claim a sampled callback was committed. Check requested mode versus effective fallback.

Walk and drive routes including slow curves, sharp corners, hairpin, reversal,
rapid acceleration/deceleration, stationary jitter, weak sky view and GNSS outage.
Use a separately recorded dense reference with known original measurement times for
route comparisons; repeated physical traversals are not identical reference data.
Use Command's same eight filters for both references. Record callback/commit/ACK
counts, retention intervals, maximum geometric deviation, lost meaningful turns,
qualified distance differences, payload/disk bytes and battery on each OEM/OS.
Run 1/2/7-day and 20-phone plus late-21st LAN scenarios with SOS/LIVE backlog probes.
Software replay and scaled fleet-volume estimates do not establish these physical
results. No native macOS/Windows execution or field battery/accuracy acceptance is
inferred from portable cross-builds.

## Issue #25 physical authenticated control acceptance — NOT TESTED

Use the exact-source APK/Command manifest linked from the draft PR. JVM/bridge and
browser results are software evidence, not this hardware gate. Keep #24 OPEN and its
physical adaptive checks NOT TESTED. The inherited #40 external Overpass failure is
not fixed or waived by control software verification.

1. On an offline router, privately provision each verified phone UUID at the existing
   Settings/Command console; deny first-contact impostor at the same IP:port. Confirm
   enrollment/replacement/revocation and local Disable fail closed, including Keystore
   failure/device restore; no secret appears in ZIP/logcat/network diagnostic output.
2. Run 1/5/20 phones plus late 21st, one/selected/all frozen recipients. Verify actual
   reporting seconds/local override/null default and #24 future-only adaptive ON/OFF,
   not desired echo alone. Compare originals before/after; OFF remains default.
3. Sync saved originals with Tracking ON and OFF while visible, locked, backgrounded,
   and during permitted dataSync lifetime. Verify zero new GNSS when OFF; distinguish
   progress, unresolved rows, durable delivery and Command reconstruction.
4. Request Start/Stop with visible/background/locked Android, denied/revoked location,
   notifications, GPS and Battery Saver/OEM restrictions. Verify actual service,
   notification, callbacks and Room session; blocked/unknown must never appear applied.
5. Kill/restart Android/Command, lose LAN/result ACK, duplicate/reorder commands, expire
   offline TTL, cancel before/after effect, revoke/re-enroll and replace authority.
   Inspect persistent receipt → decision → effect → result-pending/confirmed chronology
   and sanitized ZIP. An uncertain interrupted action must not execute again silently.
6. Measure fresh LIVE and unique SOS durable receipt/operator visibility during control
   fanout and saturated history, Wi-Fi roam/Doze and phone churn. Record exact handset,
   OS/OEM, source SHA, source IDs, timestamps, latency quantiles, bytes and failure states.
   Native macOS ARM64/Windows AMD64, offline LAN endurance and seven-day fleets need
   their own evidence. Do not label cross-compilation as native acceptance.

## Deferred combined #24/#25/#26 phone-alert acceptance

Status: **NOT TESTED on physical hardware**. #24/#25/#26 remain open; no native
acceptance is implied by software tests. Use exact PR-source APK and Command assets
plus their checksum/source manifest. Record phone model, OS/API, OEM/battery policy,
notification permission/channel settings, DND, volume/vibration, app/runtime state,
Command OS/browser versions, LAN and timestamped canonical journals (redact content).

1. On Android 8+ and current Android, privately enroll verified identities. With
   1/5/20 phones (three online/two offline for five), send Normal and Urgent to one,
   selected and all. Review IDs/count and bounds. Join phone 21 after issuance:
   it must stay silent for the previous snapshot; issue new alerts to include it.
2. Test normal once; urgent defaults 60 s / 10 s and boundary 120 s / 5 s. Observe
   actual sound/vibration independently from notification/API evidence; measure
   attempts, human action, stop, expiry, cancellation and result custody times.
   Do not assume an API attempt was audible. Try disabled notification permission,
   disabled channels/sound/vibration, DND and muted volume. Confirm no volume/DND
   changes. Record observed/blocked/unknown per output and OS.
3. Repeat visible, locked, legal background tracking/transfer, Tracking OFF visible,
   no active runtime, Doze, OEM battery restrictions, process kill, reboot and
   force-stop. Never start forbidden services. Reopening must reconcile interrupted
   output without replay. Check private lock-screen content and action accessibility.
4. Press notification **Acknowledge / Stop Alert** and the Command Instructions
   action, including blocked notification. Persist one local human event, stop only
   that alert, then verify authenticated Command custody. Kill between receipt,
   staging/output, local ACK commit and result confirmation; reconnect/redeliver and
   restart both apps. No durable human ACK may restart output. Unconfirmed results
   remain retained; queued-but-never-received instructions have no Android records.
5. Issue offline TTL 5 s, reconnect after expiry (also days later): no output. Cancel
   before delivery, during repeats, while offline and racing ACK. Operator Cancel
   alone must remain pending/unknown after send; only phone cancellation confirms
   Stop. ACK is never replaced by cancellation. Check max urgent duration and actual
   expiry, not just disappearance of a notification. Record OS scheduling tolerance.
6. Revoke/replace enrollment, use wrong-device credential and untrusted server;
   no unauthorized output. Offline remote revocation cannot deliver Stop; local
   bounds still hold. Inspect sanitized ZIP for stages/UUID/timings and absence of
   provisioning keys/MACs/message content. Preserve unresolved journal rows.
7. During #22 seven-day history drain, fresh LIVE and repeated SOS, sustain alert
   fleets, independent phone ACKs, cancellation and retry. Measure p50/p95/worst
   issue→receipt, receipt→attempt, local ACK→custody and expiry/cancel response,
   plus SOS/LIVE baseline versus alert load. Neither phone ACK nor Stop may ACK,
   mute or suppress SOS, delay capture or abandon saved GNSS receipts. Repeat LAN
   outage/rejoin and endurance on actual macOS ARM64 and Windows AMD64; record
   native launch/restart/SQLite/firewall outcomes separately from cross-builds.

Real sound/vibration; DND/muted behavior; locked-screen/OEM/Doze; native macOS/Windows
runtime; real offline LAN fleet/endurance: **NOT TESTED until this procedure runs**.
The inherited separate external Overpass/map-provider CI failure remains visible
and outside #26; it must not be concealed by these software or field results.

### Issue #28 geographic background preservation

Use the custom-radius native procedure in `docs/ui-acceptance.md` with the same
exact-source APK/Command assets. During vector/DEM acquisition, cancellation and
restart, compare immutable Android WGS84 measurements with Command durable receipts,
SOS/operator ACK, LIVE freshness, history and authenticated controls/recipient ACK.
Exercise 20 devices and a 21st joining; downloading a background map must not change
quality/distance, Recording or Travel Back. Physical Android/native acceptance remains
NOT TESTED until executed; Linux fixtures/cross-builds are not substitutes.

## Issue #47 switch interaction — physical acceptance outstanding

In Day and Night, focus Adaptive storage using keyboard and TalkBack. Toggle
rapidly during saves/refresh, navigate away/back, rotate and change theme during
an accepted write. Confirm final saved state after reopening, one commit per tap,
no focus theft or thumb oscillation, and no GNSS start. Induce a storage failure:
check Not saved feedback, saved consent restoration and dense fallback; retry.
Capture Day/Night Settings screenshots and a screen recording on the operator's
physical device. JVM tests cannot establish OEM animation or TalkBack stability.
