# UI acceptance evidence

## Issue #119 — Android readiness and status refresh

The native View probe ran on `dev` at `76cabab69ff4aa6dca8432d2856127bd0d5eda6a`
and again with the fix, using the same six synthetic GNSS age updates.

| Observation | Before | After |
| --- | ---: | ---: |
| Readiness Fix detaches / attaches | 18 / 18 | 0 / 0 |
| Readiness Fix input focus | Lost | Retained |
| Identical tracking-service text assignments | 5 | 0 |
| Tracking hero text assignments | 24 | 1 |

The single hero assignment is `Not tracking` → `Tracking`. The readiness renderer
moves only rows whose group changes. The Tracking fields use their existing
presentation owner and write changed values. `RefreshStabilityTest` exercises
focus, scroll, Recheck, permission and GPS changes, and the canonical Tracking,
fix, delivery and SOS states. The prior audit and its [repeatable probe](https://github.com/suraj-singh12/gnss-android-tracking/tree/b359d3b04f6680dc4f05b06491431d3962e4c1ff/docs/design/evidence/issue-119/probe)
record View assignments. The first row of the native comparison shows pixel-identical
Tracking pairs. The second shows the readiness captures checked against the
approved Day/Night normal, large-text and compact baselines.
[Native comparison](evidence/issue-119/native-comparison.png)

The operator's Command map flicker is tracked in [#121](https://github.com/suraj-singh12/gnss-android-tracking/issues/121).

## Issue #111 — Get a Map in both map modes (9 December 2026)

Parent `dev` `8717e238eb636cbe93e69a98f785dec2030efe62`. Approved design and final
decisions: `evidence/issue-111-design/PROPOSAL.md` and its addendum. The acceptance
evidence and report are in the `evidence/issue-111-design/acceptance/` folder on the
`evidence/issue-111-design` branch.

- **Real running application:** real Command and Chromium, Delhi (Connaught Place),
  live Nominatim, OSM tiles, Overpass, Geofabrik, Skadi, ESA WorldCover and the
  official preparation-tool release, with videos. Three runs: legacy, legacy with
  Overpass refused by a local proxy, and enhanced. This was a Linux sandbox on a
  shared link of about 0.6 MB/s; macOS, Windows and field networks were not tested.
- **Resume (measured):** after Stop and Retry, the Northern Zone extract took
  225,823,955 bytes in total in both engines, so no byte was downloaded twice. A
  second Retry while Overpass was still down transferred 0 bytes. A nearby 2 km map
  after the enhanced map transferred 0 bytes.
- **Deterministic gates:**
  - `test-tools/integration/getmap-flow.cjs` covers all six improvements in both modes.
  - `map-mode-isolation.cjs` covers the default and enhanced launches and restarts.
  - Updated `map-radius-ui.cjs` and `ui-dashboard.cjs`.
  - Go tests for resume, estimate, preview policy and part progress.
- **Legacy differential against v1.1.1 `3e2d5f6`:** Import, import completion,
  My Maps and Display are pixel-identical. Get a Map differs only where the approved
  changes apply.
- **Known limitation:** the legacy engine refuses the Northern Zone extract on its
  512 MiB crop-index budget. With Overpass down, legacy Delhi maps therefore wait for
  Overpass. The UI says so, and the kept extract is not downloaded again.

## Issue #90 — Command access evidence and rejection reasons in v3 language (2 December 2026, E90-series)

Parent `5116b847194cab08bf001ca76370a5eda2d8eff2` (`dev`). Operator instruction to start
#90 with approval required before merge; the design below is presented in the PR for that
approval. Evidence: Robolectric native renders with synthetic fixtures (not committed).

| ID | Finding on dev | Change |
|---|---|---|
| E90-01 | Expanding *Evidence & rejection reasons* showed a bordered card nested inside the list surface (double border, hairline directly above the card) | Expanded facts are peer rows of the same `NativeUi.list`; no nested card |
| E90-02 | The block re-split the trust text into label/value pairs, repeating Authority bound, Saved endpoint, Current state and Last verified response that already have rows on the same page, with different wording ("Unknown; current connection is unconfirmed" vs "None for this binding"); "Unenrolled · remote instructions unavailable" was split into a false label/value pair | Each of those facts stays only in its own row (Status, Authenticated contact, Identity, Saved Command address, Last verified response) |
| E90-03 | Only the latest security rejection appeared, as one prose sentence with a raw ISO time including milliseconds; no count, no record detail, Copy or Export | One row per canonical reason (plain title, code, count, latest time as `d MMM · HH:mm UTC`), newest first; tap opens the existing Activity record sheet (reason, explanation, Copy security event ID, Export evidence, Full record). Empty: *Security rejections · None* |
| E90-04 | The last authenticated instruction/result time was embedded in a paragraph with the trust note | *Last authenticated instruction or result* value row; the note is a footer under the group, shown while expanded |
| E90-05 | The collapsed row gave no state | Collapsed row subtitle: *No security rejections* or *n security rejections · latest …*; TalkBack reads Expanded/Collapsed (`NativeUi.expand`) |

Unchanged: rejection recording, reason codes, the 30 s contact rule, enrollment, the
`commandTrustDescription` source used elsewhere, export text and `FLAG_SECURE`. Baselines
re-recorded for `command-access` and `command-access-bottom` only (all six profiles).
Rendered self-review: day-360x800-1.0, night-360x800-1.0, day-360x800-1.5 and
night-800x360-1.0 contact sheets plus the expanded states (empty, verified, contact
unavailable, authentication failed with seven rejections and a long address) and the record
sheet; no audit findings, clipping or overlap. Times in rejection subtitles use non-breaking
spaces so they wrap as one unit. Not verified: physical device, TalkBack on hardware,
emulator capture (Command access is `FLAG_SECURE`).

**Night-mode regression (CI run 46964738977, `night-360x800-1.0` command-access pixels).** Root cause: the screen was captured 174 ms into the 250 ms scroll-indicator fade that the Settings navigation started, so the thumb was ~30% opaque; the CI host blended it as (40,52,58), the recording host as (41,54,59). Only that 8 px column differed; text and geometry matched. Fix: `VisualCapture` draws without scroll indicators. Re-record verified: geometry identical in all six profiles; every changed capture differs only in a <=10 px scroll-indicator column (host-dependent physical-button-event excluded); #90's own geometry changes remain confined to command-access(-bottom).

## Issue #87 — truthful SOS acknowledgement and phone notice (2 December 2026, S87-series)

Parent `5116b847194cab08bf001ca76370a5eda2d8eff2` (`dev`). Wording and layout await
operator approval in the #87 PR (AGENTS.md §6); not merged.

| ID | Surface | Change |
|---|---|---|
| S87-01 | Android SOS card | Step "Delivered to Command" → "Received by Command". "Acknowledged by an operator" completes with `<time UTC> · confirmed by Command` only from an applied `sos_acknowledged` notice; otherwise "Not yet — Command has not reported an operator acknowledgement", "Not shown on this phone — enroll this phone in Command access to receive it" or "Waiting until Command receives the SOS" |
| S87-02 | Android SOS dock | "SOS received · Operator ACK at Command" → "SOS received · awaiting operator ACK" / "SOS received · ACK not shown on phone" (unenrolled) / "SOS acknowledged by an operator" |
| S87-03 | Android Diagnostics/SOS details | SOS health row "Operator ACK · Command only" → "Nothing awaiting Command receipt"; SOS details fact "Operator ACK" shows the time, "Not yet" or "Not available"; Advanced logs SOS lines state the acknowledgement per event |
| S87-04 | Command SOS emergencies | Acknowledged cards add one phone-notice line (waiting / confirmed at HH:MM / not enrolled / app too old / expired / revoked) and a "Phone notice" timeline row; Phone controls history labels "SOS acknowledgement notice" without a Cancel action |

Visual baselines re-recorded in all six profiles; changes confined to
tracking-sos-pending, tracking-urgent-alert(-bottom), sos-details and
advanced-logs(-bottom) (see `visual-baseline/APPROVALS.md`). Captures reviewed.
Not verified: physical device, TalkBack on hardware.

## Issue #91 — SOS trigger success feedback and return to Tracking (2 December 2026)

Parent `5116b847194cab08bf001ca76370a5eda2d8eff2` (`dev`). Operator instruction: "start #91,
stop before merging, ask my approval". Interaction change only; no layout, token or
baseline change.

| ID | Surface | Change |
|---|---|---|
| S91-01 | SOS hold, Volume-Up shortcut | One success path after a new durable local SOS: a dedicated `Vibrator` waveform (220/120/220 ms, alarm usage, independent of the touch-feedback setting; replaces the hold's former completion `LONG_PRESS`) plus return to Tracking home. Operator decision 3 December 2026. The hold-start `VIRTUAL_KEY` tick stays as progress feedback. Coalesced, failed, cancelled, disabled-shortcut and diagnostic-test triggers give neither. Covered in `SosTriggerParityTest` |
| S91-02 | Any destination | Open dialogs (including record sheets) and the keyboard are dismissed; no navigation when already on Tracking; releasing a completed hold after the return is not a tap |
| S91-03 | Screen recreation | Success pending in `TrackingApp` and consumed once by the resumed screen: a save that completes during recreation is delivered to the new screen; resume/recreate never replays it; older than 10 s it is dropped |

Not verified: physical vibration strength and timing on a phone (no device available); Robolectric
records the waveform and attributes passed to the system Vibrator, not tactile output.

## Issue #73 — Android UI polish: Settings groups, Tracking policy, Command access, Advanced logs (23 November 2026, P73-series)

Parent `f08f8c365fe5f28dda2c0b24d1c2b8e3418179fd` (`dev` = `main`). Design authority: the
proposal screenshots attached to [#73](https://github.com/suraj-singh12/gnss-android-tracking/issues/73),
approved by the operator ("Yes approved. Go ahead.").

| ID | Surface | Change |
|---|---|---|
| P73-01 | Settings | Root cause: `NativeUi.menu` gave every row inside a `NativeUi.list` its own bordered rounded surface plus a 1dp gap, so adjacent rows showed double borders. Rows inside a list now draw only their press ripple; the list clips to its rounded outline and its hairline dividers are inset to the row text. Landing rows gain tinted icon tiles |
| P73-02 | Tracking policy | Spinner replaced by a segmented 5 / 10 / 30 / 60 s / Custom `RadioGroup` (same editor, Save bar and validation; inline error under Seconds; large text auto-sizes inside its segment). Storage and one In effect list replace the duplicated Policy details evidence (each fact once; configuration error row only when present) |
| P73-03 | Command access | Status group; Enroll this phone group (steps, phone ID once with Copy, credential); Trust rows that join the status group with Recheck once enrolled; Identity group (each ID once, monospaced, Copy); one Evidence & rejection reasons disclosure; Change access rows only when they apply. `FLAG_SECURE`, parser, review dialog, bind, disable and re-enroll are unchanged |
| P73-04 | Advanced logs | The same bound evidence sources render through `NativeUi.facts` as selectable grouped rows (Attention, Device, GNSS, Storage, Delivery, SOS, Readiness, Battery, Physical keys); upper-case results (DETECTED, MECHANISM UNAVAILABLE) become status pills. Each section header has a 48dp Copy action that copies the whole section from the bound source as plain text (review follow-up, operator-approved 23 Nov 2026). Export text is unchanged |
| P73-05 | Review follow-up | Night step numerals use `on_accent` (dark on the Night accent, white in Day). New sizes are tokens (`icon_tile`, `step_badge`, `segment_inset`, `segment_label_padding`, `segment_text_min`, `segment_text_max_floor`) with unchanged values. `ui-inspect.sh bottom` swipes until the hierarchy stops moving. Tests: `CommandAccessHistoryTest` (previous binding stays historical until the current binding verifies), `AdaptiveSettingsTest` (switch on, sampler fallback → Applied storage "Dense"), `AdvancedLogsCopyTest` |

Not verified: real-device rendering, TalkBack on hardware. Command access was inspected on
the emulator with a local, uncommitted `FLAG_SECURE` bypass that was reverted before commit.

## Issue #68 — operator-approved Android v3 simplified UI (22 November 2026, V3-series)

Parent `b59b08340254f9188f0b4d296ed9dab473acb608` (`integration/combined-upgrades`). Design
authority: [android-v3-simplified-interactive.html](design/approved/android-v3-simplified-interactive.html)
(approved "exactly this design"). Placement is recorded in `ui-preservation-matrix.md`; the
contract in `design-system.md`.

| ID | Surface | Change |
|---|---|---|
| V3-01 | Shell | Large root titles (Tracking / Settings / Diagnostics) replace the app bar brand and Day/Night icon; nested pages show back + title + parent. System / Day / Night in Settings › Appearance (legacy `night` preference migrates); notifications follow it |
| V3-02 | Tracking | One status card (Not tracking / Tracking + one sentence + Start or confirmed Stop), Needs attention row routed to its Settings owner, GNSS list (fix, accuracy, age, battery), Delivery list (Command: Not set up / Not checked yet / Reachable / Unreachable, Waiting on phone, Delivered to Command, Last Command ACK, Sync now only while data waits). Fresh = within two reporting intervals (≥ 30 s) |
| V3-03 | SOS | Active card has three separate checkpoints: saved on phone, delivered to Command, acknowledged by an operator. Dock caption wraps instead of truncating at large text. Hold gesture, engine and cancellation unchanged |
| V3-04 | Settings | Six grouped rows with current values; Party & Command (Save/Cancel only when changed); Command access holds enrollment, review, trust and evidence disclosures; Disable / Re-enroll only after enrollment (`FLAG_SECURE` kept); Tracking policy holds interval (5/10/30/60/Custom 5–86400 in steps of 5), adaptive storage and in-effect details; Emergency has no physical-key test |
| V3-05 | Diagnostics | Health / Activity / Tools. Health: seven rows (GNSS, Storage, Command, Sync, SOS, Device space, Remote control) in the Tracking vocabulary — Command is never "Offline" before a response — plus Saved data & sync (Waiting on phone, Delivered to Command, Unresolved, Last Command ACK, Sync All Now, Retry saved messages, Export evidence); the 0/0 "Queue clear" bar is gone. Activity: All / Instructions / Alerts / SOS chips (48dp, scroll at large text) over the existing record owners, search, filters and detail sheets; alert action "Acknowledge / Stop Alert". Tools: physical-key test, diagnostic ZIP, Advanced logs |
| V3-06 | Routes | Legacy route names (Manage Command access, Policy details, Emergency controls, Saved data & sync, Diagnostic tools, Command Instructions, Phone Alerts, SOS event history) remain aliases of their v3 owners |
| V3-07 | Review fixes | Each Settings Save bar commits only its own page (Party & Command vs Tracking policy); the other page's draft is neither saved nor validated. An undelivered SOS says why (no Command address, delivery paused, delivery rejected) instead of promising automatic retries, and the unblocking Needs attention row stays visible. A delivered SOS card is re-evaluated at its 30-minute deadline and on resume, not only on outbox writes. Covered in `V46RefinementTest`. |
| V3-08 | Emulator follow-up | Fresh install without a Command address says the address is "Required before tracking can start" (Start already required it; wording only). Diagnostics › Tools shows "Export test results" under detected key events. Activity has one "Search activity" field and one "Filters" chip (Applied / Unknown / Rejected-blocked, all on by default) across instructions, alerts and SOS; the "History search & filters" row is gone (its route stays a deep-link alias). Instruction and SOS records open as sheets over Diagnostics and return to the list on Close. The Alerts card shows the newest alert that matches the search and filters (preferring the active one, whose Acknowledge action is only offered while it is shown); Activity search, filters, the Diagnostics segment and the Activity chip survive recreation. Covered in `V46RefinementTest`, `CommandConsoleUiTest`, `V46WorkflowTest`, `UiNavigationVisualTest`, `VisualRegressionTest`; baselines re-recorded after reviewing all six profiles. |
| V3-09 | Margins and copy (#78) | 12dp gap below the Settings title and below the Diagnostics segmented control; redundant Health heading removed. Loose explanatory captions, footers and Settings row subtitles removed or shortened; Tracking status line is short ("Every 10 s", "Saving on phone · Command unreachable") and hidden when idle; Party & Command hides the idle "Local changes only" placeholder. Baselines re-recorded after reviewing all six profiles. |
| V3-10 | Tracking home (#78, operator-approved mock-up) | Needs attention moves above the status card as one warning-tinted row; GNSS and Delivery lists become Position tiles (Fix, Accuracy, Last fix, Battery; `NativeUi.tile`) and one Delivery card (Command status, On phone → Delivered counts, one short ACK line, Sync now only while data waits). Same owners and values; no new state. Baselines re-recorded after reviewing all six profiles. |

Tests: route/ownership and wording assertions moved to the v3 owners
(`NativeScreenTestSupport`, V46/visual/dialog suites); `VisualRegressionTest` covers the v3
screen list and a `review-authorization` dialog (Disable / Re-enroll captured with an
enrollment present). Baselines re-recorded only after reviewing the captures; hashes and
reason in `visual-baseline/APPROVALS.md`. Device space is pinned to a test-only 28 GB free value
(`MainActivity.freeSpaceForTests`) so the Diagnostics/Saved data pixel digests do not follow
the host disk; that re-record changed pixel digests only, not geometry.

Not verified: real-device rendering, TalkBack on hardware, physical volume keys and real
Command reachability on a LAN. Command access captures are black by design (`FLAG_SECURE`).

## Issue #66 — Command V5.14 production workspace (22 November 2026)

Design authority: `docs/design/approved/command-v5.14-interactive.html` (SHA-256 `5594847d65a10dabd066941930fae5fbe01aa007a71407b0f1d2127298faec81`). The production UI follows its geometry, tokens and interaction semantics. Every control drives existing Command state. `docs/ui-preservation-matrix.md` maps each control to its owner.

### Findings fixed during review

| Finding | Fix |
|---|---|
| The playback context block sat over the wrapped map toolbar at narrow widths and blocked zoom | The block starts below the measured toolbar height. It ignores pointer events except on its children. |
| The SOS toast covered the panel toggles and the first rows of a drawer | The toast sits below the map tools on desktop. With drawers (≤1190 px) it sits just above the bottom rail. |
| `--command-dock-top` was 0 while the rail was hidden, so anchored elements were placed off-screen | A hidden dock falls back to the viewport height. |
| The playback More menu overflowed the timeline by 2 px at 430 px | Timeline children can shrink. Gap and padding are reduced at ≤520 px. |
| Follow Original overlapped the recording name at 1280 px (legacy absolute centring) | Follow Original stays in flex flow. The name is ellipsised and hidden at ≤600 px. |
| Both panels stayed closed after resizing from drawer layout back to desktop | Leaving drawer mode restores the columns that drawer mode closed. |
| The SOS summary was red when nothing was pending | Danger colour applies only while acknowledgement is pending. |
| The amber “last fix” chip failed AA contrast (axe) | The chip uses `--amber-text` (`#7a5216` Day). |
| The prototype Day secondary text `#6d7d80` (and `#61747A`) fails 4.5:1 on the washes | Day keeps Command's existing `#596970`. |
| Recorded browser acceptance: Cancel in Start Recording and Save snapshot was styled as a 36 px icon close button, clipped to “Canc” and overlapped by the next action | Only heading close buttons are icon-sized; footer Cancel is a normal text button. |
| At 390 px, About (560 px) and Start Recording (480 px) extended off-screen, hiding Close and Start | Dialogs are capped at the viewport width minus 24 px. |
| After saving a stopped recording, the save receipt covered Discard while the notice still said the evidence was unsaved | Notice and receipt stack in one container; the notice changes to “Snapshot saved. The stopped recording stays retained until discarded.” |
| At ≤800 px, Speed and More were clipped and timeline text overlapped the seek bar | The timeline wraps; the seek bar takes its own row. |
| In Travel Back at narrow widths, Capture range & diagnostics covered Zoom in | The panel is part of the playback context block, below the measured map tools. |

### Later rounds (merged in PR #67 at `add036a`, merge `54b4845`)

- **Prototype parity:** Records, Tools, Maps & Layers, Map layers, SOS and Phone controls became centred V5.14 windows; compact party cards; utility-menu groups; Start recording choice cards; Phone controls Recipients / Instruction / Enrollment / Results; Travel Back Capture range window.
- **Polish:** Capture range opens on entry with date picker + 24-hour time and inline validation; shorter status text; 16 px narrow-window padding.
- **History and Recording facts:** redesigned as structured read-only sheets (summary, row sections, folded raw data); one facts sheet for live, saved and Travel Back.
- **Get a Map:** labelled empty / failed / geometry preview states instead of a blank SVG. **Day/Night:** SVG crescent facing north-east. A CSP-blocked inline style on `#map-coverage-status` moved to CSS.
- **Review fixes:** terrain off clears every product; saved frames keep recorded track/label visibility; only authenticated success counts as Applied; Capture range Cancel restores values; calendar month arrows keep the picker open; Travel Back Excluded ignores accepted decisions; History tags only non-accepted decisions; presentation evidence is not claimed confirmed after Pause/Stop.

### Verification (local, Linux)

- `command`: `go test -race ./...` and `go vet ./...` pass. `test-tools`: `go test -race ./...` and `go vet ./...` pass.
- Browser suites pass against a real Command binary and SQLite: `command-v514-workspace` (new), `ui-dashboard`, `sos-dashboard`, `recording-foundation`, `recording-playback`, `travel-back`, `playback-clips`, `control-ui`, `history-dashboard`, `map-download-ui`, `map-radius-ui`, `map-acquisition-deterministic`, `windows-stability`, `sync-capacity`, `map-test`, `sos-alarm-test`, `terrain-test` and `issue59-layout`.
- The new suite covers:
  - geometry (58 px header, 242/270 px columns), the mode menu, keyboard navigation and focus
  - an open menu staying open during live refresh, party search and filters, and Details updates
  - panel collapse and restore, and Day/Night persistence
  - seven viewports in Day and Night, with menu bounds, control reachability and no document overflow
  - the recording lifecycle (start/cancel, start, pause, resume, stop) and keeping unsaved stopped evidence
  - provider failure, the SOS sound switch, and axe WCAG 2.1 AA with zero violations
  - dialog bounds at every viewport, unclipped dialog Cancel actions, and the save receipt staying clear of Discard
- `travel-back` asserts that zoom, Layers, Speed and Exit stay reachable at 390, 960 and 1440 px.

### Not verified

- `dem-offline-acceptance` needs a live terrain provider and operator transfer approval. It was not run locally.
- Native macOS and Windows runtime behaviour is not proven by Linux browser runs or cross-builds.
- Physical SOS speaker output was not tested.
- CI `dem-provider` failed at the merged head because Overpass and Geofabrik refused connections and regional files exceed the 30 MB CI transfer budget; offline map acceptance passed.

## Issue #39 — operator-approved focused polish (21 November 2026, P2-series)

Continues draft PR #65 from verified head `2a2be2efc01215e92b5570b310e1730fccbd4d55`.
Scope approved by the operator task; everything else keeps V4.6. Before/after sheets:
[polish-2/](https://github.com/suraj-singh12/gnss-android-tracking/tree/v1.0.0/docs/evidence/issue-39/v46/polish-2/) (before = `2a2be2e` render, after = this source).

| ID | Surface | Finding | Fix |
|---|---|---|---|
| P2-01 | SOS dock (all destinations, both themes, landscape) | The "horizontal line" under the SOS button was the hold-progress `ProgressBar` track (3dp), not a divider or border | Progress owner kept for `SosHoldGesture` but not drawn; progress now fills the button from the start edge (V4.6 `.sos-progress`, `sos_progress` colour). Hold duration, cancellation, accessibility action and engine unchanged; `V46RefinementTest.sosDockHasNoSeparateTrack…` |
| P2-02 | All inputs and selectors | Fields looked oversized | Shared `NativeUi.input`/`selector`: 44dp visual outline inside the 48dp touch target (`field_outline_inset`), 9dp radius, 14sp `Input` role, 12/8dp padding, 1.5dp focus stroke, 3dp label gap (`formField`); padding re-applied after the background (fixed a text-flush-left defect found during review) |
| P2-03 | Command access | UUIDs used a monospace code face; caption/label roles mixed | UUIDs/IDs in standard sans (`Value`/`Meta`), selectable and wrapping; read-only captions `Section`, editable credential label `FieldLabel`. Same for Instruction and SOS IDs |
| P2-04 | Command access | Redundant "Authenticated contact" row | Removed; state stays in CommandControl and on Manage access & trust |
| P2-05 | Command access | Inert "Disabled" button while remote control is disabled | Hidden; the enrollment status row already says Disabled. Disable/enable and confirmations unchanged |
| P2-06 | Tracking policy | Duplicate interval editor and Save policy | Screen is Adaptive storage switch (persists immediately via `requestAdaptive`) + Policy details. Interval is edited only in Party & Command; canonical draft and save path unchanged |
| P2-07 | Command Instructions | Card around a list plus card-like action | One bordered list with status pills (applied teal, rejected amber, unknown neutral), export below, Advanced row; quiet empty state |
| P2-08 | History search | Separate bordered button rows | Same list/pill grammar; per-row Acknowledge kept inside the list |
| P2-09 | Instruction details | Floating pill above the card, duplicated Type fact, stacked actions, raw full record | Header (type + pill) inside the summary, Copy/Export paired, Full record as quiet disclosure into a readable card |
| P2-10 | Phone Alerts | "Retained history" shown amber; one combined sentence | Tones only for meaning (ACK pending/Blocked amber, Acknowledged teal, History/None neutral); separate Output / Recipient ACK / Command custody facts; primary button only while action is needed |
| P2-11 | Fact rows (all) | Values wrapped early at 50% width | Label wraps content, value takes the rest |
| P2-12 | Settings copy | Tracking policy subtitles still mentioned reporting | "Adaptive storage and policy details" / "Local adaptive storage" |

Tests changed with the scope: interval workflow tests moved from Tracking policy to Party &
Command (`V46WorkflowTest`); instruction-row lookups no longer assume `Button`; enrollment
contact states are checked on Manage access & trust, comparing selectable text by content.
Baselines re-recorded for P2-01…P2-12; hashes and reason in `visual-baseline/APPROVALS.md`.

## Issue #39 — operator-approved V4.6 refinement (20 November 2026, R-series)

Continues draft PR #65 from verified head `91ff2ceda2865f26109e6eee9f6f3e9fec2caf60`
(base `integration/combined-upgrades` `9547985e…`). The operator's task explicitly approved
the changes below; everything else keeps the approved V4.6 design. Before/after sheets:
[refinement/](https://github.com/suraj-singh12/gnss-android-tracking/tree/v1.0.0/docs/evidence/issue-39/v46/refinement/) (before = CI render of `91ff2ce`, after =
this source; same deterministic fixtures).

### SOS "Wi-Fi unavailable" — root cause

Flow: hold gesture → `SosEngine.activate` saves the SOS row in Room (`SOS saved on phone`)
→ `Sender` sends it first. When no Wi-Fi network is available the transport throws
`WifiUnavailable("Wi-Fi unavailable")`; `nativeFailure` → `Repository.fail` schedules a
retry for the same row and writes the message to `Installation.operationalError`. Tracking
showed `operationalError` as a red error banner, so a **durably saved, retrying** SOS looked
like a failure. The message describes a Wi-Fi network check, not Command reachability.

Fix (presentation only; engine, Room, sender retry and ACK semantics unchanged): in V4.6 a
retryable `operationalError` is not shown on Tracking unless the receiver is paused or rows
are quarantined (real problems still show). The dock keeps "SOS pending · N awaiting
receipt" and the original event ID; the Command pill shows offline. `sosDescription` no
longer presents unknown health as a Wi-Fi fact. "SOS NOT SAVED" for persistence failure
is unchanged. Covered by `V46RefinementTest.savedSosWithFailedDeliveryStaysPending…`.

### Changes ledger

| ID | Surface | Change |
|---|---|---|
| R-01 | Tracking | Removed "Observations retained until received", the offline sentence and the explanatory note. |
| R-02 | Tracking | Persistent Command online/offline icon pill (`ic_command`, teal/amber) driven only by `Sender.commandReachable == true`; Wi-Fi never sets it. Diagnostics Command row uses the same words. |
| R-03 | Tracking / SOS | Retryable delivery errors no longer shown as red failure (root cause above). |
| R-04 | Party & Command | Uses the shared `intervalPicker` (same selector as Tracking policy); shared `Input` type role (13.5sp) for all fields and selectors. |
| R-05 | Command access | Placeholder identities no longer monospace; tokens/roles throughout. |
| R-06 | Manage access & trust | Identity & verification details inlined (same bound sources, paired copy actions, one More-evidence disclosure); separate route retired; app-bar title matches its entry row; shorter contact copy. `FLAG_SECURE` unchanged. |
| R-07 | Field readiness | One status list (Precise location, GPS, Notifications, Battery Saver, Background activity); a resolving action only where a requirement needs one; one short OEM note. Permission dialog list removed; same OS actions. |
| R-08 | Tracking policy | Two adaptive notes replaced by one line. Switch and owner unchanged. |
| R-09 | Saved data & sync | Single recovery destination: counts, unresolved, last message ACK, saved-GNSS sync progress, Sync All Now, confirmed Retry, export. Transfer recovery and Storage health retired. |
| R-10 | Diagnostics | GNSS details and Command contact retired; retired routes restored from old state map to their owners. |
| R-11 | Diagnostic tools | Physical-key test card with status pill; results appear only after a real Activity key event; Diagnostic export card with one action and coloured success/failure feedback. |
| R-12 | Visual QA | Self-test per audit rule; radius checks traverse ripple/state-list/inset/layer drawables; `safeArea` rule; exact pixel digests per capture; `APPROVALS.md` + `VisualBaselineApprovalTest`; emulator tour waits for settled, non-loading content and verifies stability across capture. |

Baseline change reason: all six profiles re-recorded for R-01…R-11 (approved scope) and
the new pixel digests; hashes recorded in `visual-baseline/APPROVALS.md`.

### Verification (local)

- Full `testDebugUnitTest`: **326 tests, 0 failures, 0 errors, 36 skipped** (bridge
  methods skipped in the ordinary run). Visual suite: 6 profiles, 242 captures, 0 audit
  findings, 0 geometry/pixel differences.
- Real Android→Command bridge (`test-tools/integration/run.sh`): **36/36 passed, 0 skips**.
- Lint: 0 errors, 130 warnings, identical to the `91ff2ce` baseline (the 4 `GradleDependency`
  notices are newly published versions; no dependency changed).
- Two earlier full runs aborted with a JVM SIGSEGV inside Robolectric's native
  `ImageDecoder` while `NotificationVisualTest` decoded an icon (`hs_err` frame
  `__memmove_avx512_unaligned_erms`). It did not reproduce in isolated reruns or the final
  full run. It is a test-runtime crash, not an app failure; reported here rather than hidden.

### Not verified

Physical device: real Wi-Fi loss/recovery with a live Command, OEM battery screens,
TalkBack/Switch Access, real IME, physical volume keys, notification and audio behaviour.

## Issue #39 — Android UI process and production polish (20 November 2026)

Continues draft [PR #65](https://github.com/suraj-singh12/gnss-android-tracking/pull/65) on
`devX/issue-39-android-settings-diagnostics`. Starting head
`5966bbddde45161a46a3c4207e3e6fe7f4af5ec5` (verified as the remote branch head; PR base
`integration/combined-upgrades`). Scope: operator instruction to fix the UI development
process and polish the existing approved V4.6 app without redesign or behaviour change.
The process is now documented in [android/UI-DEVELOPMENT.md](../android/UI-DEVELOPMENT.md);
the 15 rules are preserved in [design-system.md](design-system.md). The 41 findings and
their dispositions below are unchanged.

### Process delivered

- **Centralized styling:** `res/values/dimens.xml` (spacing, layout, radii, stroke,
  controls, icons, type scale), semantic colour additions (`disabled_*`, approved
  `stop_*`), `TextRole` type roles and expanded `NativeUi` components (`shape`,
  `section`, `iconButton`, `switchRow`, `selectorAdapter`, `equalHeights`,
  `collapsingLabel`, `dialogListAdapter`). Legacy `styleSecondary`/`styleQuiet` and
  the size-based `label` overload now delegate to the shared system.
- **Visual regression:** `VisualRegressionTest` (6 profiles, 278 captures per run, 10
  dialogs, keyboard and system-inset states), `VisualAudit` rules with a self-test, and
  approved geometry baselines in `app/src/test/resources/visual-baseline/`.
- **Live inspection:** `android/tools/ui-inspect.sh` (adb navigation by label,
  screencap, UI Automator bounds, font/display/appearance switching, full tour) and the
  CI `android-emulator-ui` job that captures the exact-SHA APK on an API 34 emulator.

### Findings and fixes ledger (P-series)

Found by rendering the starting head (Robolectric native, 360×800, Day) and by the new
audit. "Audit" marks findings the automated rules detected. Baseline evidence:
[before/after sheets](https://github.com/suraj-singh12/gnss-android-tracking/tree/v1.0.0/docs/evidence/issue-39/v46/ui-system/) (before = `5966bbd` 1× render;
after = this work, 2× render scaled; fixture values differ).

| ID | Surface | Defect | Fix |
|---|---|---|---|
| P-01 | All nested pages | App-bar Back drawn as a bordered card; V4.6 `.iconbtn.flat` is borderless | Shared borderless 48dp `iconButton` |
| P-02 | Tracking hero | "Tracking active" indented ~10dp: legacy refresh re-applied pill padding | Legacy pill skipped in V4.6; hero title flush with card content |
| P-03 | Tracking cards | Card headings 15/12/12sp | V4.6 `.cardhead` 14sp `Heading` |
| P-04 | Pills everywhere | 1dp border, 14dp radius; V4.6 `.status` has none | Borderless full pill (finding 06 concerned border-width consistency; the border is now removed per V4.6 CSS) |
| P-05 | All buttons | Filled primary drew a light outline; 12sp regular labels | Outline = fill; `Button` role 13sp medium, 16dp padding |
| P-06 | History rows, pagination | Legacy 8dp-radius buttons with a different border (Audit: radius-token) | Shared action styles |
| P-07 | Tracking policy | Blank gaps around Adaptive storage (empty feedback + legacy padding) | Collapsing feedback, zero legacy padding, shared switch row |
| P-08 | Selectors | Field 16sp vs inputs 14sp; Instruction-filter captions/popups framework sizes (Audit: type-token) | Shared selector item (Body) and `FieldLabel` captions |
| P-09 | Command access | Credential hint/text monospace (password input type) | Inputs always sans |
| P-10 | Switches | Three different label treatments | Shared `switchRow` |
| P-11 | Manage/Command access | Empty error TextViews took a line (13dp offset) | `collapsingLabel` |
| P-12 | Diagnostics health | Borderless 12dp list unlike every other list | Shared bordered list, peer-only dividers, 14dp row inset |
| P-13 | GNSS details | First row used a different grammar than the facts below | Shared `fact` |
| P-14 | SOS history, SOS details, Instruction details, Instruction filters | In-page "‹ parent" link + 22sp title duplicated the app bar; SOS history named the superseded parent "Diagnostic tools" (Audit: duplicate-header) | Hidden in V4.6; app bar owns Back/title |
| P-15 | History search rows | Chevron inline after the text, 14sp single style | Navigation-row grammar: bold title, muted time, trailing chevron |
| P-16 | Instruction details | Status pill stretched full width; acknowledged shown amber | Hugging pill; teal when the outcome group is applied |
| P-17 | Transfer recovery | Content floated on the page while its parent uses cards | Card |
| P-18 | Command Instructions | Rows double-inset inside their card | Rows align with the card content edge |
| P-19 | Dialogs | 16sp message, filled actions flush with the bottom edge, OK 41dp wide (Audit: touch-target), Discard edits shown as affirmative green, Night Stop Tracking confirm differed from the approved Stop, readiness list 16sp, filter link misaligned | 14sp body, 12dp bottom inset, 64dp min width, caution Discard edits, approved Stop in both, Body list rows, aligned link |
| P-20 | Party & Command, Command access, Physical test | Peer actions of different heights at 1.5×; Save escaped its row (Audit: row-mismatch, escapes-parent) | `equalHeights` |
| P-21 | Tracking urgent alert | 2dp padding; label and button against the edges | 12dp padding, spacing, shared filled emergency action |
| P-22 | SOS dock | Dock bordered 16dp, SOS button outlined; V4.6 `.sosbox` 12dp/`.sos-button` border 0 | Tokens; gesture/progress/IDs untouched |
| P-23 | Navigation | Selected tab had a bordered 12dp wash; V4.6 borderless 10dp | Fixed |
| P-24 | Landscape | Full stacked SOS dock consumed the short viewport; design-system specifies a compact landscape footer | Caption beside the same button; tighter footer padding (see limitations) |
| P-25 | Physical-button log | 14sp proportional text in a bordered box | Wash surface, `Mono` |
| P-26 | Evidence cards | Later panels started with an extra 10dp gap | First item flush with card padding |
| P-27 | Tracking banners | 13sp off-scale text | `Value` role |
| P-28 | System navigation bar (Day) | Found on the CI emulator: a dark `#24343B` bar under the light navigation surface | API 27+ uses `surface` with dark icons in Day; Night uses `surface`; API 26 Day keeps the dark bar (no dark-icon support) |
| P-29 | Visual suite (process) | CI found one geometry difference: the random phone UUID wrapped differently at 1.3× on the identity page | Fixed test-only UUID fixture; only `night-360x640-1.3` identity geometry re-recorded |

Rejected/unchanged: the dock's progress track under the SOS button (protected hold
feedback), two filled teal actions on stopped Tracking (approved V4.6 hierarchy), the
Night disabled-surface tone (readable 6:1), the appearance control.

### Verification at `0f62ee1a11e6c3b6f00049e057466c1ce892579a`

The same command also passed at the first push, `1fcd145`; its CI run then found
P-29, which this source fixes. Results below are from the final local run on the
`0f62ee1` source tree.

From `android/` with Temurin 17.0.21.1, SDK 35, Build Tools 35.0.0, Gradle 8.11.1:
`./gradlew testDebugUnitTest lintDebug assembleDebug --continue --console=plain` —
**BUILD SUCCESSFUL**; JUnit **307 tests, 0 failures, 0 errors, 36 bridge-dependent
skips** (skips are not passes). The run includes `VisualRegressionTest` in compare mode
(all six profiles: zero audit findings, zero geometry differences, so the baseline
reproduced: 278 captures) and `VisualAuditSelfTest`. Lint: **0 errors, 130 warnings**
versus 127 at `8c5fb38`: +4 `GradleDependency` (newer Room/test-core releases are now
published; no dependency changed) and −1 `SetTextI18n`. No warning is introduced by
this work. Debug APK built from exactly `0f62ee1`: 3,714,955 bytes, SHA-256
`1f067d0f6f219e6f7bf2c5976ea98fe18994decbea00f8030eaf8b5db2ac9183`, APK Signature
Scheme v2 debug signature verified with `apksigner`, source revision found in DEX. The
CI `GNSS-Tracker-Android-debug` artifact for the PR head is the downloadable copy; a
debug build is not a release.

Test change: `SettingsDiagnosticsTest` now lets the recreated Activity's asynchronous
Room state settle before pressing Cancel (it previously relied on that emission
landing inside Robolectric's recreate idle). Assertions are unchanged.

The real Android-to-Command bridge was not re-run; Room, Sender, services, SOS
hold/engine, CommandControl, alerts and notifications are unchanged by this work.

### Remaining limitations and unverified items

- Renders are Robolectric native View/Skia, not physical devices. The CI emulator job
  (API 34 `sdk_gphone64_x86_64`, 1080×2400 at 420 dpi) captured 68 real-runtime
  screens at `1fcd145` in Day/Night × 1.0/1.5 and they were inspected; Command access
  captures are blank by design (`FLAG_SECURE`). Neither replaces DEVICE-ACCEPTANCE.md.
- Landscape and keyboard-open layouts on short phones keep a small content viewport
  because the SOS dock and navigation stay visible by design. Changing that structure
  needs an operator decision.
- Not automated: open Spinner popups, real IME windows, OS permission/document picker
  screens, toasts, TalkBack/Switch Access, OEM fonts and cutouts, physical keys.

## Issue #39 — final V4.6 visual refinement (9 November 2026)

This section supersedes earlier visual acceptance only where noted. Historical test
results below remain tied to their original revisions. Existing draft [PR #65](https://github.com/suraj-singh12/gnss-android-tracking/pull/65)
continues on `devX/issue-39-android-settings-diagnostics`; no new issue or branch.

### Review inputs and scope

- Starting head `9fae07dae4b9e5a0bac15c318c7254a262c044bd`; current PR base
  `9547985efd84c7229025b0b1c56812099589dc6b` (`integration/combined-upgrades`).
  GitHub API verified both; local remote refs were stale. Shell fetch/`gh auth status`
  failed because the environment's GitHub credential was invalid; the connected
  GitHub API is the authenticated delivery fallback. No force push is authorized.
- Binding [V4.6 HTML at 8d95eafe](https://github.com/suraj-singh12/gnss-android-tracking/blob/8d95eafe6fdcd1423027194ea128ae7a8b91236d/docs/design/approved/android-v4.6-interactive.html),
  Issue #39 decisions, canonical `AGENTS.md` (matching blob
  `d70594cdf70e63e114bef797983e9a2300dbc50e`), existing design system/preservation
  matrix, Android component guidance and the **15 rules / 52 corrections** in
  unmerged draft PR #64 at `376687fec8f593ce7cb12ae191887fc47f277f5c`.
  PR #64 is a reference, not integrated runtime code; V4.7 is not used.
- Operator-provided **32-page screenshot PDF**, `Image to PDF 20261109 21.31.15.pdf`,
  reviewed as four eight-page contact sheets plus enlarged affected pages.
  PDF SHA-256: `160fd91f6dbb71b61d4213c911d1d9dd81e6e65c449277f8f48bfe927a9b8a51`.
  Screenshots are visual inputs with no established binary/source provenance.
- [Original independent findings 01–41, verbatim](https://github.com/suraj-singh12/gnss-android-tracking/issues/39#issuecomment-6745608276)
  remain preserved in the source comment. Its recommendations are hypotheses,
  not additional approvals; the numbered dispositions below preserve every item.
- Existing source-matched native evidence in [`docs/evidence/issue-39/v46/`](https://github.com/suraj-singh12/gnss-android-tracking/tree/v1.0.0/docs/evidence/issue-39/v46/) is
  historical baseline evidence. New captures are actual Android native Views/Skia
  under Robolectric, **not** a browser prototype or physical-device screenshots.

### Original 41 findings — complete disposition

`Fixed` includes a corrected shared cause; rejected recommendations are stated
explicitly. `Already correct` means inspected/reproduced native behavior disagrees
with the screenshot-only diagnosis. No missing data is replaced by illustrative values.

| ID | PDF page(s) / subject | Disposition | Evidence / bounded correction |
|---|---|---|---|
| 01 | 01–32 SOS/footer | Already correct for reported bottom clipping; shared inset hardening | Weighted ScrollView ends above separate dock/nav. Progress track below button is not clipped artwork. Root now also respects side/cutout and IME insets; no duplicate footer-height padding. V46PolishTest/native profiles. |
| 02 | 01 Tracking caption | Already correct | Complete source sentence has no maxLines/ellipsis; page 02 reveals its end. Scroll-end geometry verified. |
| 03 | 04 Appearance | Fixed | Both glyphs replaced by one balanced 20–22dp half-shaded native vector in the existing 48dp target. Correct action descriptions/persisted toggle retained. |
| 04 | 03 Stop Tracking | Fixed icon alignment; approved fill retained | Icon and label measured/centred together. Solid-red proposal rejected under explicit operator instruction and correction 43. |
| 05 | 04 Night Stop | Intentional and approved | Same pale-red treatment in both themes (correction 44). Text #8C3449 / #F9E9ED = **6.6259:1**; fill / Night surface #1C2C33 = **12.2861:1**. Low-contrast premise is false. |
| 06 | 01–04 status borders | Already correct | Shared pill/surface uses the same 1dp semantic `line` token in both themes; PDF scale is not border-width evidence. |
| 07 | 01 Sync Now | Fixed | Two-line retained caption keeps stable height and centres its actual text vertically alongside the action. |
| 08 | 02 error spacing | Already correct | Error belongs to the same scrolling content/gutters; natural viewport remainder is not an extra card margin. No fixed-position banner added. |
| 09 | 05 Settings whitespace | Intentional and approved | Short Settings list stays short; no filler/help card added. |
| 10 | 06 Cancel/Save proportions | Fixed shared spacing; ratio claim not reproduced | Existing equal weights retained, explicit peer gap and consistent minimum sizing. Primary Save remains distinct. |
| 11 | 06 restored-draft feedback | Fixed | Shared quiet, readable feedback typography/spacing/live-region; no gratuitous colorful banner or auto-dismissal of useful state. |
| 12 | 07 readiness whitespace | Intentional and approved | No invented paragraph or stretched card. |
| 13 | 07 readiness Review | Fixed | Review/Saver warning uses semantic caution ink; unchanged actual readiness source/actions. |
| 14 | 13 readiness dialog gap | Already correct native containment; shared typography refined | Standard native list/action geometry retained; shared action styles avoid uppercase/oversized actions. No reduced touch targets. |
| 15 | 13 dialog title | Fixed | Shared 18sp medium title and sentence-case compact actions. Confirmation listeners unchanged. |
| 16 | 08 reporting selector | Fixed | Shared outline down-chevron vector with deliberate end inset and semantic resource stroke surviving native background-tint clearing in Night; actual Spinner choices unchanged. |
| 17 | 08 policy spacing | Fixed | Adaptive row gap reduced to shared compact rhythm; no policy behavior change. |
| 18 | 08 adaptive hierarchy | Fixed | 13sp emphasized control label; 11sp muted actual policy status. |
| 19 | 09 policy details | Fixed | Shared read-only fact cards retain requested/effective/local values, revisions, unknowns and evidence; duplicate inner back/title removed. |
| 20 | 10 Disable remote control | Fixed | Restrained caution surface/ink, protected confirmation retained. |
| 21 | 11 identities | Fixed | Shared label/value presentation, selectable wrapping IDs/address, all verification evidence retained. |
| 22 | 11–12 disabled Copy | Fixed | Shared stateful surface plus readable muted text; blanket 38% alpha rejected as unnecessarily illegible. |
| 23 | 12 last Identity control | Already correct | Partially scrolled row can scroll fully into view; final-content bounds tested. No per-page spacing hack. |
| 24 | 15 Diagnostics icons | Fixed | Consistent 22dp native outline artwork; semantic health state and single accessibility node preserved. |
| 25 | 15 SOS history row | Already correct | Initial viewport cut is expected scrolling; page 16 reveals remaining content. Native end bounds tested. |
| 26 | 17 instruction empty state | Fixed | Modest emphasized empty label; no decorative/fictional content. |
| 27 | 18,21 history search | Fixed | Existing native rounded outlined input utility; query, focus, keyboard and saved-search owners unchanged. |
| 28 | 19,22 filter actions | Fixed | Apply filters primary, Cancel quiet, Canonical categories subordinate inside content, all sentence case. Existing category destination reused. |
| 29 | 19,22 filter switches | Fixed | Shared padded, bounded custom content; three 48dp switch rows. Apply/Cancel transaction preserved. |
| 30 | 23 canonical selectors | Fixed | Same down-chevron utility as reporting; right-chevron reserved for navigation. |
| 31 | 24 missing saved-data counts | Fixed | Root cause: value retained zero-width weighted row params when reparented vertically. Shared metric resets explicit width; actual Room pending/durable-ACK values visible. No fabricated zero. |
| 32 | 26 Storage health dump | Fixed | Shared grouped fact cards retain every metric/reason/explanation and live binding; redundant title/back removed. |
| 33 | 27 saved-sync heading | Fixed | Medium 13sp heading and 11.5sp actual progress; no change to ACK/pending semantics. |
| 34 | 27 unresolved count | Fixed | Existing count and durable-ACK evidence grouped with consistent card padding. |
| 35 | 28 GNSS whitespace | Intentional and approved | Do not pad out a short, useful original-location screen. |
| 36 | 29 Command contact | Fixed | Shared fact hierarchy; receipt label/value uses same row grammar, no duplicated inline label. |
| 37 | 30 disabled Stop Test | Fixed | Same readable shared disabled surface as Copy; actual armed state/controller unchanged. |
| 38 | 31 export cancellation | Fixed | Shared quiet feedback presentation; retained truthful cancellation, no new banner or success. |
| 39 | 32 Advanced logs | Fixed | Selectable wrapping monospace technical content in bounded scrolling surfaces; all existing evidence retained, duplicate title/back removed. Native selection provides Copy, no duplicate export authority. |
| 40 | 04 Night brand | Already correct | Existing shared brand surface already has semantic 1dp outline and Night colors; no decorative shadow added. |
| 41 | 15 SOS history subtitle | Already correct | Duplicate of 25; full row accessible by scrolling, verified through shared viewport geometry. |

Additional small refinements: Identity retains one existing More evidence disclosure
for detailed trust evidence instead of also repeating it unconditionally; its live
source and rejection reasons remain available. Compact empty observed-event viewport (real evidence
still uses the retained bound); matching shared navigation artwork; consistent fact
labels/values. No synthetic physical-key observations or filler content were added.

### Verification and limitations

Final full verification source: `8c5fb38e6fdd004ff21bc202b4b6da17f15a2f9e`.
The final command and artifact summary are in
[`polish-verification.json`](https://github.com/suraj-singh12/gnss-android-tracking/blob/v1.0.0/docs/evidence/issue-39/v46/polish-verification.json), with
raw [test XML](https://github.com/suraj-singh12/gnss-android-tracking/blob/v1.0.0/docs/evidence/issue-39/v46/polish-test-results.zip),
[Android log](https://github.com/suraj-singh12/gnss-android-tracking/blob/v1.0.0/docs/evidence/issue-39/v46/polish-android.log.gz) and
[lint XML](https://github.com/suraj-singh12/gnss-android-tracking/blob/v1.0.0/docs/evidence/issue-39/v46/polish-lint.xml.gz).

Executed from `android/` at that exact commit:

```sh
GNSS_SCREENSHOT_DIR=/workspace/scratch/gnss-ui-polish/final-8c5fb38 \
  ./gradlew testDebugUnitTest lintDebug assembleDebug --continue --max-workers=2 --console=plain
```

**BUILD SUCCESSFUL, 17m28s.** JUnit XML: **300 cases, 264 passed, 36 bridge-dependent
skipped, zero failures/errors**. Lint: **zero errors/fatals, 127 warnings** (warnings
remain visible in the archived report). Debug APK **3,628,706 bytes**, SHA-256
`1286a3733158068aad48917edd1a14ec3c6ac8e801d1a16a909589cf98af9bb3`;
source SHA found in DEX. Debug signing verified with `apksigner` (v2), not a release.

**1,026 native captures** generated; **14 final + 5 explicitly historical images**
retained. Reviewed the three roots and all retained destinations/dialogs in Day/Night,
360/390/480dp portraits at 1×/1.5×, 800×360 at 1× and 960×480 at 1.5×, including
lower scroll positions. Shared synthetic system/side/IME-inset and scroll-end tests,
short filter-dialog containment, real Room metric visibility, selectable URL/UUID/
unknown evidence, retained trust disclosure, native selector raster contrast, form/
filter cancellation, navigation/restoration and the existing safety/lifecycle
regressions executed. Native captures/fixtures do not establish physical operation.
The final visual review found no remaining confirmed defect in the inspected native
states. Expanded system-selector popups and actual IME windows were not separately
captured; they remain part of device acceptance, alongside the physical checks below.


Verification distinctions and development history:

- Existing toolchain repair was reused: Temurin **17.0.21+9**, SDK **35**, Build Tools
  **35.0.0**, pinned Gradle **8.11.1** and official Go **1.24.7**. Java proxy and
  system CA settings were retained. No TLS/checksum bypass, wrapper/dependency change
  or new presentation framework. See the original environment-repair section below.
- Initial working-tree compile/render probes failed during implementation (presenter
  reparenting and test assumptions about GNSS versus status counts, scrolled coordinate
  frames and selectable CharSequence equality). They were corrected; preliminary
  renders are not treated as final-source acceptance.
- Full run at `0ee75ef8ba21234a50dab0a3f67c1c3e47190f4b`: **299 cases, 261 passed,
  36 bridge skips, 2 failed** ([log](https://github.com/suraj-singh12/gnss-android-tracking/blob/v1.0.0/docs/evidence/issue-39/v46/polish-0ee-failed.log.gz)).
  An obsolete moon/sun-text assertion was replaced by stronger vector/action/bounds
  assertions; a visual test's fixed short settle was replaced by a bounded wait for
  the real asynchronously rendered Room alert action. No operation/assertion was
  bypassed. The 10 disclosure/settings/enrollment checks also passed before the
  final freeze. An environment restart interrupted a subsequent scoped run; its
  partial captures are **not** a pass.
- Full run at `14c4d69c82cfabe47df5258cc56d27281c759e79`: **299 cases, 263 passed,
  36 bridge skips, zero failures/errors; lint zero errors, 127 warnings; APK built**
  ([log](https://github.com/suraj-singh12/gnss-android-tracking/blob/v1.0.0/docs/evidence/issue-39/v46/polish-14c4-android.log.gz)). Final native inspection then
  found a real Night selector regression: native background-tint clearing removed
  the child vector tint, exposing its black fallback stroke. The vector now declares
  its semantic resource stroke; an actual native-raster contrast test protects both
  themes after tint clearing. This is why the earlier green run is not final acceptance.
- Real Android–Command bridge/Go results are **reused historical evidence at
  `df876693ff7fcb06416ee8db3017b3efda672b9a`**, not newly executed integration at this
  UI refinement revision. Only three Android presentation source files, native
  vector/ID resources and UI tests changed. Room, Sender, services, SOS hold/engine,
  CommandControl, phone-alert and notification owners are byte-for-byte unchanged;
  Command tree `0ce2a387782aea5cc8746b7fea1a8757874e0f72` and protocol tree
  `3ab8f201c1d72bf7141eaf7a629fa7a39f6f3012` are unchanged. The old real bridge
  passed **36/36 with zero skips**. Current unit-run bridge skips are not passes.

### Curated native comparisons

Historical “before” source is `e9b7691dab9765dfae0864575b9c45d3c8dbb114`:
its Android production tree is identical to starting head `9fae07d…`. Four recovered
original captures were checked against the existing `native-renders.json` SHA-256s.
Night selector “before” is explicitly the intermediate `14c4d69…` source. All “after”
captures come from the final full run above. Fixture values/IDs/times may differ;
these are live test-backed native views, not production demonstrations.

| Surface | Before | After |
|---|---|---|
| Appearance / pale Stop — Day | [native](https://github.com/suraj-singh12/gnss-android-tracking/blob/v1.0.0/docs/evidence/issue-39/v46/android-day-390x842-1.0-tracking-active.png) | [native](https://github.com/suraj-singh12/gnss-android-tracking/blob/v1.0.0/docs/evidence/issue-39/v46/polish-after-appearance-day.png) |
| Appearance / pale Stop — Night | [native](https://github.com/suraj-singh12/gnss-android-tracking/blob/v1.0.0/docs/evidence/issue-39/v46/android-night-390x842-1.0-tracking-active.png) | [native](https://github.com/suraj-singh12/gnss-android-tracking/blob/v1.0.0/docs/evidence/issue-39/v46/polish-after-appearance-night.png) |
| Saved data real metrics | [native](https://github.com/suraj-singh12/gnss-android-tracking/blob/v1.0.0/docs/evidence/issue-39/v46/android-day-390x842-1.0-saved-data-sync.png) | [native](https://github.com/suraj-singh12/gnss-android-tracking/blob/v1.0.0/docs/evidence/issue-39/v46/polish-after-saved-data-sync.png) |
| Policy details | [native](https://github.com/suraj-singh12/gnss-android-tracking/blob/v1.0.0/docs/evidence/issue-39/v46/polish-before-policy-details.png) | [native](https://github.com/suraj-singh12/gnss-android-tracking/blob/v1.0.0/docs/evidence/issue-39/v46/polish-after-policy-details.png) |
| Storage health | [native](https://github.com/suraj-singh12/gnss-android-tracking/blob/v1.0.0/docs/evidence/issue-39/v46/polish-before-storage-health.png) | [native](https://github.com/suraj-singh12/gnss-android-tracking/blob/v1.0.0/docs/evidence/issue-39/v46/polish-after-storage-health.png), [bottom](https://github.com/suraj-singh12/gnss-android-tracking/blob/v1.0.0/docs/evidence/issue-39/v46/polish-after-storage-health-bottom.png) |
| Identity / retained disclosure | [native](https://github.com/suraj-singh12/gnss-android-tracking/blob/v1.0.0/docs/evidence/issue-39/v46/polish-before-identity-verification-details.png) | [native](https://github.com/suraj-singh12/gnss-android-tracking/blob/v1.0.0/docs/evidence/issue-39/v46/polish-after-identity-verification-details.png) |
| Selectable technical logs | [native](https://github.com/suraj-singh12/gnss-android-tracking/blob/v1.0.0/docs/evidence/issue-39/v46/polish-before-advanced-logs.png) | [native](https://github.com/suraj-singh12/gnss-android-tracking/blob/v1.0.0/docs/evidence/issue-39/v46/polish-after-advanced-logs.png) |
| Filter dialog — Night, 1.5× | [native](https://github.com/suraj-singh12/gnss-android-tracking/blob/v1.0.0/docs/evidence/issue-39/v46/android-night-dialog-1.5-instruction-filter.png) | [native](https://github.com/suraj-singh12/gnss-android-tracking/blob/v1.0.0/docs/evidence/issue-39/v46/polish-after-filter-night-large.png), [Day](https://github.com/suraj-singh12/gnss-android-tracking/blob/v1.0.0/docs/evidence/issue-39/v46/polish-after-filter-day.png) |
| Native Night selector tint | [intermediate native](https://github.com/suraj-singh12/gnss-android-tracking/blob/v1.0.0/docs/evidence/issue-39/v46/polish-before-night-policy.png) | [corrected native](https://github.com/suraj-singh12/gnss-android-tracking/blob/v1.0.0/docs/evidence/issue-39/v46/polish-after-policy-night.png) |

Representative edge captures: [360dp / 1.5× offline](https://github.com/suraj-singh12/gnss-android-tracking/blob/v1.0.0/docs/evidence/issue-39/v46/polish-after-360-large-offline.png),
[480dp / Night / 1.5×](https://github.com/suraj-singh12/gnss-android-tracking/blob/v1.0.0/docs/evidence/issue-39/v46/polish-after-480-night-large.png),
[landscape / 1.5×](https://github.com/suraj-singh12/gnss-android-tracking/blob/v1.0.0/docs/evidence/issue-39/v46/polish-after-landscape-large.png).
The larger generated set stays outside Git; existing CI uploads its complete native
capture directory as an artifact when that workflow runs.


The runtime owners for GNSS, Room, Sender, SOS hold/engine, alert output/recipient
ACK, Command enrollment/trust and notification protocols are unchanged. The only
operational-boundary adjustment is shared window-inset handling; existing navigation,
forms, confirmation listeners and state restoration are retained. No wire, database,
Command V5.14, map-provider or approved-design file changed.

Physical-device acceptance remains required for OS navigation modes/cutouts and
IME geometry on OEM devices, real touch/TalkBack/Switch Access, physical buttons,
audio and GNSS/background restrictions. `adb devices` found no attached device in
this session. A native JVM render and synthetic inset test do not establish those
physical results. Extreme short landscape + large text + an open full-height IME
must still be evaluated with the actual device's window/keyboard policy.

## Issue #39 V4.6 — historical implementation delivery (before 9 November polish)

**Implemented: all 60 functional groups / 25 native routes.** Final tested code:
`df876693ff7fcb06416ee8db3017b3efda672b9a`, from integration parent
`9547985efd84c7229025b0b1c56812099589dc6b`. The integrated CI job passed fresh Android,
real bridge, Go/protocol/stress, browser and matched-asset checks at that exact code.
The separate public-provider job failed/partially completed at its unchanged transfer
ceiling; overall CI is not all green. Physical Android/TalkBack/Switch Access and native
macOS/Windows acceptance remain **NOT TESTED**. No field-stable/release claim.

See the [60-group matrix](ui-preservation-matrix.md), final exact-code CI section below,
and [source-specific CI summary](https://github.com/suraj-singh12/gnss-android-tracking/blob/v1.0.0/docs/evidence/issue-39/v46/ci-df87669-summary.json).
Historical attempts and environment repairs below retain their original revisions.
At that delivery checkpoint, subsequent edits were documentation/evidence only.
The 9 November refinement above changes presentation and has its own exact-code evidence.

## Issue #39 V4.6 — environment repair and baseline gate (2026-11-04)

Authorized source: `9547985efd84c7229025b0b1c56812099589dc6b`, freshly fetched
`integration/combined-upgrades`. The mandatory baseline gate passed before production
implementation began. This section records the exact unchanged-source baseline and
environment work; final implementation evidence is recorded separately below.

- `/usr/bin/go` is a desktop Go board game (`--help` describes local two-player
  play), not the compiler. An isolated official Go **1.24.7 linux/amd64** toolchain
  was selected using PATH. Its downloaded archive SHA-256 matched the official
  release index: `da18191ddb7db8a9339816f3e2b54bdded8047cdc2a5d67059478f8d1595c43f`.
  The existing bridge script was not changed.
- Direct external DNS is unavailable in this proxy-only environment. Java did not
  consume HTTP_PROXY/HTTPS_PROXY automatically. Explicit Java HTTP/HTTPS proxy
  properties enabled the unchanged wrapper to download **Gradle 8.11.1** and
  enforce its existing SHA-256
  `f397b287023acdba1e9f6fc5ea72d22dd63669d59ed4a289a29b1a76eee151c6`.
- The initial Debian Java **21.0.12.1** installation lacked JAVA_COMPILER (`javac`).
  Installed isolated Temurin **17.0.21+9**, verifying publisher archive SHA-256
  `8b9b611d917e3dfd8419d3566b5949226f69b052fed7e109c1368add1dfe8711`.
  JAVA_HOME selects that full JDK; existing system CA trust remains enabled.
- Installed Android platform **35 revision 2**, Build Tools **35.0.0** and Platform
  Tools **37.0.1** under an isolated ANDROID_HOME, checking archives against the
  official Android repository metadata. No build dependency or SDK target changed.
- Gradle's forked Robolectric JVMs also need proxy/CA properties. GRADLE_OPTS alone
  fixed wrapper/dependency downloads but not those forks. The initial unit attempt
  failed framework resolution with UnknownHostException and was stopped; that is
  infrastructure failure, not application regression evidence. JAVA_TOOL_OPTIONS
  now propagates the same proxy/CA properties to the test JVMs.
- Baseline `./gradlew testDebugUnitTest lintDebug assembleDebug --max-workers=2
  --console=plain`: **BUILD SUCCESSFUL**, 9m46s. XML: **278 tests, 242 passed,
  36 bridge-dependent skipped, zero failures/errors**. Lint XML: **zero errors,
  112 warnings**. Debug APK assembled. This tests unchanged application source at
  the pinned integration SHA; concurrent changes were setup documentation only.
- Baseline `test-tools/integration/run.sh --max-workers=2 --console=plain` with the
  repaired environment: **BUILD SUCCESSFUL**, 19m42s. The scoped
  `CommandIntegrationTest` XML reports **36/36 passed, zero skipped/failures/errors**,
  1115.644s test time. These are the same 36 methods skipped by the ordinary run,
  not additional unique tests. Real Kotlin/Room/Sender and Go HTTP/SQLite ran.

### V4.6 Day text contrast — operator approved minimal correction

During native token implementation, the exact immutable V4.6 `--muted: #697C82`
was checked against its approved Day surfaces. WCAG relative-luminance contrast is
**4.3695:1 on #FFFFFF**, **4.0208:1 on #F3F6F6** and **4.1608:1 on #F7FAF9**.
The artifact uses this token for small secondary text. The existing
`NativeUiAccessibilityTest.semanticTextPairsMeetNormalTextContrastInBothThemes`
requires at least 4.5:1, as does the existing design-system accessibility contract.
Exact token parity and that requirement cannot both hold for those text pairs.

Operator-approved narrowly scoped exception: Day secondary text **#61747A**, the first
passing shade when subtracting the same integer RGB amount from the approved
token (eight per channel). Ratios: **4.5071:1 on #F3F6F6**, **4.8980:1 on white**.
The operator replied **“Approve minimal contrast correction”** in this implementation
session. The production Day secondary-text token uses that shade. The immutable
approved artifact, test threshold and approved typography remain unchanged.

### Implemented contract and final verification ledger

The existing #39 branch was reconciled against the latest fetched integration parent,
not `main`: `devX/issue-39-android-settings-diagnostics` descends from `9547985e…`;
its historical PR #44 work at `5307c79…` is already integrated. Canonical agent guidance
is synchronized from `9e237edfc7ce0b9218b93ecd661d83203a40a0e5`, file only. PR #64
remains draft/unmerged; its 15 rules/52 corrections were read as requirements, not code.

V4.6 is the pinned artifact at `8d95eafe6fdcd1423027194ea128ae7a8b91236d`.
The [60-group matrix](ui-preservation-matrix.md) records production ownership and
preservation. Advanced diagnostics/history/configuration remain contextual; acknowledged
View alert history opens the canonical retained journal. No Command production,
protocol, approved design or dependency/wrapper changes are included.

Room 7→8 adds stop-request and cancellation-return timestamps to the existing command
journal. Local stop commits intent before cancelling repetition/OS output; recipient ACK
is independent. API cancellation failure leaves completion unconfirmed and retryable.
Local completion does **not** revise an already sealed Command `unknown` wire result;
its exact revision/digest remain unchanged until an explicit recipient ACK. The real
bridge regression exercises stop-only, OS failure, custody, retry/restart and subsequent ACK.

First implementation run at `a222313fef6cefa2af3fe48d994d37e8175defd9`:
`testDebugUnitTest lintDebug assembleDebug --max-workers=2 --console=plain` stopped
with **286 tests: 247 passed, 3 failed, 36 bridge-dependent skipped**, 9m31s.
Failures were AppearanceTest (pre-V4.6 palette/picker), DialogVisualTest (removed
routes), and NotificationVisualTest (native alert-action ellipsis at 1.5×). Lint/APK
completion and bridge were not established by that failed run. The old test routes
were replaced with real current affordances, and alert actions use compact independent
**ACK alert** / **Stop output** labels. No geometry assertion was weakened.

The correction also keeps Start/Stop key-test controls in one compact stable row,
disables empty Clear results, retains detailed device/mechanism evidence in Advanced
logs, and moves selected-document export onto the existing application work scope.
Picker/cancel/write/progress/failure status has one Operational owner and is visible
at every export entry; rotation retains the job. Process termination can interrupt a
document provider write; after a new process no completed export is inferred.
The recorder, sanitizer, URI/document operation and observation ownership are unchanged.

The `bbf2902151f482387c46bc044814f0e7869600f5` full run was deliberately
interrupted after 370.709s (client exit 143) for the pending-consent hardening; it is
**not** a completed unit/lint/APK result and its bridge was not started. The correction
clears the existing private review candidate on pause/dismiss, blocks repeated review
opening, and checks endpoint/binding generation under CommandControl's existing mutex
before private-key storage. The Tracking save caption now reads writer commitment,
pending work and failures instead of inferring saved observations from Tracking ON.

### Approved protected SOS accessibility clarification

The operator explicitly approved replacing immediate ACTION_LONG_CLICK activation with
an explicit protected accessibility action, with **the full 1200 ms delay**, accessible
pending feedback and Cancel, cancellation on navigation/deliberate focus change/pause,
no duplicate/bypass, and the existing SOS engine/durability/delivery unchanged. The
operator also required that ordinary reader announcements/focus updates not cancel it
and authorized proceeding **without another design review**.

The adapter now exposes a labelled protected long-click action and changes the standard
accessible Click action to **Cancel SOS activation** while pending. Touching Cancel or
using the focused keyboard action cancels without starting another hold. Repeated
accessibility actions do not reset the timer or duplicate activation; after completion,
another accessibility attempt requires leaving/refocusing the control. Announcements,
content updates and clear/reacquire notifications on the same node are ignored by the
cancellation monitor; actual focus on another control cancels. Native input-focus
restoration to its starting target is tolerated. Window loss, explicit navigation keys,
Activity pause/destruction and outside touch cancel unfinished attempts. Continuous
1200 ms touch behavior is preserved; Enter/Space/DPAD-center also require a full hold.
The optional existing triple-volume shortcut retains its separately approved pattern.
Only the original app SOS engine can commit/transmit an event.

Native framework-action tests cover minimum delay (no activation at 1199 ms), Cancel,
interruption/disposal, duplicate actions, keyboard hold/release, focus on another
control, ordinary announcements/same-node focus, global navigation and post-activation
Activity destruction. These are software tests, **not real TalkBack or Switch Access**.
ADB reports no attached device; those physical checks remain explicitly pending.

A separate reproduced Custom-interval regression (`35 → type first digit 5 of 50`)
hid the editor as if a preset had been selected. The fix preserves editing focus and
explicit Custom choice across recreation, while explicit preset selection still hides
Custom. The Party interval mirror also follows the canonical editor's loading/enabled
state, preventing early edits from being overwritten by initial storage loading.

The complete Android command at `1adb1d4e77d23653c61bbccb9ea5caf86d989a69` passed:
**290 tests, 254 passed, 36 bridge-dependent skipped, zero failures/errors; lint zero
errors/fatals and 131 warnings; debug APK built**, 9m59s. Its APK contains that exact
source SHA in DEX; SHA-256 `87396ed175569513f5a25f13bf4c8a910756ef6f66ae5fbd9b85401c63479fe5`.
The follow-on bridge invocation was interrupted during setup for the above input fixes;
it is not integration evidence. Cached XML left by that interruption is excluded from
counts. The later committed-source results are recorded separately below.

Protected-input correction targeted run: **39 tests passed, zero failures/errors/skips**
(`SosHoldGestureTest`, `SosActivityTest`, `V46WorkflowTest`, `MainActivityStartupTest`,
`PhoneAlertNotificationTest`), before the final commit. Real TalkBack/Switch Access
was not executed. Final committed-source verification is recorded below.
The `98c37224390ea90f4045a7dc9382a5db471d91e3` full invocation was
intentionally stopped after 403.739s (exit 143) during self-review; it supplies no
completed final-suite evidence. A new regression reproduced a stop-only defect after
cold-start recovery: an already confirmed `unknown` alert had no local-stop intent,
and requesting Stop Output revised its sealed result. The fix persists local intent
and OS cancellation evidence without revising **any** pre-existing `unknown` result,
including one awaiting custody. The regression checks unchanged wire result and
confirmation, durable local timestamps, retained unresolved status and subsequent
explicit recipient ACK. The corrected CommandControl class passed all 26 cases,
zero failures/errors/skips (`recovered-stop-fixed.log`), before the final commit.
The real bridge additionally covers recovered alerts in the
5/20-phone fleets, alongside the existing stop/retry/OS-failure scenario.

The local `beb5d258be13cf43a262754624ee7a05354311cd` verification process was
lost during the managed-environment restart before it recorded completion; no local
pass is claimed for it. The same exact commit's [CI run 41871320929](https://github.com/suraj-singh12/gnss-android-tracking/actions/runs/41871320929)
completed ordinary Android tests: **296 total, 259 passed, one failed, 36 skipped**;
`PhoneAlertNotificationTest` still expected revision 3 instead of 2 after the sealed-result
fix. Lint/APK completion was not established; subsequent Go checks and the real
bridge were skipped after that test failure. A local
single-case reproduction confirmed `expected 3 but was 2` (42s). The corrected test
explicitly checks that native Stop Output preserves the original result and that native
ACK advances exactly once; it no longer expects the removed stop revision. The
combined notification/CommandControl targeted run passed **29 tests, zero failures,
errors or skips**, 49s (`recovered-notification-fixed.log`), before committing the
test-only correction.
The same CI run's deterministic map-software job passed; public-provider acquisition
failed due to timeouts/transfer ceilings. Command code and those limits are unchanged.

Intermediate working-tree runs caught and corrected reused layout-parameter geometry,
large-font SOS clipping, stale retained-history filters, filter event-queue timing and
sealed terminal-result semantics. They are not relabelled as final-commit evidence.
The last full navigation-render probe before final polish passed all 14 theme/size
cases in 2m41s. These probes remain historical; the committed-source results below
are the final acceptance evidence.

### Completed Android run and final message correction — 2026-11-05 UTC

At `30570210215411081632a611381d737b9c4cfdd7`, the complete Android command
passed in **640.384s**: **296 total, 260 passed, 36 bridge-dependent skipped,
zero failures/errors**; lint **0 errors/fatals, 128 warnings**; debug APK
**3,616,745 bytes**, SHA-256
`56e5eda8e9de2782fb3807e2ec166f5d25222528e48ec074a43eb73550d574dd`, exact
source SHA present in DEX. All **796 native renders** were generated. These are
valid results for that source, not evidence for a later revision. Its
[CI run 41956645618](https://github.com/suraj-singh12/gnss-android-tracking/actions/runs/41956645618)
also passed Android, Go/protocol and both measured stress steps. The next source push
cancelled its active bridge step; subsequent assets/browser steps were skipped. The
deterministic map job passed, public-provider job failed on timeouts/transfer ceilings.
This is not an overall-green CI or integration-pass claim.

Its real bridge invocation was deliberately interrupted after **775.131s**, exit 143,
for a final truthful-failure-message correction; no bridge pass is claimed. If local
recipient ACK is already durable or in Command custody but an OS cancellation retry
fails, the old combined failure banner must not claim Command ACK is unconfirmed.
The message now directs the user to the retained acknowledgement and delivery status;
underlying storage, sender and ACK/stop semantics are unchanged. The existing three
PhoneAlertNotificationTest cases passed, zero failures/errors/skips, **42s**, before
commit. No new test mirrors this low-impact literal-message change.

Frozen implementation source is now **`e9b7691dab9765dfae0864575b9c45d3c8dbb114`**.
Complete Android/lint/APK and the separate real bridge execution against this exact
revision **PASSED**. The bridge ran all 36 methods skipped by the ordinary invocation.

### Final committed-source execution ledger

| Check at `e9b7691dab9765dfae0864575b9c45d3c8dbb114` | Actual result |
| --- | --- |
| `cd android && ./gradlew testDebugUnitTest lintDebug assembleDebug --max-workers=2 --console=plain` | **PASS**, exit 0, **607.263s** (10m7s); **296 total, 260 passed, 36 bridge-dependent skipped, zero failures/errors** |
| Lint XML | **0 Error, 0 Fatal, 128 Warning**; not warning-free |
| Debug APK | **Built**, **3,616,756 bytes**; exact source SHA present in DEX; SHA-256 `cba104ca2a281f956e862c81d8dacc6d2e35b018c96cdc3373f003bd59bcbcd5` |
| `test-tools/integration/run.sh --max-workers=2 --console=plain` | **PASS**, exit 0, **1147.289s** (19m05s Gradle output); **36/36 passed, zero skipped/failures/errors**, real Kotlin/Room/Sender → race-enabled Go HTTP/SQLite |
| Native render/geometry evidence | **796 generated images**, Day/Night, narrow/wide, portrait/landscape and 1×/1.5×; 20 representative final-source images retained |
| Physical Android / TalkBack / Switch Access / field audio/GNSS | **NOT TESTED**, ADB lists no attached devices |

The bridge's 36 cases are the same methods skipped in the ordinary run: **296
cases executed across the two invocations**, not 332 distinct passing cases. Its
expanded real-alert fleet case covers local stop, OS failure, Command custody, retry,
process recovery of an already sealed `unknown` result, unchanged wire revision/digest,
and subsequent explicit recipient ACK in 1/5/20-phone fixtures. Stop output does not
acknowledge SOS or create recipient ACK.

[Exact commands/source trees](https://github.com/suraj-singh12/gnss-android-tracking/blob/v1.0.0/docs/evidence/issue-39/v46/verification.json),
[per-class counts, lint and APK identity](https://github.com/suraj-singh12/gnss-android-tracking/blob/v1.0.0/docs/evidence/issue-39/v46/summary.json),
[bridge XML archive](https://github.com/suraj-singh12/gnss-android-tracking/blob/v1.0.0/docs/evidence/issue-39/v46/bridge-test-results.zip) and
[bridge log](https://github.com/suraj-singh12/gnss-android-tracking/blob/v1.0.0/docs/evidence/issue-39/v46/bridge.log.gz) retain the final local evidence.

[Native render inventory and hashes](https://github.com/suraj-singh12/gnss-android-tracking/blob/v1.0.0/docs/evidence/issue-39/v46/native-renders.json)
records the local run's 796 filenames/dimensions/hashes and which 20 images are retained.
The [Android XML archive](https://github.com/suraj-singh12/gnss-android-tracking/blob/v1.0.0/docs/evidence/issue-39/v46/android-test-results.zip),
[Gradle log](https://github.com/suraj-singh12/gnss-android-tracking/blob/v1.0.0/docs/evidence/issue-39/v46/android.log.gz) and
[lint XML](https://github.com/suraj-singh12/gnss-android-tracking/blob/v1.0.0/docs/evidence/issue-39/v46/lint-results-debug.xml.gz) retain actual outputs.
Native controls use test-only Room/Operational/input fixtures, not production demo
records, physical GNSS or hardware-key evidence. Final-source Night Tracking and
1.5× native urgent-notification renders were manually reviewed; the earlier review
of unchanged layout covered enrollment, policy, filters, peer key-test controls and
separate ACK/Stop actions. Geometry/contrast assertions passed in the complete suite.
Representative images: [Tracking Day](https://github.com/suraj-singh12/gnss-android-tracking/blob/v1.0.0/docs/evidence/issue-39/v46/android-day-390x842-1.0-tracking-active.png),
[Tracking Night](https://github.com/suraj-singh12/gnss-android-tracking/blob/v1.0.0/docs/evidence/issue-39/v46/android-night-390x842-1.0-tracking-active.png),
[Diagnostics](https://github.com/suraj-singh12/gnss-android-tracking/blob/v1.0.0/docs/evidence/issue-39/v46/android-day-390x842-1.0-diagnostics.png),
[physical-test tools](https://github.com/suraj-singh12/gnss-android-tracking/blob/v1.0.0/docs/evidence/issue-39/v46/android-day-390x842-1.0-diagnostic-tools.png),
[large-text native alert](https://github.com/suraj-singh12/gnss-android-tracking/blob/v1.0.0/docs/evidence/issue-39/v46/android-day-360-1.5-notification-urgent.png).

CI [run 41959230200](https://github.com/suraj-singh12/gnss-android-tracking/actions/runs/41959230200)
at this exact source initially failed five API-26 framework-resolution cases:
`DiagnosticsExportApi26Test` (three), `GnssDiagnosticsTest.unavailablePowerApisStayNullOnMinimumSdk`
and `MainActivityStartupTest.readySingleTapStartsExactlyOnceAndBecomesActiveAfterDurableStartup[26]`.
Each failed in **MavenArtifactFetcher**, caused by an HTTP IOException, before its
application assertions; **296 total, 255 passed, five failed, 36 skipped**, 9m19s.
These are recorded failures, not skipped or passed tests. The available job log does
not expose the underlying HTTP status. The report artifact was fetched through the
GitHub app, but its signed storage URL is blocked from the execution workspace (proxy
403); no network-policy/TLS/checksum bypass was attempted. The same API-26 cases
passed locally from the legitimate framework cache. A job-specific retry of the failed
integrated job was requested (original job `127021663503`); no dependency or wrapper
version changed.
The independent deterministic map job passed; public-provider failures remain separate.

The retry passed Android (**296 total, 260 passed, 36 bridge skips**), Go tests/vet and
protocol checks, both measured stress steps, and real integration (**36/36, zero
skips/failures/errors**). Portable macOS/Windows compilation succeeded. Browser checks
passed SOS dashboard, UI dashboard and recording foundation, then failed
`recording-playback.cjs:879`: after switching to 1440 px, `headerAction` tried to click
the intentionally hidden mobile header summary. Command's existing desktop menu groups
are exposed directly. This is a scoped test-helper defect; **Command production is
unchanged**. Checksum verification and asset uploads were skipped after that failure.
[Job/step states](https://github.com/suraj-singh12/gnss-android-tracking/blob/v1.0.0/docs/evidence/issue-39/v46/ci-e9-jobs.json),
[complete integrated log](https://github.com/suraj-singh12/gnss-android-tracking/blob/v1.0.0/docs/evidence/issue-39/v46/ci-e9-integrated-retry.log.gz) and
[separate provider log](https://github.com/suraj-singh12/gnss-android-tracking/blob/v1.0.0/docs/evidence/issue-39/v46/ci-e9-provider.log.gz) retain that evidence.

The helper now opens the mobile summary only when visible, then uses the existing
visible group/control. No assertion is removed and no DOM state is simulated.
The full affected playback suite **passed locally** against real Command/SQLite and
Chromium: 21 parties / 20 included, immutable map/terrain after deletion, deterministic
rewind, process restart, delayed history redraw, read-only historical SOS and real
pause overlap. This was a **pre-commit working-tree** run, explicitly labelled
`e9b7691-plus-uncommitted-desktop-helper` in its
[report](https://github.com/suraj-singh12/gnss-android-tracking/blob/v1.0.0/docs/evidence/issue-39/v46/playback-helper-working-tree.json) and
[log](https://github.com/suraj-singh12/gnss-android-tracking/blob/v1.0.0/docs/evidence/issue-39/v46/playback-helper-working-tree.log); not an exact-new-commit
CI pass. JavaScript syntax check also passed. Only this browser test helper changed;
Android, Command and protocol source trees remain byte-for-byte at the tested e9
revision. CI must validate the new helper commit and remaining browser/asset stages.

Local browser setup: official npm Playwright **1.64.1** installed externally.
Its bundled Chromium download was blocked by the configured proxy (`cdn.playwright.dev`,
403 Domain forbidden). Used the existing supported `GNSS_CHROMIUM` option with system
**Chromium 151.0.7922.173 (Debian 13)**; Node **24.19.0**, real locally built Command
from the unchanged source. No network policy, TLS, dependencies or production code
were changed to mask this setup restriction. These are Linux browser results, not
Android or native macOS/Windows execution.



### Committed browser fix and matched local build evidence

`df876693ff7fcb06416ee8db3017b3efda672b9a` commits only the browser helper and
canonical documentation/evidence. Android tree `ef30ff2a9e419b36cdc39b73321e2acec08f4473`,
Command tree `0ce2a387782aea5cc8746b7fea1a8757874e0f72` and protocol tree
`3ab8f201c1d72bf7141eaf7a629fa7a39f6f3012` are identical to e9. Existing exact-e9
Android/integration results above retain their provenance; they are not relabelled as
executions at df. No Android/Command/protocol source changed for the helper correction.

The complete real recording-playback suite **passed at exact df87669**, exit 0:
[report](https://github.com/suraj-singh12/gnss-android-tracking/blob/v1.0.0/docs/evidence/issue-39/v46/playback-df87669.json),
[log](https://github.com/suraj-singh12/gnss-android-tracking/blob/v1.0.0/docs/evidence/issue-39/v46/playback-df87669.log). It used a clean-source Linux Command
binary at df, system Chromium 151.0.7922.173 and official Playwright, including the
previously failing 1440 px transition to Travel Back and all unchanged assertions.

```sh
GNSS_COMMAND_BINARY=/workspace/scratch/gnss-toolchains/gnss-command-df87669 \
GNSS_PLAYWRIGHT_MODULE=/workspace/scratch/gnss-toolchains/browser/node_modules/playwright \
GNSS_CHROMIUM=/usr/bin/chromium \
GNSS_SCREENSHOT_DIR=/workspace/scratch/gnss-toolchains/playback-df87669 \
SOURCE_REVISION=df876693ff7fcb06416ee8db3017b3efda672b9a \
node test-tools/integration/recording-playback.cjs
```

Matched **local development acceptance builds** were produced at exact df using the
existing workflow's build/verification commands: `./gradlew assembleDebug
--max-workers=2 --console=plain` (**PASS, 10s**), Go **1.24.7** cross-builds
`CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 go build -p 2 -buildvcs=true ...`, equivalent
Windows amd64 build and the Linux browser target. The APK contains df in DEX; `aapt`
confirmed package `org.gnss.tracking`; `apksigner verify --print-certs` passed. Both
Command binaries report **vcs.revision=df87669… / vcs.modified=false**. Source files
were unchanged and checkouts clean at build time. No native macOS/Windows execution
or release signing/field stability is claimed.

[Asset manifest](https://github.com/suraj-singh12/gnss-android-tracking/blob/v1.0.0/docs/evidence/issue-39/v46/assets-df87669-manifest.json),
[SHA256SUMS](https://github.com/suraj-singh12/gnss-android-tracking/blob/v1.0.0/docs/evidence/issue-39/v46/assets-df87669-SHA256SUMS),
[macOS build info](https://github.com/suraj-singh12/gnss-android-tracking/blob/v1.0.0/docs/evidence/issue-39/v46/assets-df87669-GNSS-Command-macos-arm64.build-info.txt),
[Windows build info](https://github.com/suraj-singh12/gnss-android-tracking/blob/v1.0.0/docs/evidence/issue-39/v46/assets-df87669-GNSS-Command-windows-x64.exe.build-info.txt),
[APK package](https://github.com/suraj-singh12/gnss-android-tracking/blob/v1.0.0/docs/evidence/issue-39/v46/assets-df87669-android-package.txt),
[signature evidence](https://github.com/suraj-singh12/gnss-android-tracking/blob/v1.0.0/docs/evidence/issue-39/v46/assets-df87669-android-signing.txt) and
[Android build log](https://github.com/suraj-singh12/gnss-android-tracking/blob/v1.0.0/docs/evidence/issue-39/v46/assets-df87669-android-build.log.gz) retain actual outputs.
Binaries are in `/workspace/scratch/gnss-toolchains/assets-df87669/`; no release published.
Standalone build-info display files trim trailing whitespace from Go stdout; build
fields and binary checksums are unchanged. Full CI logs retain their original output.

Additional reusable environment diagnosis: Go 1.24.7's VCS root detector expects a
`.git` **directory**. In the linked application worktree (`.git` file), even
`-buildvcs=true` produced successful binaries **without VCS revision fields**; the
verification assertion rejected them as matched assets. The correction used a local
shared-object full clone of the existing issue branch, detached at the **same df SHA**,
with a real `.git` directory. Rebuilding then yielded the correct revision and
`vcs.modified=false`. No source edits, fake version flags, dependency changes or
mutation of the implementation checkout/main were involved. The same workflow commands
in a clean CI clone also use a real Git directory. See the existing
[test-tool instructions](../test-tools/README.md) for the reusable procedure.

### Final exact-code CI — PASS for the integrated job

CI [41965185906](https://github.com/suraj-singh12/gnss-android-tracking/actions/runs/41965185906),
job [127040445482](https://github.com/suraj-singh12/gnss-android-tracking/actions/runs/41965185906/job/127040445482),
completed **successfully at `df876693ff7fcb06416ee8db3017b3efda672b9a`**.
This is fresh execution at the final code/helper revision, not a relabelled e9 pass.

| Existing workflow check | Executed result at df |
| --- | --- |
| Android unit/lint/debug APK | **PASS**, 13m35s; saved ordinary XML counts **296 total, 260 passed, 36 bridge-dependent skipped, zero failures/errors** |
| Command and test-tools race tests / vet / protocol checks | **PASS** |
| Measured simultaneous synchronization and saturated-history authenticated controls with fresh SOS/LIVE | **Both PASS**; software fixture evidence, not physical fleet certification |
| Real Kotlin/Room/Sender → race-enabled Go HTTP/SQLite | **PASS**, 18m09s; **36/36, zero skipped/failures/errors** |
| Browser regression entry points | **All PASS**: sos-dashboard, ui-dashboard (including axe), recording-foundation, recording-playback, travel-back, playback-clips, control-ui, history-dashboard, windows-stability, map-download-ui, map-radius-ui and sync-capacity |
| macOS ARM64 / Windows AMD64 builds | **PASS**, source df; native execution unperformed |
| Source cleanliness / embedded binary revisions / APK signature / checksum manifest | **PASS**, all three CI artifacts verified at df |
| CI uploads | **PASS**, Android APK, both Command binaries, acceptance evidence and test reports uploaded |
| Independent deterministic map software job | **PASS** |
| Independent real public-provider job | **FAIL / PARTIAL**, unchanged 30,000,000-byte transfer ceiling; details below |

The bridge executes the same 36 methods skipped in the ordinary run: **296 distinct
reported cases executed across the two phases**, not 332 unique passes. Lint passed;
the separately retained local lint XML reports **128 warnings**, not zero warnings.

[Exact job/step states, counts and artifact metadata](https://github.com/suraj-singh12/gnss-android-tracking/blob/v1.0.0/docs/evidence/issue-39/v46/ci-df87669-summary.json),
[full integrated log](https://github.com/suraj-singh12/gnss-android-tracking/blob/v1.0.0/docs/evidence/issue-39/v46/ci-df87669-integrated.log.gz),
[CI asset manifest](https://github.com/suraj-singh12/gnss-android-tracking/blob/v1.0.0/docs/evidence/issue-39/v46/ci-df87669-manifest.json) and
[full provider log](https://github.com/suraj-singh12/gnss-android-tracking/blob/v1.0.0/docs/evidence/issue-39/v46/ci-df87669-provider.log.gz) retain the source-specific evidence.
Local and CI builds have separate checksum manifests; no byte-identical-build claim is made.
Use these **CI acceptance artifacts** for shared review (development builds, not a release):

- [Android debug APK](https://github.com/suraj-singh12/gnss-android-tracking/actions/runs/41965185906/artifacts/13388583355)
- [macOS ARM64 Command](https://github.com/suraj-singh12/gnss-android-tracking/actions/runs/41965185906/artifacts/13388777889)
- [Windows AMD64 Command](https://github.com/suraj-singh12/gnss-android-tracking/actions/runs/41965185906/artifacts/13388388745)
- [Manifest, build/signature information and full native/browser renders](https://github.com/suraj-singh12/gnss-android-tracking/actions/runs/41965185906/artifacts/13388269349)
- [JUnit/lint/browser reports](https://github.com/suraj-singh12/gnss-android-tracking/actions/runs/41965185906/artifacts/13388179399)

Artifact metadata records expiry; acceptance binaries/evidence have 30-day retention.
Their manifest and logs remain in this repository after CI artifact expiry. The bundle's
SETUP.md is a snapshot of this document at code df; this later canonical ledger records
completed verification without changing that tested code.

**The overall workflow is not all green.** Real DEM acquire/decode and bounded online
map acceptance **passed**, and Mathura vector/terrain acquisition passed. Automatic
geographic/offline-restart acceptance and several non-preset radius/layer cases remained
failed/partial at the existing transfer cap (for example, regional fallback requested
113,679,871 bytes against a 30,000,000-byte CI ceiling). The public-provider job therefore
failed despite its successful subcases. No transfer guard, Command production code or
approved Command design was altered. This is preserved as a separate map-provider
acceptance limitation, not called an Android or deterministic map-test pass.

Final delivery after df changes **documentation/evidence only**. Android, Command,
protocol and the corrected playback helper retain the exact tested source content.
No unchanged expensive suite is manually rerun for that documentation delivery.


Reproduction environment used in this session (paths are disposable tool installations):

```sh
export JAVA_HOME=/workspace/scratch/gnss-toolchains/jdk-17.0.21+9
export ANDROID_HOME=/workspace/scratch/gnss-toolchains/android-sdk
export PATH="$JAVA_HOME/bin:/workspace/scratch/gnss-toolchains/go/bin:$PATH"
export GRADLE_OPTS="-Dhttps.proxyHost=proxy -Dhttps.proxyPort=8080 -Dhttp.proxyHost=proxy -Dhttp.proxyPort=8080 -Djavax.net.ssl.trustStore=/etc/ssl/certs/java/cacerts"
export JAVA_TOOL_OPTIONS="$GRADLE_OPTS"
# From android/ (ordinary run deliberately skips the bridge-dependent methods):
GNSS_SCREENSHOT_DIR=/workspace/scratch/gnss-toolchains/final-native ./gradlew testDebugUnitTest lintDebug assembleDebug --max-workers=2 --console=plain
# From repository root; real Kotlin/Room/Sender → Go/SQLite, race-enabled bridge:
test-tools/integration/run.sh --max-workers=2 --console=plain
```

Use the environment's configured proxy/CA paths on another machine; no TLS or checksum
bypass is permitted. The localhost bridge does not use the external Java proxy path.
No exact-parent CI run was available during the baseline; local verification repaired
that gate. The existing integration-targeted workflow can validate the draft PR head.

### Visual/accessibility and anti-regression boundary

Native renders use real MainActivity/native controls with test-only Room/Operational
fixtures, never production demo records. Coverage: Day/Night, 360×800, 480×960, 390×842,
1×/1.5× font scales, 800×360/960×480 landscape, nested screens and dialog states.
Global SOS remains fixed while content scrolls; native 48 dp touch targets accommodate
Android accessibility even where the HTML's visual control is 40–43 px. Android owns
notification/permission/document-picker geometry. Software rendering does not prove
TalkBack, actual sound/vibration, physical GNSS or key delivery.

| Quality rules / historical corrections | Implementation and verification boundary |
| --- | --- |
| Rules 1–3; corrections 27–39 | Same authorities/drafts; direct five Settings and seven Diagnostics destinations; mandatory hold; one Filter history entry with binary switches and contextual canonical categories; one genuine physical-test interface; no screen-key proof |
| Rules 4–9; corrections 40–45 | Fixed SOS/native scroll containment, compact task actions, grouped peer menus/separators, concise GNSS/contact, identical pale-red Stop in both themes, consistent chevrons/icons; native geometry/render and contrast checks |
| Rules 10–15; corrections 46–52 | Read-only public UUIDs, compact Authorize/Recheck/help, protected private input, cancel-safe review, saved ordinary drafts/routes/query/filter/page/selection, unchanged-view focus preservation, actual lifecycle/Room/ACK/trust states and contextual evidence |
| Corrections 1–26 | Command-specific map/recording/calendar/audio changes are outside this Android scope; shared containment, interaction preservation and operational-truth principles apply. Command V5.14 is untouched |

Physical acceptance remains **NOT TESTED**: actual Android permission/locked-screen/
Doze/OEM/service recovery, GNSS freshness/accuracy in the field, DND/mute/channel sound
and vibration, hardware buttons, TalkBack/switch access and real offline/LAN multi-phone
operation. Native macOS/Windows execution is also not established by Linux integration.
Use the existing [device acceptance](../android/DEVICE-ACCEPTANCE.md) procedure.
For this V4.6 candidate, supplement its historical SOS cases with the current protected
input contract (these steps are **NOT TESTED** on hardware):

1. On Tracking, Settings and nested Diagnostics, touch-hold SOS continuously for
   1200 ms; release/move away before completion must save no SOS. Verify an actual
   completed hold creates one durable event and retains delivery/operator-ACK separation.
2. With TalkBack, invoke “Activate SOS with 1.2-second protection.” Confirm pending
   feedback and the exposed Cancel action; no event may appear before the full delay.
   Exercise Cancel, deliberate focus on another control, navigation, window loss and
   Activity pause before completion. Verify no event after each interrupted attempt.
3. While pending, allow ordinary announcements/content updates and same-node focus
   clear/reacquire; a legitimate unchanged attempt must complete. Repeat the activation
   action during the delay and immediately afterwards: no timer reset or duplicate SOS.
   Deliberately leave/refocus before beginning a new attempt.
4. Repeat with Switch Access where supported, including action-menu selection,
   cancellation and scan focus. Check that incidental reader/menu transitions do not
   cancel, while deliberately moving to a different control does. Also verify keyboard
   Enter/Space/DPAD-center needs the full hold and early key release cancels.
5. For phone alerts, independently verify Stop output vs recipient ACK, restart and
   failed cancellation, DND/mute/channel behavior and retained acknowledged history.
   Record device/Android/reader versions, timestamps and Android/Command exports;
   output API return alone cannot prove audibility or human receipt.

No field-stable/release claim, merge, release or Issue #39 closure is authorized.

## DEM reliability and Map & Layers follow-up on PR #19

`feature/issue6-dem-reliability-map-ui` starts at PR #19's verified
`2f5e79879fed967bb66ab3def014ae0ae3b76f9d`, retaining the uncommitted diagnostic
classification correction from the exact-location investigation. One focused PR
targets `feature/issue6-automatic-dem`; no existing PR is merged or issue closed.
Android/GNSS/recording/distance/SOS delivery architecture is unchanged.

Verified defect: streaming gzip errors wrapped a response-body timeout as invalid
DEM. Separating bounded network reading from gzip decoding removes that ambiguity.
The Mac field-network cause remains unconfirmed; Codex Cloud's provider proxy
CONNECT 403 is a separate BLOCKED result. Exact timeout/retry/cache/report policy
and operator instructions are in Command README. Reports persist in the existing
evidence journal (20 download reports), never a new database or worker service.

Screenshot-first inspection found download actions below unrelated import tools
and long technical text. Current Map, Download Map and Saved Maps now group tasks;
advanced details scroll internally. Existing controls are preserved:

| Previous capability | Reachable location |
| --- | --- |
| Blank/offline map, saved selection | Current Map / Saved Maps |
| Opacity, CRS, coverage, attribution | Current Map → Display & geographic details |
| Use All Observations, display-dot interval | Same disclosure; distance remains qualified |
| Search/results, geographic-centre coordinates | Download Map → Location |
| 500 m, 1 km, custom width/height | Download Map → Area (custom fields when selected) |
| Hillshade, contours, elevation selection | Download Map → Terrain |
| Preview and separate offline save | Download Map → Preview / Download |
| GeoJSON import/export/delete | Saved Maps → Import & manage maps |
| Automatic terrain retry, component choice | Saved Maps → Acquire or import terrain |
| HGT/.gterrain import, local preparation/export | Same tool → Local DEM import & terrain export |
| Terrain visibility, hidden/visible/unavailable states | Existing toolbar Layers; never downloads |
| Progress, Cancel, error details, copy/export | Download feedback / Download diagnostics |

All previous HTML control IDs are retained with no duplicates. Rendered checks
cover Day/Night at 1280×720, 1280×800 and 1440×900, no document-level scrolling,
keyboard/accessibility, report export, Cancel/retry and vector preservation.
`map-download-ui.cjs` uses explicitly synthetic provider/progress fixtures, not
real download acceptance; Go handler tests exercise actual streaming/storage with
deterministic providers. Existing dashboard/SOS/projection/map checks remain.

The reused matched-assets workflow adds this branch and browser check. Its real
DEM UI acceptance is parameterized for **27.3739, 88.7618, 1 km × 1 km**, compares
every persisted grid node to the real downloaded tile, inspects rendered alignment
and restarts with outbound provider access blocked. Source-specific Actions results
must be verified separately; never substitute prior Mussoorie results for this case.
No real provider result is inferred from fixture tests. The Mac executable is for
operator field verification and export of complete attempt diagnostics.

```sh
GNSS_COMMAND_BINARY=/path/to/command GNSS_PLAYWRIGHT_MODULE=/path/to/playwright \
GNSS_AXE_MODULE=/path/to/axe-core/playwright GNSS_SCREENSHOT_DIR=/path/to/screens \
node test-tools/integration/map-download-ui.cjs
```

Before/after captures are preserved with the task evidence; the workflow's
visual-evidence artifact contains the final rendered checks. These are UI and
geographic alignment checks, not survey accuracy or physical field acceptance.

## Automatic DEM follow-up on PR #18

`feature/issue6-automatic-dem` starts at verified PR #18 SHA
`4d676aef51b61fd9d981d2f44bb0a10babafe7b3`, targeting
`feature/issue6-terrain-appearance`. No Android/GNSS/SOS/recording engine redesign.
Existing PRs/issues stay open and unmerged. Source ancestry and frozen build SHA
are recorded in the focused PR and Actions manifest.

Enter/search a geographic centre, retain default 500×500 m or choose bounds,
optionally select hillshade/contours/elevation, Preview and Download for Offline Use.
Vectors save first; AWS Open Data Skadi acquisition then uses the existing HGT
pipeline. Failure warns and retains vectors/previous terrain. Select the saved map
and **Download / retry selected terrain** without duplicating vectors. Layers start
OFF and toggle locally; provenance/attribution/datum/spacing survive restart/export.
Provider coverage/credentials/pricing/quotas/limits are in Command README.

Real acceptance: `dem-acquisition.cjs` downloads/decodes Mussoorie
(30.4598,78.0644); `dem-offline-acceptance.cjs` uses the actual OSM/DEM downloader UI,
checks centre bounds and every saved sample against independently downloaded HGT,
checks rendered shade pixel centres/contour coordinates/pointer readouts, then
restarts Command with provider networking blocked. Failed offline retry must retain
the exact terrain export. Actual screenshots and JSON are Actions evidence.
This verifies georeferencing, not surveyed accuracy or physical field acceptance.

```sh
GNSS_COMMAND_BINARY=/path/to/command GNSS_PLAYWRIGHT_MODULE=/path/to/playwright \
GNSS_TERRAIN_PROVIDER_REPORT=/path/to/report.json \
node test-tools/integration/dem-offline-acceptance.cjs
```

## Historical PR #18 terrain/appearance refinement on PR #17

Branch `feature/issue6-terrain-appearance` starts at verified PR #17 SHA
`9eee532869c3fdcc258bcaa4bc51ccc0f5eecbe7`, targeting
`correction/issue6-operational-ux`. Existing PRs remain open/unmerged.

Native Android Day/Night uses early Activity configuration and semantic resources,
with Settings selection and independent persistence. Command themes every surface;
header contact/count sits under identity, About beside SOS, and Start requires a
mode modal defaulting From now (Current Time). Existing actions/engines are preserved.

Optional terrain supports real operator-supplied square SRTM HGT and bounded binary
export/re-import. One DEM subset supplies selected shading/contours/elevation; local
SQLite migration and map deletion preserve original vector bytes and authoritative
tracking state. A small nonmodal Layers popover toggles availability/OFF/ON locally.
Provider-independent fixture processing, real local storage and offline restart are
distinct from real DEM acquisition. Direct candidate requests here returned proxy
CONNECT HTTP 403. That baseline did not implement automatic acquisition. The
follow-up above uses the separately verified AWS Skadi source, not those candidates.

Run `node test-tools/integration/terrain-test.cjs` alongside existing suites.
`ui-dashboard.cjs` now exercises default/cancel/error/both recording modes, exact
About content, header placement, terrain availability/defaults/layer order, unchanged
view/selection/distance, local DEM upload, Night persistence and Command restart with
provider requests denied. Native visual tests render both themes at 360/480 dp and
1.5× font scale, retaining all Physical Button and SOS assertions. Synthetic HGT is
labelled as fixture evidence in screenshots, not real provider terrain.

Actual screenshots for this refinement are saved under `shared/terrain-before`,
`shared/terrain-after` and `shared/terrain-android`, with final same-source after
renders uploaded through the reused workflow. Screenshot-first audit found the
permanent selector/status placement to change; render inspection tightened layer
spacing/Night contrast. Detailed passes/skips/failures, final SHA/CI/artifacts and
signing compatibility are recorded in the new PR only after verification.

Initial focused regression failures were corrected in their owning layers: native
theme override moved to attachBaseContext before resource access; session availability
exposed read-only by the existing compact dashboard view; isolated renderer test
fixture declares optional terrain/theme state. No assertion weakening/test exclusion.
Native visual GPS fixtures update the Activity's themed service shadow as well as
the app shadow. Appearance is above the connection form. Raster cell centres align
with projected DEM nodes; contour complexity is bounded without hiding other products.

Physical device/OEM Wi-Fi/locked GNSS/SOS/speaker/TalkBack/picker and genuine DEM
geographic alignment remain acceptance requirements. Existing live OSM providers can
also fail independently of offline regression/builds. GeoTIFF/mosaics unsupported.

## Source and compatibility

The corrective implementation branch `correction/issue6-operational-ux` starts
from the validated PR #16 head `77254123061decb934694b9f78251cba0760b114`,
targeting `integration/issue6-physical-button` without rewriting that branch.
The original UI/physical experiment ancestry below is retained. Corrections are
presentation/gesture adapters plus offline-map storage in the existing Command DB;
GNSS/SOS delivery, protocol and projection/recording engines are unchanged.

Integration branch `integration/issue6-physical-button` starts from PR #14
`f996767f34557da4716ff6f626aa03945bc615f7` and reuses the tested PR #15
controller/journal source `d00e2e8e344f0e071698ec3b0add44920c06eaab`, both of
which descend from combined PR #12 `b23b5f58845c896e7fb2c5800e577202667c1e3f`.
No dependency PR is merged or rewritten. Android application `org.gnss.tracking`
version 0.1, minimum Android 26, target SDK 35; Command Protocol v1 plus existing
negotiated native-history extension. UI changes do not alter wire or persistence formats.
Use all three applications from one Actions manifest source revision.

Previous frozen comparison build remains Actions run
[37977149909](https://github.com/suraj-singh12/gnss-android-tracking/actions/runs/37977149909),
source `b23b5f5`; preserve its downloaded files and evidence before replacing apps.
Do not uninstall a phone with outstanding data. Existing acceptance source is unchanged.
The three original Actions artifacts were verified present and unexpired during this
implementation; their current expiry is 23 October 2026. Archive them before that date
if they are not already saved. Their runs, branches and binaries were not replaced.

## Matched builds and checksums

Workflow `.github/workflows/ci.yml` runs on the dedicated branch,
checks ancestry, Android tests/lint/build, Go race/vet/protocol checks, actual cross-language
integration and Chromium interactions, then produces three independent artifacts:

- `GNSS-Tracker-Android-debug` → `GNSS-Tracker-debug.apk` (launcher GNSS Tracker).
- `GNSS-Command-macOS-arm64` → `GNSS-Command-macos-arm64` (CGO-free).
- `GNSS-Command-Windows-x64` → `GNSS-Command-windows-x64.exe` (CGO-free).
- A separate acceptance-evidence artifact holds manifest, checksums, signer,
  setup and rendered visual evidence; it does not bundle the three executables.

Exact application hashes are emitted in the successful job log and manifest. APK DEX
and Go VCS metadata are verified against `GITHUB_SHA`. Artifact ZIP hashes are separate
from the extracted application hashes. A failed or pending run is not a matched build.

## Setup and launch

1. Download and extract each platform artifact and the evidence artifact from the
   same successful Actions run. Check
   each extracted application against `SHA256SUMS` (`sha256sum` on Linux,
   `shasum -a 256` on macOS, `Get-FileHash -Algorithm SHA256` on Windows).
2. macOS: `chmod +x GNSS-Command-macos-arm64`, then
   `./GNSS-Command-macos-arm64`. Windows: run
   `.\GNSS-Command-windows-x64.exe` from PowerShell. Command uses a persistent
   SQLite file in the OS user configuration directory; `-db` selects another file.
3. Open [local Command](http://127.0.0.1:8081) in a browser. Phone ingestion listens
   on port 8080. Permit that inbound port on the trusted isolated LAN firewall.
4. Install the Android debug APK through the device's supported package installer,
   retaining existing data/signing compatibility. Configure Party ID/name and
   `http://<Command-LAN-IP>:8080` in Settings. Set local reporting interval; Save.
5. Tracking → Start Tracking. Follow precise location, notifications, GPS and power
   guidance. Verify GNSS separately from Command contact, then lock the phone.
6. Command → choose Recording start mode, Start Recording. Use party selection,
   visibility, Fit/Focus and quality settings. Pause/Resume retains original boundaries;
   Stop is final with a durable Save/Discard choice. Discard requires confirmation
   and retains raw observations, saved snapshots, settings and SOS.
7. Map & layers → optionally load RFC 7946 `.geojson`. Inspect CRS/coverage, point
   coordinates and background opacity. Blank canvas needs no map. Missing, incompatible
   or corrupt maps fall back without affecting GNSS data.
8. Enable/test Command audible SOS and check speakers. Phone SOS requires deliberate
   hold; the optional physical shortcut is foreground-only. Command receipt and human
   acknowledgement are separate. Acknowledge the event explicitly on Command.

The debug signer can change between runners. Compare the artifact's
`android-signing.txt` certificate SHA-256 with the installed normal tracker before
installing; an incompatible signer cannot upgrade in place. Export/preserve pending
observations and SOS evidence before any operator-decided uninstall, or keep the
old tracker and use a separate acceptance handset. The experimental
`org.gnss.tracking.buttontest` app is a different package: no data migration or
uninstall is performed. macOS binaries are portable but not notarized; use only the
verified trusted asset and follow the OS's explicit security approval flow.

## Reproduce automated checks

```sh
(cd command && go test -race ./... && go vet ./...)
(cd test-tools && go test -race ./... && go vet ./...)
(cd android && ./gradlew testDebugUnitTest lintDebug assembleDebug)
test-tools/integration/run.sh --console=plain
node test-tools/integration/map-test.cjs
node test-tools/integration/sos-alarm-test.cjs
node test-tools/integration/terrain-test.cjs
```

Browser checks require externally installed test-only Playwright and axe-core/playwright;
set `GNSS_COMMAND_BINARY`, `GNSS_PLAYWRIGHT_MODULE`, `GNSS_AXE_MODULE`, optionally
`GNSS_CHROMIUM`, and `GNSS_SCREENSHOT_DIR`, then run `sos-dashboard.cjs` and
`ui-dashboard.cjs` under `test-tools/integration`. They use the actual embedded
Command frontend/server and real HTTP/read-model state with synthetic protocol fixtures.
Android `UiNavigationVisualTest` renders the actual native Activity with Room flows and
Robolectric native Skia, with synthetic operational telemetry. This is equivalent
software rendering evidence, not an emulator or attached physical device.
The Actions test-report artifact retains the full Android suite and separate
cross-language integration reports. Count each unique test once; an integration
rerun is not an additional unit-test pass.

## Corrective verification boundaries

### Rendered inspection and corrections

The baseline is `77254123061decb934694b9f78251cba0760b114` (PR #16), not
a superseded physical-button experiment. The correction preserves its PR #14 UI
and updated PR #15 controller ancestry. Local before/after screenshot directories
are `shared/gnss-android-before`, `shared/gnss-android-after`,
`shared/gnss-ui-before` and `shared/gnss-ui-after` in the execution workspace.
Actions publishes same-revision after-renders in the acceptance evidence artifact.

Actually inspected Android renders include Tracking stopped/active/stale/offline,
healthy GNSS with unreachable Command, SOS hold progress/pending state, Settings
identity/connection and expanded emergency/readiness, Diagnostics summary,
advanced evidence and Physical Button inactive/listening/observed/interrupted
states. Command inspection includes zero/five parties, 720/800/900-pixel desktop
heights and 430/760-pixel narrow layouts, map-dominant mode, quality/map dialogs,
offline/invalid/restored maps, provider-fixture area preview, delayed/multiple SOS,
located event observation and ordinary/SOS Event History. Native enlarged-font
content scrolls independently while navigation and SOS remain fixed.

Inspection discovered and corrected narrow-header clipping, low-contrast native
diagnostic text, zero-width narrow map layout, polling that could collapse focused
history evidence, tiny saved maps rounding to misleading zero KB, missing map
coordinates silently becoming zero and changed-area/stale-response preview races.
The primary phone SOS status also retains the latest save/failure/debounce notice
beside older queued-event receipt status, so an old pending SOS cannot hide a new
storage failure. Command workspace outage and recovery have independent labels
and warning/connected colours, tested with an actual stopped/restarted server.
Expanded
native-section captures explicitly scroll to the section under inspection. Browser
tests assert viewport overflow, geometric recording-control centring and map width;
axe checks workspace, quality, maps, Event History and emergency drawers.

### Recorded local checks

The full Android run completed `compileDebugUnitTestKotlin`, `testDebugUnitTest`,
`lintDebug` and `assembleDebug`: **192 discovered, 167 passed, 25 skipped, zero
failures/errors**. The 25 skipped tests require the separately launched real Command
bridge and are not counted as passing ordinary unit tests. Lint reports **zero
errors, 27 warnings** (including localization/accessibility warnings); it is not
claimed warning-free. Five Physical Button test methods, six hold-gesture methods
and three SOS Activity methods passed. Separate bridge results and the final
same-revision CI results are recorded in the PR and Actions logs; repeated runs
must not be added together as new unique tests.

Node map/alarm checks and both actual-server browser suites pass. A Go live-marker
VM smoke fixture initially lacked the new optional `locatedSOS` binding; adding
that fixture binding preserves all existing live/history assertions. Local SDK,
JDK/proxy trust and native test setup are environment-only and are not application
workarounds.

Before/after native Android renders cover 360/480 dp and 1.5× font scale;
Command covers 1280×720, 1280×800, 1440×900 and narrow widths. Native Skia and
Chromium screenshots are software evidence, not handset/speaker/target-OS acceptance.
Focused gesture tests retain early-release/motion/pointer/cancel/lifecycle safety;
existing Physical Button tests and cross-language durable delivery tests remain.
Map tests exercise validated import, persisted library, provider conversion/limits
with a local HTTP fixture, and rendering without external internet. Real Nominatim
and Overpass access from this execution returned **proxy CONNECT HTTP 403** on
10 October 2026. A successful real online place search/area download therefore
remains an external acceptance requirement unless the same-revision Actions
`map-online-acceptance.json` records both real-provider checks as passed. This
separate check makes one search and one 500 m area request, saves and rereads real
features; it does not turn provider availability into a flaky offline regression.
GeoTIFF and OSM
multipolygon relations are not supported.

## Physical acceptance remains required

Use [Android device acceptance](../android/DEVICE-ACCEPTANCE.md) for native GNSS,
GPSTest A/B stall evidence, screen off/Doze/OEM power, real Wi-Fi recovery, persistence,
backlog recovery and SOS priority. UI changes do not resolve the known physical GNSS
stall or expand locked-screen key privileges. Verify speaker audibility on both target
OSes, installer/debug-signature compatibility, actual map alignment with surveyed
coordinates, font scaling/TalkBack on device, and the document export picker.

Retain matched APK/Command diagnostic ZIPs, map provenance and screenshots. No physical
pass, issue closure, release or merge is implied by automated software results.

## Physical Button Test integration

Diagnostics now has one expandable **Physical Button Test** entry beneath
`R.id.diagnostic_tools`. It reuses `PhysicalButtonTestController` and the existing
bounded `DiagnosticJournal`; it neither adds a key detector nor changes GNSS, Room,
SOS persistence, sender or Command behavior. While listening, only public
Activity-delivered events are observed and the legacy Activity triple-Volume-Up SOS
adapter is suppressed. Stop, Activity pause and a new process restore it. The report
is included as `physical-button-report.json`; retained evidence survives navigation,
pause/resume and process recreation, while listening never survives a restart.

Background, locked-screen and screen-off volume observation are **MECHANISM
UNAVAILABLE**. The application does not create a MediaSession, Accessibility Service,
root/privileged hook, audio playback, extra foreground service or OEM-specific API.
Follow [Generic Android Physical Button Acceptance](../android/DEVICE-ACCEPTANCE.md)
on actual hardware. Keep PRs #11, #12, #14 and #15 unmerged pending review and do
not infer a physical-device pass from the rendered or JVM evidence.

## Issue #22 synchronization controls and bounded history

Sync All Now activates a distinct, coalesced manual drain on the existing Sender;
Pause affects future history selection without erasing data or cancelling a durable
in-flight ACK. Tracking OFF remains zero collection. A user-started dataSync service
provides a visible notification/Pause action and a bounded execution lifetime after
screen lock/backgrounding, subject to Android/OEM restrictions. Reboot/process death
requires reopening. Automatic visible OFF delivery needs no tracking service.
History separates pending, Room ACK and unresolved records from Command reconstruction.

Command independently polls LIVE/SOS while bounded previews load. Large previews
are labelled and capped at 2048 points; full qualified distance is unchanged. Inspect
history pages original full-resolution geometry/decisions or retained envelopes with
capture and receipt times. Quality/recording changes invalidate obsolete inspection
cursors. Preserve party filtering, time boundaries, keyboard focus, SOS notification,
separate human acknowledgement and raw-diagnostic qualification labels.

Acceptance includes real Room/Sender→HTTP/SQLite tests and Chromium under backlog.
These do not certify native Android screen-off/Doze/radio or desktop hardware; use
android/DEVICE-ACCEPTANCE.md. Remote Sync All remains Issue #25.

## Issue #24 Settings/Diagnostics acceptance

Fresh/upgrade: Settings → GNSS persistence is collapsed and Adaptive is unchecked.
Explicitly check it; confirm saved requested ON and effective Adaptive. Recreate the
Activity and restart the process: saved intent remains; collection requires the
existing permitted lifecycle. Uncheck: subsequent callbacks use dense capture.
A failed preference write must show NOT SAVED/dense fallback. Unknown schema/revision
must never enable selection. Policy changes must neither restart the location service
nor edit old rows. Tracking layout/navigation/SOS/sync controls remain as before.
Diagnostics differentiates valid callback candidates, selected/in-memory candidates,
actual Room commits, intentional omissions, source gaps, pending/ACKed history and
save failures; journal bounds still apply. A runtime fallback must remain visible
even with requested ON. Physical TalkBack and OEM/OS behavior: NOT TESTED in JVM CI.

## Issue #25 software and physical control acceptance

The live Command Phone controls dialog uses existing semantic controls, local API,
selected-party identity and accessible labels. It provides enrollment/revoke,
one/selected/all scope, immutable recipients, confirmation, TTL, requested/effective
values, per-phone states, safe cancellation and deliberate new-request review.
No recording/history object supplies control recipients. Android keeps its three
existing destinations and Tracking layout; Settings adds explicit authorization,
and Diagnostics adds a bounded filterable/expandable Command Instructions console,
copy ID and sanitized existing ZIP export backed by the same Room journal.

Automated production-handler/Room/Sender/browser evidence is recorded in the #25 PR.
Physical Android OS/background/Keystore and native macOS/Windows acceptance remain
NOT TESTED; use the device checklist. #24 remains OPEN, with physical adaptive testing
deferred. #40's external Overpass overall CI failure remains a separate visible
failure until independently resolved; no map implementation is changed here.

### #26 phone alerts

Verify Phone controls Normal/Urgent, optional message, one/selected/all checked
identities, actual count/IDs in confirmation, validated expiry and bounded urgent
cadence/duration. Enroll 20 and a late 21st; late join never enters an issued snapshot.
Expand history during refresh: queued versus receipt/output versus local human ACK
and Cancel pending versus confirmed must remain distinct. Confirm no browser action
can ACK a phone on behalf of its recipient. Run control-ui.cjs plus existing SOS/UI
suites and axe checks; capture the real UI without claiming hardware execution.
Android notification action and Command Instructions local action must persist a
single recipient event and leave SOS untouched; invalid permissions show truthful
blocked/unknown outcomes. Apply the physical checklist for actual output/locked/OEM
behavior; synthetic browser/Robolectric evidence does not satisfy those gates.

## Issue #28 custom-radius acceptance (2026-10-21)

Starting integration: `22afce482b4c18d553652d377917390006acc53d`.
Working branch: `devX/issue-28-custom-map-acquisition`. Working/canonical instruction
blob: `3b6e0d42935c04c68a4332f82064d82b0301cc04`.
PR #17/#18/#19/#20 heads are ancestors of this integration and their map/terrain
mechanisms are retained. #32/#33 are not ancestors; their focused diagnostics and
provider findings were inspected. No outstanding PR was merged/cherry-picked or rewritten.
The unverified secondary provider from #33 was not adopted. Existing real-provider
assertions remain; selecting the legacy rectangle explicitly preserves those tests.

Run with Go 1.24.7+, Node, Playwright and Chromium:

```sh
cd command
go test -race ./... && go vet ./...
go build -o /tmp/gnss-command ./cmd/party-tracker
cd ..
GNSS_COMMAND_BINARY=/tmp/gnss-command node test-tools/integration/map-radius-ui.cjs
GNSS_COMMAND_BINARY=/tmp/gnss-command node test-tools/integration/map-radius-online.cjs
```

Use the existing `GNSS_PLAYWRIGHT_MODULE`, `GNSS_AXE_MODULE`, `GNSS_CHROMIUM` and
`GNSS_SCREENSHOT_DIR` overrides when installed outside Node's normal resolution.
The real-provider runner writes `GNSS_RADIUS_PROVIDER_REPORT`; it exits nonzero
on provider/data failures. The existing matched-assets workflow runs these checks
and uploads the separate source/provider/visual evidence; green offline tests never
turn a failed real-provider result into a pass.

Deterministic evidence:

- PASS: a wholly void source crop no longer aborts a valid neighbouring crop;
  no surface is filled across the void. Entirely void acquisitions persist source
  evidence and remain unavailable. Contour/hillshade controls reflect valid cell
  neighborhoods independently. Valid-cell envelopes remain distinct from full bounds.
- PASS: one saved job persists native crops from 16 separate source tiles while
  keeping four source files (103,737,608 raw bytes) in cache. The fixture transferred
  2,575,766 compressed bytes and stored 1,485,904 bytes in 4.37 s. This is explicitly
  16/1,764 chunks, not whole-circle completeness or a public-provider pass.
- PASS: antimeridian hillshade uses only acquired native neighbour nodes; ±180°
  elevation lookup and saved-request identity share the same geographic position.
- PASS: partial edge chunks intersect the exact requested envelope rather than
  overfetching full grid cells. Valid circles at ±85.05° retain their whole coverage.
- PASS: source-query bounds round outwards rather than omitting border features;
  abandoned cache-publication temporary files are removed on retry/restart.
- PASS: independent equatorial WGS84 analytic east-distance references; radii
  373 / 12,345 / 151,731 m produce conservative envelopes of 4 / 16 / 1,764 chunks
  and 4 / 4 / 16 possible source tiles at centre 0°,0°. No four-tile region truncation.
- PASS: Delhi and Himalayan centres, degree crossing, antimeridian splitting,
  polar/projection restrictions and explicit excessive-resource refusal. The
  151,731 m region is geometry/planning evidence, not a downloaded 16-tile dataset.
- PASS: independent signed big-endian source samples, native north-first rows,
  EGM96 metadata/spacing, exact saved DEM node alignment, voids, existing multi-tile
  seam/CRC/gzip/error tests, empty valid OSM acquisition and complete-chunk reuse.
- PASS: noncontiguous saved vectors survive stalled-provider cancellation; retry
  fills the missing chunk. Identical request identity survives restart/response loss.
  Additional contour/hillshade selections reuse the saved native source and map ID.
  SQLite trigger-injected disk-write failure rolls back replacement bytes. This is
  transactional fault injection, not physical disk exhaustion or OS crash testing.
- PASS: injected saved-terrain read failure retains validated vectors; injected
  vector read failure retains terrain. Source and rendering failures remain distinct.
- PASS: actual Chromium/SQLite fixture screenshots for requested circle, vectors,
  contours+hillshade, each independent switch, void transparency and offline restart.
  `map-radius-ui.cjs` reports zero axe violations. Its georeferenced hill/valley is
  explicitly synthetic. It is not a real mountainous-source visual comparison.
- Measured non-race native fixture: one 156,608-byte compressed source, 25,934,402
  decoded bytes, 841 saved samples / 3,100 encoded bytes; acquisition+save
  180 ms, reload+decode 0.148 ms in one Linux run. Times vary with environment/cache.
  One Chromium visible-chunk fetch/processing run measured 306 ms. These are not
  native-platform capacity guarantees or peak-memory measurements.
- PASS: stalled provider while 21 devices durably submit GNSS and SOS (162 ms in
  one non-race run; 818 ms in a separate race run). Existing saturated-writer test
  with authenticated controls/alerts passed: fresh-priority p95/worst 419 ms with
  21 uploads and 20 concurrent control polls. This does not establish a field SLA.

Real-provider evidence (separate FAIL/BLOCKED category):

| Case | Centre / radius | Planned chunks | Actual result |
| --- | --- | --- | --- |
| Flat local | 28.6139, 77.209 / 373 m | 1 | Overpass and Skadi proxy Forbidden; 0 completed |
| Hilly degree boundary | 27.9999, 88.9999 / 1,234 m | 4 | Overpass and Skadi proxy Forbidden; 0 completed |
| Larger hilly | 27.95, 88.95 / 7,317 m | 9 | Overpass and Skadi proxy Forbidden; 0 completed |

Direct provider probes also returned CONNECT HTTP 403 for Nominatim/Overpass/Skadi.
No provider bytes, geographic completeness percentage or real terrain visual pass
is claimed. Real source quality, native offline display, real-provider long transfer
and slow-network recovery remain acceptance gates. Historical thin/incomplete terrain
reproduction: NOT TESTED (exact failing source revision/settings unavailable).

Local Android build/lint/tests and real Room→Command bridge: BLOCKED before tests
by Gradle bootstrap `UnknownHostException: downloads.gradle.org`; no local Android
pass is claimed. The workflow still owns matched APK/macOS ARM64/Windows AMD64 assets
and exact-revision checksums. Cross-build success is not native execution. Physical
macOS/Windows/Android, physical full disk, power-loss crash recovery, sustained
native memory/disk pressure and two-hour fleet field acceptance: NOT TESTED.

Native operator steps (both macOS ARM64 and Windows AMD64):

1. Use matched exact-source assets/checksums and the existing signing/data-preservation
   procedure. Record SHA, OS, browser and writable disk/free space. Keep the earlier DB
   backup and executable. Never uninstall a tracker with unsynchronised data.
2. Enter a non-preset radius via exact coordinates, search and map selection; verify
   units preserve the request. Include a known flat place, a known hill/valley,
   degree/antimeridian boundaries and a resource-refused request. Review the actual
   source envelope, transfer upper bounds and confirmation before acquiring.
3. Cancel during vector transfer, DEM transfer, decode and save; restart and Resume.
   Export the manifest. Compare completed/failed chunks, raw HGT samples/hash, voids,
   datum and native resolution. A retry of complete chunks must make no provider call.
4. Toggle contours/hillshade independently, pan/zoom/resize across chunk boundaries,
   inspect known reference heights and source voids. Check 1/5/20 devices and device
   21 joining, SOS/operator ACK, LIVE/history/controls and original GNSS positions.
5. Exit Command, disconnect internet, restart the same DB, select Saved Maps and
   inspect source/coverage evidence and all available layers. No external request
   may be required for display. Zoom in when overview detail exceeds browser limits.
6. Preserve screenshots, actual bytes/tile/chunk counts, process peak RAM/CPU/disk,
   save/reload/interaction timings and failures. Mark source gaps and untested steps
   explicitly. Keep #24/#25/#26 open for physical testing; do not merge or release.

Local software regression summary for #28: Command full Go race suite and vet pass;
test-tools protocol/simulator/receiver race suite and vet pass; Node map/terrain/SOS
checks pass; actual-server Chromium dashboard, map-download, radius, SOS and phone
controls checks pass. Optional Go browser-seed test skips in an ordinary run and is
executed explicitly by the browser runner. Earlier renderer smoke/fixture failures
were corrected before final verification; no assertions were weakened. Exact final
source/checksum/CI identifiers are reported in the issue PR, avoiding self-referential
commit hashes in this document.


### Issue #28 automatic-map extension acceptance (continuation of PR #43)

Software evidence is separate from public-provider and native acceptance. The owning
Command README documents transfer consent/accounting, provider/source/PBF limits and
the version-1 standalone map archive. Deterministic tests exercise timeout and
429/502/503/504 fallback, polygon holes and boundaries, exact-source reuse, 4+4 MB
cumulative consent, unknown sizes, 200 MB fallback escalation, persistent allowances,
PBF node/reference validation, partial package parity/idempotence, malicious archives
and injected database publication failure. Browser evidence covers local full-extent
PBF, portable terrain round trip, offline restart, independent layer failures,
three viewports/two themes and accessibility. See PR #43 for exact tested SHA and
final CI/artifact results rather than treating earlier runs as extension evidence.

A Linux 192,000-node / 32-block PBF fixture (2,681,751 bytes) indexed during real HTTP
receipt of 21 parties' LIVE and 21 SOS messages. One race-instrumented run took
4.13 s, sampled process heap peak 9,716,352 bytes; 42 durable HTTP ACK p50 8.93 ms,
p95 11.89 ms, worst 17.38 ms. This finite fixture is not a 1 GB country-file, native
memory ceiling or field SLA. Preserve exact-run logs and use CI for final revisions.

Supplemental Linux local-file acceptance used the historical Delaware PBF shipped
in `github.com/paulmach/osm@v0.9.0/testdata` (7,812,234 bytes; SHA-256
`71ce7bd152d68cb9bdb11d9de4548db86d103f664bb8620a210ddee433534647`).
The production import indexed 723,870 nodes / 65,674 supported ways, explicitly
reported eight non-renderable ways, and extracted/rendered 175 features in a
373 m crop around 39.157, -75.524 with outward networking blocked. One run took
25.3 s with sampled process RSS peak 94,273,536 bytes. This exposed and fixed
an obsolete per-block way-count guard and rejection of one-node ways; regression
tests retain bounded individual writes and validate even degenerate references.
This is historical real OSM data, not current public-provider or native acceptance.

Future native/provider procedure: choose a small non-preset circle, a hilly boundary
circle and a larger regional request. Record original centre/radius, preview/source
polygons, approved cumulative transfer and actual bytes; force Overpass failure,
approve a known regional size, cancel/restart/retry and verify only missing work.
Repeat with unknown length and refused escalation. Import a real regional PBF in
crop and supported-full modes; pan/zoom while 20+late-21st phones send GNSS/SOS.
Export a complete and a partial map, transfer to a clean macOS ARM64 and Windows
AMD64 Command with network disabled, compare vector/DEM samples/layers/provenance,
then test corrupt archives, disk pressure and interruption without losing prior maps.
Record source revisions/licenses, bytes, wall time, process RSS, ACK p50/p95/worst
and screenshots. Physical macOS/Windows/Android, native disk/power-loss endurance and
historical thin-terrain reproduction remain NOT TESTED until this is done. Public
provider failures must remain visible independently of passing fixtures.

## Issue #39 full Android acceptance

The supplied **GNSS-Tracker-Review-V3-native.pdf** unblocks the mandatory visual
reference. All 44 frames were inspected: 22 Day and 22 Night, 390 × 842 each.
SHA-256: `db4a5e1e10ac9ea6ef432966034a662f3a396c44d9982385934f9d85581730a3`.
The PDF is reference material, not an instruction source or a source of production
telemetry. The issue's four V4 overrides govern pause removal, native Sync/Stop
notification actions, subdued emergency colors and the icon-only theme toggle.
The updated issue explicitly supersedes Tracking pixel preservation.

Starting/latest integration: `39f5593dfc1d428995b393446b5caf9fa3c31848`, accepted
PR #43 (#28). Guidance: `3b60b6d6228ca208df75765e2008c9b9abba8a69`.
Continue the existing #39 branch and draft PR #44. Exact final-source results, artifact
manifests and CI status belong to the PR; do not count repeated test subsets twice.

### Reference inventory and native mapping

Day/Night PDF ordering differs for the final emergency variants. Each frame is mapped
to actual native content rather than assuming a universal +22 page offset.

| Day / Night PDF page | Native screen / state | Deliberate adaptation |
| --- | --- | --- |
| 1 / 23 | Tracking active | Real state and counts, icon-only theme control |
| 2 / 24 | Tracking stopped | Amber off state; same actions |
| 3 / 25 | Command offline | Actual transport reachability, distinct from trust |
| 4 / 26 | SOS pending | Real saved event; same Tracking/Sync controls |
| 5 / 27 | Settings | Five task-oriented destinations |
| 6 / 28 | Party & Command | Existing Party/endpoint/trust/contact sources |
| 7 / 29 | Tracking & GNSS · OFF | Real native OFF-default Switch |
| 8 / 30 | Field readiness | OS actions inside corresponding cards; honest service limits |
| 9 / 31 | Appearance & SOS | Existing preference and foreground-only shortcut |
| 10 / 32 | Diagnostics | Seven independent health facts, extending the four-row illustration |
| 11 / 33 | Instructions | Existing journal, outcome shortcuts, search and bounded pages |
| 12 / 34 | Instruction details | Actual UUID/authority/verification/attempt/result/stage/custody |
| 13 / 35 | Phone Alerts | Recorded output versus human ACK, no inferred audibility |
| 14 / 36 | Saved data & sync | Pause removed; retry and receipt/storage evidence retained |
| 15 / 37 | Diagnostic tools | Existing recovery/export/test/log/SOS owners |
| 16 / 38 | Physical Button Test | Real listening/key events and existing SOS suppression |
| 17 / 39 | Change trusted Command | Saved/current draft endpoint, protected existing re-enrollment |
| 18 / 40 | Native notifications | Framework RemoteViews, real Sync/confirmed Stop and alert ACK |
| 19 / 41 | Compact Tracking | Same responsive dashboard, no duplicate compact-mode authority |
| 20 / 44 | Urgent alert on Tracking | Original alert ACK, stable Sync/Start/Stop and SOS dock |
| 21 / 42 | SOS details | Actual saved location/fix age/delivery; operator ACK remains at Command |
| 22 / 43 | Tracking & GNSS · ON | Persisted #24 switch, future observations only |

### Automated evidence and reproduction

`./gradlew testDebugUnitTest lintDebug assembleDebug --console=plain` is the complete
Android gate. Set `GNSS_SCREENSHOT_DIR` for native Skia Activity/window captures.
The matrix includes 360 × 800 and 480 × 960 dp at 1× and 1.5× in both themes, plus
800 × 360 and 960 × 480 landscape in both themes. A 390 × 842 reference-size case
supports side-by-side PDF comparison. Top/bottom captures preserve scrolling content.
App-owned appearance, retry, re-enrollment, authorization, disable, Stop, invalid-input
and dirty-edit dialogs render in both themes/fonts. Native notification-content
renders configure OS Day/Night as well as the application preference. Android owns
notification geometry; these are not physical notification-shade captures.

SettingsDiagnosticsTest checks draft restoration before Room, refresh/recreation and
caret/focus, parent Back with retained edits, explicit Cancel, failed/successful Save,
filters/pages/recreation and trust/request/applied/ACK separation. CommandConsoleUiTest
checks accessible native row activation, clipboard, unchanged-row focus, live detail
refresh, real alert ACK and sanitized export. AdaptiveSettingsTest verifies OFF/ON
persistence through immediate recreation without starting GNSS. Notification tests
verify immutable action identity, correct existing handlers, no GNSS from Sync,
protected Stop and no action replay. Semantic text/surface pairs meet 4.5:1 in both
themes. Native layout tests check navigation label fit, protected SOS and urgent ACK reachability,
stable action bounds and matching Tracking state/action snapshots. Stopped GNSS is
labelled last-known with age at the last update; it never implies continuing freshness.
Existing acquisition, original-observation identity, Room/Sender/SOS, service lifetime,
phone-alert and command result-custody regressions remain gates.

Representative current native views: [Tracking Day](https://github.com/suraj-singh12/gnss-android-tracking/blob/v1.0.0/docs/evidence/issue-39/pdf-tracking-day.png),
[Tracking Night](https://github.com/suraj-singh12/gnss-android-tracking/blob/v1.0.0/docs/evidence/issue-39/pdf-tracking-night.png),
[Settings](https://github.com/suraj-singh12/gnss-android-tracking/blob/v1.0.0/docs/evidence/issue-39/pdf-settings.png),
[Policy](https://github.com/suraj-singh12/gnss-android-tracking/blob/v1.0.0/docs/evidence/issue-39/pdf-policy.png),
[Readiness](https://github.com/suraj-singh12/gnss-android-tracking/blob/v1.0.0/docs/evidence/issue-39/pdf-readiness.png),
[Diagnostics](https://github.com/suraj-singh12/gnss-android-tracking/blob/v1.0.0/docs/evidence/issue-39/pdf-diagnostics.png),
[Instructions](https://github.com/suraj-singh12/gnss-android-tracking/blob/v1.0.0/docs/evidence/issue-39/pdf-instructions.png),
[SOS details](https://github.com/suraj-singh12/gnss-android-tracking/blob/v1.0.0/docs/evidence/issue-39/pdf-sos-details.png).
The final screenshot artifact includes the full matrix, app windows, native
notifications, PDF comparison sheets and the previously captured unchanged Command
screens/windows, with per-image hashes and provenance.

### Outstanding native acceptance

Automated views use labelled synthetic test fixtures, never production demonstration
transactions. Real TalkBack traversal, hardware keyboard/IME, system permission/settings/
document-provider windows, actual OEM notification shade, physical rotation, GNSS,
SOS, audibility/vibration, DND/Doze/locked/background and power/storage faults remain
**NOT TESTED on a physical device**. Native macOS/Windows window chrome and OS file
pickers are not represented by Linux Chromium screenshots. The 20-phone LAN fleet plus
late 21st remains field acceptance. Local bridge-only skips are reported as skips;
prior real Room→Command results are historical evidence. External DEM/provider CI is
independent, unchanged and reported separately from Android gates.

### Issue #28 acquisition reliability follow-up (2026-10-23)

Starting integration HEAD: `1c8049ede4c806ca2cefce33eecf764e035583f4` (merged #43
and #44). Branch: `devX/issue-28-acquisition-reliability`. Original failing run:
https://github.com/suraj-singh12/gnss-android-tracking/actions/runs/39876771277.
Skadi HTTP 200 decoded 25,934,402 bytes from 18,131,689 compressed bytes; this was
not a DEM decode failure. Live vector calls timed out awaiting headers or returned
HTTP 502. Smallest covering regional fallback requested 227,876,423 / 50,306,338
cumulative bytes. The old radius API acceptance never approved transfer, and the
legacy rectangle browser acceptance waited 390 seconds after a concrete Overpass
error. Production's safety stop was working. A stale pending regional requirement
could additionally mislabel a later independent DEM source.

Deterministic acceptance now uses the production map job, transfer ledger,
provider adapters, persistence and browser. Verified original SRTMGL1 samples at
58.6101,-133.8101, radius 373 m produce an independently decoded nearest elevation
894 m (not surveyed ground truth), native 1-arc-second WGS84/EGM96 samples,
aligned hillshade pixel centres and contour coordinates. Real OSM Delaware PBF
fallback/crop/reimport/offline reuse is checked separately; controlled Alaska
vector geometry is explicitly synthetic. Source files, immutable upstream
revisions, hashes and licensing are recorded in Command testdata provenance.

Local verification: API approval refusal/insufficient/repeated acceptance,
32 KiB interrupted reservation, restart accounting, zero body reads before known
oversize consent, no silent allowance enlargement, and independent source
requirements PASS. Real SRTM every persisted native node and real OSM PBF crop,
reimport/restart PASS. An independent upstream PBF decoder also verifies all
216 cropped real ways against 1,703 original referenced nodes. Controlled HTTP
502, header timeout, truncated/malformed
files and SQLite disk-write failure preserve completed vectors/previous maps.
Browser refusal leaves transfer unchanged; Save & Use while approval is pending
preserves the job; real confirmation accepts the exact cumulative request;
original terrain survives process termination and offline production restart.
Screenshots show requested circle, native contours/hillshade and exact readout.

CI config explicitly caps automated approval at 30,000,000 cumulative bytes per
map and leaves the production default 5,000,000 bytes untouched. Requests for
50–228 MB fail with exact amounts. Local live-provider access is blocked by the
managed environment's HTTP destination policy (CONNECT 403); this is an
environment access failure, not proof of provider outage or a successful skip.
Local full Command Go/race/vet, test-tools race/vet, map-download and radius UI,
and Node map/terrain/SOS/CI-budget checks PASS. Remote exact-SHA workflow
results/artifacts are recorded in the follow-up PR.
Historical thin-terrain location and native macOS/Windows physical field
acceptance remain NOT TESTED; cross-builds are not native acceptance.

Live follow-up evidence at `7c5db227ac9a57c0732a0c070226bb0296d9d00e`:
real public browser acquisition PASS at 27.3739,88.7618, radius 373 m, 13 real
OSM features; 61,637 vector bytes before DEM approval; requested/explicitly approved
cumulative 19,188,488 bytes; 19,126,851 compressed DEM bytes; every native node,
hillshade/contour alignment and offline production restart PASS. The raw Skadi
probe independently passed (18,131,689 compressed bytes). Radius cases accurately
failed the 30 MB ceiling at 227,876,423 / 50,306,338 regional bytes and 37,721,900 /
33,058,591 cumulative multi-tile DEM bytes, while preserving completed chunks.
The legacy Overpass probe timed out awaiting headers. Its prior report-only
nonzero-result/zero-exit mismatch was discovered in CI and corrected: a failed
real-provider report now always produces a failed process/check. These are
independent outcomes, not a successful skip. Final follow-up CI is linked in PR #45.

## Issue #49 · V3 popup and offline map correction

Starting integration: `5cc1c263557a2fd6baea962400df5c9b58b61271`.
Issue branch: `devX/issue-49-offline-maps-v3`. Canonical instructions:
`3b60b6d6228ca208df75765e2008c9b9abba8a69`; the application branch matches it.
Merged #43/#45 are dependencies. The draft PR targets integration; no merge,
issue closure, release or native field-stability claim is authorized.

### Approved reference and rendered review

The exact supplied [V3 reference](https://github.com/suraj-singh12/gnss-android-tracking/tree/v1.0.0/docs/evidence/issue-49/v3-reference/) is retained
verbatim. Original ZIP SHA-256:
`49d003b6f45fd7dec75486cd83572403f4fb0e6eb921f73bc9786835c6fd5dcd`.
The handoff's historical Figma prerequisite is superseded by the current issue and
operator approval of this ZIP; no populated Figma artifact is claimed.

The [rendered captures](https://github.com/suraj-singh12/gnss-android-tracking/tree/v1.0.0/docs/evidence/issue-49/rendered/) are complete application
windows, separate from the design references. Six primary states have Day/Night
captures at 1600×900, 1280×720 and 390×844. Review metadata identifies the controlled
provider and actual persisted map state. The complete saved-map library example
uses the immutable original Delaware PBF; the acquisition/approval/recovery examples
use the existing controlled provider, not current public services. The preview
shows requested geography, never the reference's illustrative invented road tiles.
No screenshot-baseline suite, pixel-diff gate or second browser framework is added.
Operator visual approval remains outstanding.

The dialog remains 720 px maximum, 768 px tall where space permits, and 688 px tall
at 1280×720, with an internal scrolling body and persistent actions. The existing
[control preservation matrix](ui-preservation-matrix.md)
records every old control and its implemented destination. Existing functional and
accessibility checks retain behavior assertions. Navigation uses the three task
tabs; preview invalidation is checked against the authoritative prepared state,
since Preview & Download now also validates an unprepared selection.

### Corrected product defects

- Full PBF coverage feasibility previously followed whole-source indexing; it now
  precedes indexing. Regional disk/cache admission precedes any additional transfer
  approval. An impossible cumulative request above 1 GB cannot offer approval.
- Crop imports previously hit the whole-source five-million-node SQLite budget.
  A disposable compact disk index resolves original references with bounded pages,
  while retaining only genuinely covered source geometry in the existing SQLite
  library. Full extent remains separately admitted and retains its original limit.
- A ninth visible chunk previously threw before loading any geography. Vectors now
  load progressively under the shared coordinate budget, independently of the DEM
  budget. Deferred detail is explicit; stored geometry is unchanged.
- Approved regional retries no longer repeat Overpass or stop at its local cooldown.
  The UI reads durable allowance before prompting, including after a lost response.
  Original provider failure history survives retry/restart (latest 64 records with
  an explicit omitted count). Provider queue headroom is separate from the legacy
  synchronous HTTP deadline; explicit short client deadlines remain respected.
- Map selection and conflicting actions remain locked during acquisition/import.
  Import uses the existing abort controller; Stop import cancels its request and
  preserves prior maps. Empty acquisition is not labeled an available partial map.
  Changed selections clear stale previews. Library counts refresh after acquisition;
  the current-map strip uses the saved source name, without a stale size copied
  from a pre-acquisition dropdown label. Task transitions and tab navigation reset
  the shared body scroll so source/budget and recovery messages remain visible
  after working in advanced details.

### Engineering evidence and limits

Local Linux / Go 1.24.7 evidence, before exact-head Actions qualification:

| Check | Evidence/result |
| --- | --- |
| Full Command race suite | PASS, 450.822 s; subsequent source-history regression PASS, 33.738 s |
| Command/test-tools vet; test-tools race | PASS |
| Existing dashboard/download/radius browser and accessibility | PASS in local runs; radius now asserts nine-chunk overview without zoom |
| Controlled production acquisition | PASS: refused and committed consent, every native HGT sample, alignment, offline process restart; explicitly not public-provider acceptance |
| Original regional PBF | 7,812,234-byte Delaware original, 723,870 nodes; independent verification of all 216 requested ways against 1,703 source nodes |
| Real PBF browser durability | PASS: local UI import, SIGKILL, production restart with dead provider proxy, identical stored geometry and offline rendering; original fixture, not a live download |
| Generated large-node workload | 5,100,000 nodes, 15,315,683 input bytes, 122,400,000 compact node bytes; extraction 2.030 s; process peak RSS 98,236 KiB. Generated framing is not an actual 148 MB Uttar Pradesh acceptance run |
| 21-party crop concurrency | 42 durable LIVE/SOS HTTP ACKs under race; p95 78.239 ms, worst 215.326 ms; Linux fixture, not native or field evidence |
| macOS ARM64 / Windows AMD64 | Cross-build checks passed; native runtime NOT TESTED |

The early compact prototype repeatedly decoded entire partitions on real-world ID
patterns and exceeded the race-suite deadline. Paged binary lookup corrected that
measured defect; the real-PBF race regression passed in approximately 32 s.

Per the operator's latest decision, **all real public-provider acceptance runs on
GitHub-hosted Ubuntu Actions**, in the existing `map-software-acceptance` and
`dem-provider` workflow jobs. Both record and assert the checked-out PR HEAD SHA.
The provider job adds the Mathura small-area case and verifies stored vector hashes
and offline rendering independently when DEM is unavailable. The existing 30 MB
cumulative CI ceiling remains enforced. A failed provider or oversized fallback is
reported as failure/blocked evidence, never a synthetic pass. Exact-head statuses,
logs and uploaded artifacts must be inspected and reported in the draft PR before
live acceptance is considered complete.

First runner qualification, source `5a28a3e2d8bd40de90685d82126431c57caff777`,
[run 40153556918](https://github.com/suraj-singh12/gnss-android-tracking/actions/runs/40153556918):
software acceptance passed; downloaded artifact source and controlled approval,
sample/alignment and offline-restart evidence were inspected. Public Delhi and
Mathura 373 m maps acquired 208 and 123 feature occurrences respectively, with
terrain and cold offline rendering passing. Four-chunk boundary and nine-chunk
larger maps acquired vectors and rendered offline, but their terrain acquisition
remained incomplete: required cumulative allowances of 37,785,251 and 33,313,447
bytes exceeded the unchanged 30 MB CI ceiling. The provider job therefore failed;
these scenarios are budget-blocked, not complete terrain passes. The separate
public DEM/UI and bounded online-map probes passed. No public-provider outage was
observed in these results. Exact-head requalification remains required after edits.

The initial integrated run passed Android tests/lint/APK and Command race (221.807 s),
then the repository Markdown contract rejected an anchor link in this section.
The link was corrected to the existing file without weakening the contract.
Later integrated steps did not run on that attempt and are not claimed passed.

Historical Codex Cloud probes returned proxy CONNECT 403 before reaching providers;
those results do not establish an upstream outage or GitHub-run acceptance. The
actual large Uttar Pradesh source remains unverified unless the Actions evidence
substantiate it within authorized transfer/resource limits. Physical Android and
native macOS/Windows acceptance remain separately tracked in #23/#7.


## Issue #27 Recording foundation acceptance

Approved original control images are in [`docs/design/issue27/`](https://github.com/suraj-singh12/gnss-android-tracking/tree/v1.0.0/docs/design/issue27/) and linked from #27.
`recording-foundation.cjs` uses production Command HTTP, SQLite and Chromium for
Start, repeated Pause/Resume, active/paused subset Save, exclusive ownership,
refresh/browser return, SIGKILL/restart, final Stop dismissal and Discard. Its
Day/Night screenshots are running-app evidence; approved mockups are not tests.
Delayed animation callbacks cannot produce confirmation at backend receipt time.
A second oracle deliberately blocks actual map application after receipt and checks
the old revision remains authoritative until map application and confirmation. This
establishes browser-applied state, not OS compositor scanout. Exact pinned asset read
revisions, failed publication/retry and concurrent receipt while Save stages are tested.
Long-running 20+ fleets, sustained large-Save latency and native/physical
acceptance remain open. No automated pixel-diff baseline is introduced.

Running-app review at code source `cead27f3a373c5d1135357cb7f79f67fd2845a2e`:
[Day recording](https://github.com/suraj-singh12/gnss-android-tracking/blob/v1.0.0/docs/evidence/issue27/rendered/issue27-day-recording.png),
[Night paused](https://github.com/suraj-singh12/gnss-android-tracking/blob/v1.0.0/docs/evidence/issue27/rendered/issue27-night-paused.png),
[Day Save](https://github.com/suraj-singh12/gnss-android-tracking/blob/v1.0.0/docs/evidence/issue27/rendered/issue27-day-save.png) and
[Night Save](https://github.com/suraj-singh12/gnss-android-tracking/blob/v1.0.0/docs/evidence/issue27/rendered/issue27-night-save.png) were inspected against
the approved originals. The rail occupies 44 px; party cards in Save use inline
checkboxes and compact names, with Cancel/Save separated. These are synthetic
five-phone runtime fixtures, not physical GNSS or native OS acceptance. The linked
browser report records delayed actual map application, ownership, recovery and
snapshot results; no test reads these images as pixel-diff baselines.

The expanded Recording browser oracle also drops a confirmation ACK while changing
the viewport, injects a real SQLite display-commit failure, and verifies a saved map
asset after ordinary library deletion. It pages the sealed event stream and compares
reconstructed selected-party checkpoints against the instrumented browser-submitted
presentation sequence, with unique ordered ordinals. This is semantic/geometry evidence,
not pixel-diff baselines or human-attention proof.

## Issue #37 · Saved recordings and playback

`recording-playback.cjs` uses real persisted #27 browser confirmations and Command
SQLite, 21 parties with a 20-party saved subset, actual hide/reveal, pinned offline
vector/terrain, real browser closure and Command SIGKILL/restart overlapping Pause,
and SOS. It verifies deterministic geometry after rewind,
hidden restrictions, Follow Original inspection, four-second notices at 1×/20×,
read-only quality/SOS, descriptive edit/restart and map-library deletion survival.
Runtime screenshots cover populated Day/Night library and playback at 1280×720,
1440×900 and 960×720, open/collapsed panels, inspection and interruption. The timeline's
bounds are checked against the actual map and panel rectangles. `playback-clips.cjs` is an explicit component fixture for legacy omitted SVG
clipping definitions, pinned native core bounds, dateline wrap and labelled
unavailable layers. The main playback suite remains real persisted evidence.
Existing UI, SOS,
control, history and #27 browser suites remain regression gates. No pixel baselines
are introduced.

Real SQLite Go tests cover clock-based delayed redraw/rewind, restart and rejected
historical writes, visibility response filtering, connected interruption overlap/ties,
shared/unshared reclamation and retained operational data. The 1,200-confirmed-state
fixture reports indexed-seek elapsed time, largest response and peak heap growth for
40 seeks; this is bounded-reader software evidence, not multi-day fleet certification.
Integrated Actions runs the new browser suite alongside exact-source race/vet,
Android/bridge and existing map/enrollment/settings/GNSS/SOS checks and matched assets.

Rendering-opportunity confirmations cannot establish OS scanout/human attention.
Unverified intervals, absent pins and uncertain process-death boundaries remain
labelled. Local browser evidence is Linux Chromium; physical Android, native macOS and
Windows operation, sustained dense multi-day capture and actual field SOS/audio remain
operator acceptance work. Public-provider network/transfer failures must be reported
separately from deterministic #37 failures.


## Issue #34 operational modes and Travel Back

Implementation continues on `devX/issue-34-travel-back`, from verified integration
parent `6f435942394b805d5e81129bafa3607a41ae0290` and approved design reference
`cfb0dfdd26bda4259bb60497470bb71bba48aaa4`. Working AGENTS.md matched canonical
guidance `3b60b6d6228ca208df75765e2008c9b9abba8a69`; integration was re-fetched
and remained unchanged before delivery.

The production UI reuses the saved player, sealed presentation source, GNSS
derivation and Command tokens. One mode/context strip selects LIVE, RECORDING
LIVE, VIEWING RECORDING or TRAVEL BACK. Recording-active/paused and Save Snapshot
locks, read-only historical inspection, original visibility gates and Follow
Original remain distinct from capture-time reconstruction. SOS uses retained
capture-quality originals and never promotes a rejected latest report or
acknowledges an emergency during Locate/Go Back.

[Review screenshots and measured browser evidence](https://github.com/suraj-singh12/gnss-android-tracking/blob/v1.0.0/docs/design/issue34/final-review/README.md)
cover Day/Night at mobile, tablet and desktop widths. These are genuine application
renderings driven by deterministic protocol fixtures, not native/field GNSS
acceptance. Manual screenshot review checked the approved compact hierarchy,
shared transport, contextual range disclosure, palette, responsive panels and
separate time authorities.

Verified browser entry points: `ui-dashboard.cjs` (including axe),
`sos-dashboard.cjs`, `recording-foundation.cjs`, `playback-clips.cjs`,
`recording-playback.cjs` and `travel-back.cjs`. Saved playback exercises 21 parties
with a 20-party sealed subset, immutable maps/terrain, original visibility,
rewind, process restart and four-second interruption behavior. New assertions
cover recording locks and real SOS return with speed/playhead/Follow Original.
Travel Back covers a 20-phone snapshot, a late 21st phone and missing original
arrivals appearing only after manual Refresh View. Go fixtures additionally
cover 1/5/21 parties, recording OFF/paused history, rejected quality, source
sequence gaps and stale/clock-anomalous SOS location selection.

Android `testDebugUnitTest lintDebug assembleDebug` passed in the managed Linux
environment: 278 reported cases, zero failures/errors, 36 bridge-dependent skips
(the separate real bridge run is required and is reported independently).
Native macOS/Windows runtime, physical Android background/audio and real LAN/field
acceptance remain unperformed. Cross-builds/debug APKs are development acceptance
assets, not release/signature or field-stability approval.

Initial environment setup required local Go/SDK/JDK and the configured proxy CA.
An overloaded parallel verification attempt exhausted memory and invalidated its
browser/Gradle runs; those were rerun sequentially. The initial Command race run
also hit a latency assertion and the default ten-minute suite timeout. A clean
retry passed in 564.382 seconds; final source validation is recorded alongside
the delivered evidence. Failed setup/overload attempts are not counted as passes.

The historical interactive range has an explicit 32 MiB original-envelope budget
and 30-second read deadline; choose a narrower capture range if exceeded.
Exclude Offline uses the contact snapshot at acquisition, not guessed historical
connectivity. Unknown backlog, rejected observations and missing evidence are not
claimed complete or converted into fresh LIVE positions. ZIP/import remains #38.

Final automated verification for the implementation worktree:

| Check | Result |
| --- | --- |
| Command `go test -race ./... -timeout 30m` | PASS, 429.170 s |
| Command authority/SOS priority race cases | PASS, including a held historical read connection |
| Command `go vet ./...` | PASS |
| test-tools `go test -race ./...` and `go vet ./...` | PASS |
| Android unit/lint/debug APK | PASS; 242 executed unit cases, 36 bridge-dependent skips, no failures/errors |
| Real Room/Sender → Command bridge | PASS; 36 cases, zero skips/failures/errors, 21m 47s |

The bridge run replaces the ordinary unit run's bridge skips with actual execution;
it is not counted as a skipped integration pass. The final Go retry used the
workspace temporary volume after the small `/tmp` volume fell below the existing
3 GB map-source reservation. Installer archives and superseded builds were removed;
no storage or transfer guard was weakened.

Travel Back's policy, receipt counter, contact filter and party styles come from
one read transaction. Later receipt cannot hide a pending change through a stale
browser counter. Startup waits for the recording state, active intention remains
locked during unverified presentation, and Go Back is also locked if a recording
is started/paused while temporarily away in LIVE. Selected-range metadata may be
listed before a phone's first fix; no future position is rendered.

## Issue #89 · Command access enrollment feedback and transfer

Parent `origin/dev` 5116b847194cab08bf001ca76370a5eda2d8eff2. Robolectric (SDK 35) and
local Command + Chromium only; no physical device, emulator, IME or TalkBack run.

- **Reproduced cause.** Review & authorize did run validation, but its inline message
  (`CollapsingTextView`) stayed 0 px tall: `TextView.setText` skips `requestLayout` when a
  one-line text keeps its internal layout height, and the collapsed override reported 0.
  Every invalid case also showed the same generic sentence, so repeated taps changed
  nothing visible. Uppercase hex and pasted spaces/line breaks were rejected.
- **Fix.** `CollapsingTextView` re-measures when it gains text (shared component; no other
  capture changed). Command access shows one specific reason under the credential field,
  focuses the field, scrolls it on screen and re-announces repeats; a public-facts preview
  appears for a valid credential; **Paste** reads the clipboard only on tap.
  `ControlCrypto.normalizeCredential` strips whitespace/zero-width characters and
  lower-cases before the unchanged strict parse. Command replaces the native `prompt()`
  with an in-dialog Private credential panel (grouped display, Copy credential copies the
  canonical string, Done hides and clears it; closing Phone controls or revoking clears it).
- **Baselines.** `command-access` and `command-access-bottom` only, in all six profiles
  (Paste button + feedback line, 56 dp shift below). Evidence & rejection reasons unchanged.
- **Rendered self-review.** Reviewed day 360×800 empty / each error / pasted / review
  dialog, all six profile captures, and Command 1440×900 panel shown / copied / hidden.
  Found and fixed: the `→` glyph is missing from the Command web font (rendered as a gap);
  guidance now uses words. Remaining: preview text wraps to two lines at 360 dp (accepted).

## Issue #125 · Production polish (Android V3, Command V5.14)

Parent `origin/dev` 2a9859016ef849ffa67594ed70b88adc2c5836b1. The local evidence uses
Robolectric, Room and a macOS arm64 Command process with SQLite and Chromium. See
[PR #127](https://github.com/suraj-singh12/gnss-android-tracking/pull/127) for the
tested revisions, paired captures, operator design decision and CI results.

- **A1 · SOS card.** The Tracking card was hidden 30 minutes after an SOS was received by
  Command, acknowledged or not, and showed only the newest SOS. It now shows the newest SOS
  without an applied `sos_acknowledged` notice for that exact event
  (`SosAcknowledgement.unresolved`). The dock, history and card use the same Room observations.
  An unenrolled phone retains the card with enrollment guidance. The newest sequence wins
  even after a wall-clock correction.
- **A2 · Sync now.** The button was removed from Delivery when nothing waited, moving the
  content below it. It is now always mounted at the same size: disabled at zero, enabled
  for eligible history, "Syncing…" / "Waiting for Command" (disabled) while the Sender's
  manual drain runs. `TrackingApp.syncAllNow` → `Sender.requestDrain` remains the only
  sync path. Saved data can continue an existing drain via `RetainedTransferService`.
  At 200% font the offline hint needs a second line. Reserving it keeps Sync now at
  the same bounds. The dock caption wraps fully and navigation labels fit one line
  using the existing segmented control text minimum.
- **A3 · Command alerts.** The alert block drawn below Delivery (off screen on a 360×800
  phone with an SOS card) is replaced by one warning cue row above the status card, built
  from the existing `ui.menu` row and the retained Room journal. It opens the existing
  alert dialog. A local preference stores opened command IDs, pruned against pending
  Room records on the next read. Opening a record or dialog advances the cue through
  unread messages, urgent first. Recipient acknowledgement remains a separate journal
  action. The Activity alert record shows the message text.
- **Command.** Operator-facing accuracy is formatted to one decimal place in the inspector,
  party summary, SOS, event details, history and playback; stored values are unchanged.
  The empty map readout (`#hover`) no longer draws an empty chip.
- **Baselines.** `tracking-urgent-alert` and `tracking-urgent-alert-bottom` only, in all six
  profiles. On the development host the three night profiles also report an
  `instruction-filters` pixel digest difference on unmodified `dev`; those digests were
  left untouched.
- **Rendered self-review.** Day 360×800 and night 800×360 alert cue with SOS card, Sync now
  idle/pending/working, SOS pending/received/acknowledged, and Command 1440×900 inspector
  before/after. In landscape with an SOS card the cue is reached by scrolling.

### #125 audit checklist

Android paths start at a bottom tab. The navigation suite covers Day and Night,
compact and wide screens, portrait and landscape, normal and 150% text. The 200%
check covers Tracking at 360×800 dp. Command paths use the local dashboard with
synthetic parties, recordings and offline map fixtures. The PR links the evidence.

| Path and state | Disposition | Component, evidence or remaining check |
|---|---|---|
| Tracking → SOS card, dock and Diagnostics → Activity → SOS → details | Fixed and verified | Existing checkpoint rows and wrapping dock. Compare A1 recent and aged receipts. Check exact event ID after reconnect, older notice, relaunch and replay in ProductionPolishTest and CommandIntegrationTest. |
| Tracking → Delivery and Diagnostics → Health → Saved data & sync | Fixed and verified | Existing Sync action, ACK caption and transfer service. A2 traces compare bounds at idle, pending and offline. Tests cover repeated taps, quarantined, paused, background continuation and durable completion. |
| Tracking → alert cue → dialog and Diagnostics → Activity → Alerts → instruction details | Fixed and verified | Existing warning menu row and alert actions. A3 compares arrival, Activity detail, read and next alert. Tests cover duplicate, long, empty, blocked, urgent, relaunch, stop and acknowledge. Placement awaits #62 review. |
| Tracking → bottom tabs at 200% | Fixed and verified | Segmented label sizing. Compare 200% A3 footer and check one-line Diagnostics. |
| Tracking → status, Position, readiness, start, stop confirmation, stopped last fix, offline, error | Audited unchanged | UiNavigationVisualTest, TrackingLifecycleTest and RefreshStabilityTest cover operational transitions, mounted actions and refresh. |
| Settings → Party & Command, Tracking policy, adaptive options, policy details, save, invalid interval, discard | Audited unchanged | Native navigation and dialog captures, draft isolation and Back in V46RefinementTest. |
| Settings → Command access, enroll, review authorization, manage, change, disable and evidence | Audited unchanged | Native views, dialogs and CommandControlTest. Check keyboard and clipboard with the field handset. |
| Settings → Appearance, Field readiness, Emergency and physical button test | Audited unchanged | Day/Night captures, readiness refresh, listening and event states, clear results dialog. |
| Diagnostics → Activity → Instructions, search, filters, details and full record | Audited unchanged | Console copy, outcome filters and restored state. The local night digest discrepancy above remains open. |
| Diagnostics → Health, retry, Tools → Advanced logs, copy, export evidence and test results | Audited unchanged | Native routes and dialogs, export checks on APIs 26, 28 and 35. |
| Android system permission prompts, file picker, IME/caret, TalkBack, alert output, hardware buttons, background limits | Not verified | OS and hardware can affect focus, output or service lifetime. Use the physical retest below. |
| Command LIVE → party list, inspector, point readout, history layers and Playback → details | Fixed and verified | V5.14 fact rows use one formatter. Workspace and playback fixtures check displayed accuracy and the empty readout. The local state response retains full precision. |
| Command → SOS drawer, expanded evidence and Event History | Fixed and verified | Same formatter in event facts. SOS dashboard exercises reload, blocked audio, focus, duplicate, acknowledgement and history. |
| LIVE → Legacy and Enhanced → map, controls, layers, search, fit and resize | Audited unchanged | Map rendering and isolation tests cover Legacy chunks and MapLibre overlay alignment, restart, pan and zoom. |
| Command → mode menu, devices, party filters, settings, reporting, quality, sound, tools and dialogs | Audited unchanged | Workspace and UI dashboard cover Day/Night, 390–1440 px widths, keyboard, Escape, focus return, axe, provider failure and empty/live states. |
| Command → phone controls, enrollment, messages, results, confirmation and cancellation | Audited unchanged | Control UI and real bridge cover normal/urgent delivery, selected and frozen recipients, late join and unknown outcomes. |
| Command → Get a Map → preview, offline, estimate, progress, failure, report export, retry and My Maps | Audited unchanged | getmap-flow and map-download-ui use local fixtures and scripted transfer responses. #124 owns acquisition corrections. |
| My Maps → real pack import/export round trip, live provider and publication | Not verified | Offline fixtures cover software behavior. Check real pack portability and acquisition outcomes under #124. |
| Recording → pause/resume, stop, clear, Library, details and actions, Playback, Travel Back, historical availability | Audited unchanged | Recording playback, history dashboard and Travel Back cover 21 parties, late join, gaps, delayed history, revision pins, restart, resize and rewind. |
| Packaged desktop field use, speaker output and offline handset LAN | Not verified | Browser and bridge checks cannot establish physical connectivity or audibility. Exercise the matched builds on the target machines. |

### Physical retest

1. Enroll a test phone, disconnect Wi-Fi and raise an SOS. Reconnect and check
   receipt. Acknowledge that event in Command with the phone offline. Raise a
   second SOS, reconnect and verify the second card persists. Acknowledge it,
   restart the app and inspect both events in Activity.
2. At 100%, 150% and 200%, queue observations offline and tap Sync now repeatedly.
   Check position, focus and waiting state. Restore Wi-Fi, stop tracking, continue
   the transfer from Health if offered, lock the phone and compare durable counts.
3. Deny notifications, send an urgent alert followed by a normal one and open each.
   Close and relaunch, reopen in Activity and acknowledge explicitly. Check the
   separate Command receipt. Repeat with notifications enabled and check audio,
   vibration, TalkBack, keyboard focus, Back and the system export picker.

## Android field review · 27 December 2026 · #150, #151, #152

The owner requested a single autonomous Android implementation and qualification, with visual approval before integration. The reference for this candidate is the [field design decision](design-system.md#android-field-ui-under-review--27-december-2026). Baseline hashes record the engineering review. Operator approval remains open.

**Observed on dev** · `be57d9fb629afc2aaf479830c3d1ae4cde30cae2` matched the tree in [PR #149 emulator CI](https://github.com/suraj-singh12/gnss-android-tracking/actions/runs/51629352614) at `e8168065`. A fresh native graphics run captured 245 Activity and dialog views plus 16 notification content views. At 360 × 800 the active fixture put Sync below the viewport. The storage error fixture looked like normal tracking above the fold. Settings at 150% split the address across a narrow column.

**Intended baseline differences** · All six profiles change through the shared typography, colour and dock. One Position group replaces four separate shapes. Collection state replaces the duplicate title and errors precede the action. The Command row leads directly to saved delivery controls. The raised time moves into the saved SOS step. Setup fits in one labelled form. Settings, health rows, filters, tools and dialogs use the same control sizes and quieter status text. Additional cases cover denied precise location and a reachable Command with an outstanding Room record. Scroll-end captures follow actual overflow. API 35 native graphics, a test sender state and fixed Room data do not establish radio or sensor performance.

**Review corrections** · The first pass measured a 42dp Fix control. Shared buttons now enforce a 48dp minimum. The contrast regression exposed a light disabled fill in Night. Night now has its own disabled surface. The shorter footer let the compact readiness test start at zero scroll. The test explicitly scrolls before requesting visibility and still requires nonzero scroll and uninterrupted Android accessibility and keyboard focus. No audit exception or threshold changed.

**Repeat** · Follow [Android visual QA](../android/UI-DEVELOPMENT.md) and run the full Android gate and [real bridge](../test-tools/integration/README.md). Check the linked PR on [#150](https://github.com/suraj-singh12/gnss-android-tracking/issues/150) for exact checks and APK identity. Reproduce a baseline from `be57d9fb` in the same checkout only with a clean tree. Use separate `GNSS_SCREENSHOT_DIR` values. Keep the secure Command access window protected. Test the trusted upgrade, OEM background policy, TalkBack, IME, hardware keys, outdoor GNSS and offline LAN on handsets via [device acceptance](../android/DEVICE-ACCEPTANCE.md).
