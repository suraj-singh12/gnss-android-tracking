# GNSS Android interaction proposal

Issue [#119](https://github.com/suraj-singh12/gnss-android-tracking/issues/119) · Operator review v1 · Design approval required under [#62](https://github.com/suraj-singh12/gnss-android-tracking/issues/62)

Baseline `76cabab69ff4aa6dca8432d2856127bd0d5eda6a`, tree `6db4ad2ba5bfcd6c4d67bbe11c98baae8e222ab3`. Remote `dev` and the [#115 physical-test candidate](https://github.com/suraj-singh12/gnss-android-tracking/issues/115#issuecomment-7613347765) resolved to this exact source. The repository's canonical `AGENTS.md` was identical on the inspected main and dev revisions. Android V3 and the later approved changes are the design authority. [V3 prototype](https://github.com/suraj-singh12/gnss-android-tracking/blob/76cabab69ff4aa6dca8432d2856127bd0d5eda6a/docs/design/approved/android-v3-simplified-interactive.html) · [Android UI guidance](https://github.com/suraj-singh12/gnss-android-tracking/blob/76cabab69ff4aa6dca8432d2856127bd0d5eda6a/android/UI-DEVELOPMENT.md) · [Preservation matrix](https://github.com/suraj-singh12/gnss-android-tracking/blob/76cabab69ff4aa6dca8432d2856127bd0d5eda6a/docs/ui-preservation-matrix.md)

[Download the interactive comparison](index.html) and open the saved HTML in a browser. It contains the selected baseline images and the clickable proposal. The left pane labels each provenance and fallback. The right pane is a simulation with synthetic data. The browser layout checks are separate from Android accessibility and rendering checks.

## Proposal for approval

| Change | Current behavior and rationale | Proposed interaction |
| --- | --- | --- |
| Tracking hierarchy | Position occupies two rows above Delivery. On compact and large-text layouts the operator can see that tracking started before they can see whether Command received anything. The hero repeats “Command unreachable” when Delivery already says “Unreachable.” | Put Delivery immediately under the status and the existing Start/Stop action. Put Position directly below Delivery, retaining its four tiles. Keep the existing placement and priority of SOS and setup attention. Use “Saving on phone” in the active hero when the existing state warrants it. Keep the exact reason in Delivery. |
| Delivery wording and recovery | “On phone” and “Delivered” need context. “Last ACK” is a transport term. A blocked or retrying message can replace the last receipt line. The existing Saved data alias selects Health and leaves the recovery section below the overview. | Label the counts “Waiting on phone” and “Delivered to Command.” Say “Last Command receipt” with the existing timestamp, or “No Command receipt yet.” Show automatic-retry guidance with the relevant state. Present a recovery action when blocked or paused. It opens the existing Health recovery section directly. The existing SOS delivery-error attention link uses the same destination. |
| Health recovery | Health already has seven readable summary rows. Saved data, Retry and Export are in the section below. To reach it from Tracking an operator may have to infer a route from the status text and scroll. | Make the existing Sync row a labelled action to the Saved data & sync section, maintaining its current summary and state. Scroll inside the existing native container and focus the section heading for accessibility. Keep all seven Health rows, the inline recovery section, records and Tools in their current destinations. |
| Field readiness | Each problem row uses a visible “Fix” button beside the requirement. The system destination is in its accessible name only. Competing horizontal widths can compress the requirement at larger text. | Label each unresolved action by what it immediately does. Give the button its own line within the affected row, with a 48dp minimum target. Keep the requirement, current status, peer dividers, Needs attention / Ready grouping and Recheck. Explicit labels are “Allow precise location,” “Open Location settings,” “Allow notifications” or “Open notification settings” as applicable, “Open Battery Saver settings” and “Open battery settings.” |
| Party & Command validation | Saving an invalid URL opens “Check settings” and repeats the same message under the Save bar. The operator must dismiss the dialog before editing. | Show the existing validation reason next to the first invalid field and focus that field. Keep the typed draft, Save and Cancel, the existing URL/label rules, and any storage failure feedback. A blank address can still be saved; Start retains its existing address requirement. |
| Update stability | The source and measurements below distinguish unchanged data from refresh work and meaningful changes. | Keep mounted rows and use unchanged-value guards and one presentation owner for the visible fields covered by the reproduced churn. Change a readiness row's membership only when its readiness changes. Preserve the current scroll, focused view, input contents, caret and selection where the control remains available. A genuinely resolved action may disappear, with focus moving to its resulting row/status. Preserve the service, Room and SOS update cadence. |
| SOS wording | The current timestamp can appear under both “Raised” and “Saved on phone.” The approved three checkpoints already communicate the difference between local save, Command receipt and operator acknowledgement. | Remove the repeated timestamp line and keep the timestamp under “Saved on phone.” Preserve the 1.2-second hold, release-to-cancel, keyboard/accessibility activation, volume trigger, success feedback, return to Tracking, independent dock status and all three checkpoints. |

The mock uses the production Day/Night role values, card, row, button and pill geometry, text roles, the four position tiles, the 48dp minimum and the same anchored SOS and tabs. Implementation reuses existing `NativeUi` components. The comparison has browser controls for Day/Night, 100%, 150% and 200% text, and delivery, readiness and SOS states. The left pane uses the closest captured profile and names it. Existing Android UI remains the authority for the exact native font, insets, system surfaces, switch and framework dialog rendering.

## Tasks and discovery

Counts are deterministic interactions, based on visible controls and route behavior in the stated fixture. A scroll is shown separately. Time-to-comprehend and mis-tap rates require a physical operator trial.

| Task | Current | Proposed |
| --- | --- | --- |
| Read local recording and delivery | Read the hero. Move past four Position tiles, then scroll when Delivery is below the fold. | Read the hero and the immediately following Delivery card. Position is the next section. |
| Recover a paused or rejected send | 2–3 taps and one or more scroll gestures. Tap Diagnostics, select Health if another segment is active, scroll to Saved data & sync, then open Retry. | 2 taps with no section search. Open saved data & sync directly from Delivery, then open the existing Retry confirmation. The Health Sync row offers the same direct section access. |
| Fix background activity limits | Tap Tracking attention, find the relevant readiness row, tap “Fix.” | Same number of taps. The button identifies the Android destination and remains fully readable at large text. |
| Set a Command address | Settings → Party & Command → Address → Save, or use the existing Tracking attention row. | Same destinations, input and Save/Cancel behavior. After an invalid Save, correct the focused field directly and Save again. The explicit dialog dismissal is removed for input errors. |
| Stop collection | Tap Stop Tracking, then confirm. | Same two actions and dialog protection. Saved pending messages keep their existing local retention and sync behavior. |
| Read SOS outcome | Read the three checkpoints. | Same three checkpoints. The local save time appears on its checkpoint. |

## Dynamic states and ownership

| State | Presentation and invariant |
| --- | --- |
| Starting / stopping / stopped | Preserve the existing transition copy, enabled state, Cancel when applicable, confirmed Stop and stored-queue visibility. No apparent running state before the service confirms it. |
| Fresh / stale / unavailable | Preserve the GNSS provider, clock checks and freshness limit of `max(30 s, 2 × effective interval)`. Update current accuracy and age promptly. Stopped still displays Stopped. |
| Command address missing / not checked | Show “Not set up” or “Not checked yet.” The configured address and sender response determine these states. |
| Reachable / unreachable / waiting for receipt | A real Sender response controls reachability. The queue and receipt are separate facts. Keep prior receipt time readable and distinguish automatic retry from blocked delivery and a requested sync from completed delivery. |
| Backlog / unresolved / delivery paused | Counts remain Room-derived. The app exposes existing Sync, Retry, status, detailed counts and export. Preserve genuine backpressure and explicit retry authorization. |
| SOS saved / Command receipt / human acknowledgement | Separate checkpoints. A matching applied #87 notice is required to show operator acknowledgement. An unenrolled phone keeps the explicit enrollment limitation. Preserve paused/rejected delivery and no-address reasons. |
| Alerts, retained data and exports | Keep output-attempt, recipient acknowledgement and Command custody distinct. Keep filter outcomes, export status/cancellation and evidence intact. |
| Loading, error and long values | Preserve the visible points of loading and error, truthful no-fix and no-receipt states, validation, long data access, explicit recovery and font scaling. Main content scrolls with SOS and tabs in the native shell. |
| Typing, lifecycle and accessibility | Preserve draft, focus, caret, selection, Back, rotation restoration, IME insets, announcements on meaningful events, and notification entry/confirmation. Avoid reannouncing identical state. Test TalkBack and external keyboard separately from accessibility-tree inspection. |

## Surface audit

| Surface | Decision | Evidence / reason |
| --- | --- | --- |
| Tracking and GNSS detail | Improve | Baseline Tracking places Delivery below Position; short/large views need scrolling to see transport status. Four tiles retain live fix, accuracy, age and battery. |
| Settings landing | Keep layout, improve update stability only if warranted | Three existing groups and one-tap child destinations already work. A signature is already checked before the list rebuild. Review row identity on displayed changes, with any implementation coordinated with #118. |
| Party & Command | Improve validation feedback | The local Android emulator showed “Check settings” over the same invalid-URL message underneath. Move input feedback to the field, preserving the draft, canonical validator, and Save/Cancel. Back dismissed the IME and kept the entered draft. |
| Tracking policy | Keep | Existing interval presets, custom input, adaptive storage and In effect reporting preserve local vs applied policy and revision. Only duplicated identical writes to stable text are candidates for presentation changes. |
| Field readiness | Improve | Generic “Fix” controls do not identify the destination visually. Existing app settings, permission and device policy actions stay authoritative. |
| Emergency and Appearance | Keep | Emergency already puts shortcut and protection together. Appearance already uses a one-level System/Day/Night choice and resolves notification colors from the same owner. |
| Command access and evidence | Keep in #119 | Current secure-window behavior and #89/#90 flow inspected through UI hierarchy, source and targeted synthetic tests. Short-code workflow and access-specific improvements belong to #118. |
| Diagnostics Health and Saved data & sync | Improve | Overview is useful and already grouped. Provide an explicit one-action jump to recovery in the same scroll container. |
| Diagnostics Activity, record sheets and filters | Keep | Separate search, categories, outcomes and evidence. Unchanged records need to preserve focus during telemetry. Guarded record rebuilds need a people-visible failure before changing this route. |
| Diagnostics Tools, physical-key test, Advanced logs | Keep | Existing progressive disclosure already separates recovery from tools and grouped, selectable technical evidence. Preserve Copy and Export. |
| SOS dock and status | Keep dock, improve repeated text | Independently visible safety surface and explicit three-stage status. Fixed dock and confirmation behavior stay as approved. |
| Notifications, permissions and dialogs | Keep | Android owns the shade, permission and file-picker UI. Existing notification actions enter the same app paths. Keep action confirmation and notification privacy. |
| Navigation, input, scrolling | Keep interaction model, improve evidenced stability | Keep three native tabs and one-level Settings, secure flow behavior, drafts and OS back. Direct scroll-to-section fixes a discovery problem without opening a parallel screen. |

No surface needs redesign.

## Flicker investigation

**Reported operator flicker · NOT REPRODUCED.** The clip, affected screen, trigger and device details are unavailable. The operator was asked for the clip or exact steps, phone model and Android version. The following controlled reproduction is independently actionable. It does not identify the cause of the operator's report.

**Readiness focus loss and repeated presentation work · REPRODUCED in the native View test harness.** The test mounted the exact baseline Activity with a configured synthetic party, placed focus on a readiness Fix control, then emitted six valid tracking states that differed by GNSS fix age. The same readiness view detached and reattached **18 times** (versus 0 over the idle sample), and its input focus moved off the control. Five tracking-service TextView writes were identical to the prior value. The hero's text watcher saw 24 assignments, including transient “Tracking on” → “Tracking” changes during a single UI presentation. The Settings landing row stayed mounted during the same sequence. A Party & Command draft kept its text, focus and caret at offset 4 through four additional ticks. A watcher observes intermediate values before the draw, so it does not show that those strings were rendered as alternating frames.

The source confirms two separate paths. `renderSettingsLanding` uses a signature before clearing its groups. The general refresh calls `renderReadiness` and unconditionally clears both readiness groups before reattaching each row. The combined Room and operational collector calls the V3 repaint through more than one path and briefly writes legacy text to shared visible owners. The service readiness watcher runs even on an identical value. The Tracking attention list already compares the item tuple before rebuilding; the initial Health list removal is part of one-time layout assembly. These latter paths do not support a blanket removal of `removeAllViews`.

After approval, preserve row identity on unchanged readiness inputs and remove intermediate same-emission writes for the affected status views. Compare idle, live fix/age, ACK/connectivity, SOS and active input using the same fixture. Require stable scroll, reusable view identity, no focus loss or duplicate announcements for unchanged facts, and immediate real state changes. Use same-device recordings and frame metrics for any physical visual symptom, and inspect navigation or actual control disappearance separately.

**On-device frame timing · BLOCKED in this environment.** The API 34 guest ran without hardware acceleration and showed system ANRs during cold boot. The exact-SHA app ran and produced screenshots and a navigational recording. The separate instrumentation confirmed service startup in Android logs, but did not return a completed timing sample before its bounded timeout. A hardware-accelerated emulator or the original physical phone is needed for comparable frame timing. The field flicker remains unconfirmed.

## Evidence reviewed

| Evidence | Result |
| --- | --- |
| Installed Android 14 CI tour, exact SHA | **PASS.** Day/Night at 100% and 150% on API 34, `sdk_gphone64_x86_64`, 1080×2400 at 420 dpi. Reviewed Tracking, Settings and all six child routes, Health and recovery, Activity and its type filters, Tools, screenshot metadata and Android accessibility-tree bounds. Secure Command access produced zero-byte images; hierarchy and dedicated synthetic tests were used for that route. [Existing CI job](https://github.com/suraj-singh12/gnss-android-tracking/actions/runs/48600299993/job/149344304393) · [Original captures](https://github.com/suraj-singh12/gnss-android-tracking/actions/runs/48600299993/artifacts/16433305183) · [Contact sheet](baseline-contact-sheet.png) |
| Local exact-SHA Android 14 installation | **PASS for the captured screens.** Local debug APK SHA-256 `2d29cd33138b204e0ea984d86b66a8f4ea9417727d93ef248de43dbd51d0f195`; APK DEX contains the full source SHA. Opened Tracking and Settings and inspected Party & Command, its system IME, Back, draft, and invalid input dialog. The cold software emulator had system ANRs and slow acceptance of injected input. These host observations are distinct from the field report. [Keyboard](local-party-keyboard.png) · [Wrong-address comparison](comparison-party-validation.png) · [24-second baseline walkthrough](current-interactions.mp4) |
| Android 35 native View regression | **PASS.** 9 baseline tests across the visual six-profile suite, contrast, dialogs and notification rendering. 25 focused tests across enrollment, SOS success, SOS acknowledgement, control and tracking notification. The exact-SHA Android app built with JDK 17 and SDK 35. No existing test or stored baseline was edited. |
| Controlled dynamic screenshots | **PASS.** Day and Night, 18 captures with explicit no-fix, fresh, stale, waiting, delivered, blocked, and four SOS conditions including an applied matching notice. These are native Views with fixture state, independent of GNSS hardware and the Command acknowledgement wire path. [Fixture and trace probe](probe/README.md) |
| Design simulation | **PASS.** 36 theme/scale/route layout combinations plus 360 px browser viewport. Checked touch geometry, text wrapping, keyboard hold/release, cancel/confirm, recovery focus, draft/error focus and SOS checkpoint truth. [Tracking and delivery](comparison-tracking-pending.png) · [Night SOS](comparison-sos-received-night.png) · [Large-text readiness](comparison-readiness-large-night.png) · [Health link](comparison-health.png) · [Saved data & sync](comparison-saved-data.png) |
| Physical phone, outdoor readability, TalkBack and field recording | **NOT RUN.** Android accessibility-tree and contrast checks and simulated keyboard tests do not certify TalkBack behavior, physical readability or OEM lifecycle behavior. |

The baseline walkthrough shows the invalid address dialog, dismissed validation with the draft retained, Settings navigation and Field readiness. The software-emulator capture averages about 1.7 recorded frames per second and is limited to navigation evidence.

The CI hierarchy places the Delivery heading around 459 dp down the first Day view at 100% and about 511 dp at 150%. Both original renders show the heading. The compact 360×640 native View profile and active SOS expose the greater scroll cost. The readiness Fix button's recorded bounds were approximately 49×48 dp. Its issue is unclear visible wording and horizontal density, with attention required to the larger readable action.

[Issue #118 handoff on Command access and shared files](https://github.com/suraj-singh12/gnss-android-tracking/issues/118#issuecomment-7626987320).

## Research and applicability

- Android platform guidance informs touch targets, clear text labels, keyboard/reader focus and truthful state. Retain native controls and measure 48dp targets with Android bounds. Official Android samples and the Google TalkBack source were available. The Android Developers guide itself was denied by the Cloud network policy. [Android accessibility guide](https://developer.android.com/guide/topics/ui/accessibility/apps) · [Android platform samples](https://github.com/android/platform-samples) · [Google TalkBack](https://github.com/google/talkback)
- Apply Apple HIG principles of hierarchy and progressive disclosure as they are already documented in GNSS governance. Keep Android controls and navigation idioms. The Apple developer site was denied by the Cloud network policy, so direct Apple-source lookup was unavailable for this audit. [Apple HIG](https://developer.apple.com/design/human-interface-guidelines/) · [GNSS design governance](https://github.com/suraj-singh12/gnss-android-tracking/issues/62)
- Vercel Web Interface Guidelines helped make error feedback adjacent to the relevant input and reaffirmed visible focus and keeping sticky surfaces clear of focused content. Those principles were applied to the browser proposal and reviewed against the Android form. MIT. [Vercel guidelines source](https://github.com/vercel-labs/web-interface-guidelines/blob/main/command.md)
- Impeccable's critique lens was useful for focused reviews of hierarchy, responsive fit and access. Its documented native audit targets SwiftUI, Compose, React Native and Flutter, and its live detector is browser-only. Use the GNSS visual suite and actual native Views for Android evidence. Apache 2.0. [Impeccable scope](https://github.com/pbakaus/impeccable#native-apps)
- Stitch Skills requires a Stitch service connection for its tools. The offline prototype needed neither the service nor generated designs. UI/UX Pro Max has compact-label, focus and resilient text checks that overlap the GNSS acceptance gates. Use those recurring checks without adopting its system generator. Apache 2.0 and MIT respectively. [Stitch prerequisites](https://github.com/google-labs-code/stitch-skills#prerequisites) · [UI/UX Pro Max](https://github.com/nextlevelbuilder/ui-ux-pro-max-skill)
- StyleMoth, ThinkUI, Uizze and Recordmee could not be verified sufficiently on this environment. No pattern or asset from those references enters the proposal.

## Implementation scope after approval

- `android/app/src/main/java/org/gnss/tracking/MainActivity.kt` only for the Tracking/Delivery, readiness/Health and Party & Command presentation and navigation events. Use the existing live, sync, readiness and SOS authorities. Prefer a screen-local changed-value update. Bring a concrete coordination question to #118 before touching any shared block.
- `android/app/src/main/res/values/strings.xml` only if affected copy belongs there. Keep the Day/Night token files and shared `NativeUi.kt` stable unless approval and coordination specifically justify a change.
- Update affected native tests and corresponding screens in `VisualRegressionTest`. Review each changed profile/screen individually. Keep assertions and the current secure flags strong.
- Update owning portions of `docs/ui-acceptance.md`, `docs/ui-preservation-matrix.md` and design authority after approval. Check current dev and #118 file/baseline ownership before an issue branch. Keep Android Command access, pairing and terrain work with #118.
- Durable Room transactions, Sender and GNSS data, sessions, SOS protection and acknowledgement semantics, authenticated controls, enrollment, export/retry and offline operation retain their existing owners and behavior.

## Acceptance at the design gate

| Requirement | Current status |
| --- | --- |
| U1 · Rendered audit and operator-approved proposal | **BLOCKED on operator approval.** Baseline audit and the v1 proposal are available. |
| U2 · Approved hierarchy and preservation | **NOT RUN in production.** Proposal validated in the stated combinations. |
| U3 · Flicker and regression | **NOT REPRODUCED** for the reported clip. Readiness focus regression reproduced separately. |
| U4 · Accessibility and dynamic states | **PASS** for the listed baseline checks. Full native and physical retest **NOT RUN**. |
| U5 · Actual before/after, tests, CI | **PASS** for baseline build and listed tests. Post-implementation comparison, video, baseline review and PR CI **NOT RUN**. |
| U6 · Consolidated report and PR | **BLOCKED on operator approval.** This is the consolidated design proposal. The implementation report and PR into dev follow the decision. |

The approval request covers the exact Tracking, delivery recovery, Field readiness, Party & Command validation and SOS text changes in this v1 proposal. Any additional change identified in physical investigation requires the relevant review.

## Physical retest after implementation

1. Use the matched Android and Command build from the eventual PR SHA on a field phone and trusted local Wi-Fi. Record the phone model, Android version, font/display scale, theme and input method. Keep fixed location, address, device policy and recording settings when comparing versions.
2. On Tracking, start once, observe the initial no-fix state, obtain a real fresh GNSS fix outdoors, and observe a stale transition. Capture the uninterrupted screen. Open Field readiness while age and delivery are changing, focus a Fix action with TalkBack or a keyboard, scroll, and invoke Recheck. Record whether focus, bounds or visible content jump.
3. On the test LAN, take Command offline briefly and make enough observations for a queue. Resume Command and let the queue drain. Compare “Waiting on phone,” “Delivered to Command,” last receipt and sync behavior against Command. Check the direct recovery path with a controlled rejection fixture and an intentional Retry.
4. Enter a synthetic Party & Command draft, select text, rotate, background and resume. Back should dismiss the IME before navigating. Verify that current focus, selection, input and scroll are retained where the existing control remains available.
5. Use a test Command and a clearly declared test SOS. Verify release before 1.2 seconds cancels, a full hold and the accessibility action preserve protection, and successful local storage returns to Tracking. Observe the phone timestamp, durable receipt and the applied operator acknowledgement as separate checkpoints. Check the notification Stop route and cancel before testing an actual confirmed stop.
6. Repeat key steps in Day and Night, at larger text and on a compact screen. Capture the exact steps or clip of any remaining flash. Keep real identifiers, credentials and private data out of captures, especially on Command access. [Field acceptance runbook](https://github.com/suraj-singh12/gnss-android-tracking/blob/76cabab69ff4aa6dca8432d2856127bd0d5eda6a/android/DEVICE-ACCEPTANCE.md)
