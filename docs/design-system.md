# Shared operational design system

Issue #6 builds on combined GNSS + SOS source
`b23b5f58845c896e7fb2c5800e577202667c1e3f`. The interfaces consume existing
service/backend state. Typography and semantics are shared; Android uses native
controls and Command uses accessible HTML controls.

## Android field UI under review · 27 December 2026

[#150](https://github.com/suraj-singh12/gnss-android-tracking/issues/150) is an Android-only candidate. The owner requested implementation and verification in one pass with visual approval before merge. The following changes are relative to v3 and the later #78, #119 and #125 refinements. The published build is unchanged.

- **Tracking** uses the collection state as its title. The party, cadence, unresolved SOS, alert and setup cues remain visible in context. Show storage and delivery failures before the collection action. One two-column Position group keeps fix age alongside accuracy. The Command row opens the existing saved data section in Health. It never starts a transfer.
- **Settings** uses one list. The party name and address wrap, scaled summaries move below the label, and Field readiness explains issues alongside the permission or OS action. Back announces the parent. The three tab labels stay visible.
- **Diagnostics** uses plain health states. The data source and text express urgency independently of colour. Filters sit beside Search activity. Categories scroll separately. The key test, ZIP export and logs no longer need separate explanatory headings.
- **Common controls** use the existing native framework, 16dp page margins, a 640dp content limit on wide screens, 10dp groups, 8dp controls, 48dp minimum targets, 15sp list titles and 12sp supporting text. Keep text on a solid surface. Control outlines identify editable fields. A single SOS caption has the available width above the hold action in portrait and sits beside it in landscape. Keep the progress fill and confirmed Stop treatment.

### Design references

[Material navigation](https://github.com/material-components/material-components-android/blob/master/docs/components/BottomNavigation.md) supports three direct labelled destinations. [Now in Android](https://github.com/android/nowinandroid/blob/main/docs/ArchitectureLearningJourney.md) illustrates rendering offline state from the data owner. [GPSTest](https://github.com/barbeau/gpstest) and [OpenTracks](https://github.com/OpenTracksApp/OpenTracks) informed the distinction between receiver observations and the recording session. In GNSS the phone can still be collecting during a stale fix or lost link. Keep those facts separate. No library, artwork or reference app code was imported.

## Current Android v3 contract — Issue #68, operator approval 22 November 2026

Android follows the operator-approved
[Proposed v3 prototype](design/approved/android-v3-simplified-interactive.html) recorded in
[Issue #68](https://github.com/suraj-singh12/gnss-android-tracking/issues/68). This section
supersedes the V4.6 Android contract below wherever they differ; V4.6 tokens, colours,
`NativeUi` components, the protected SOS hold and Stop Tracking treatment are unchanged.
Command's approved design is unchanged.

Approved overrides of earlier #39/V4.6 rules:

- **Appearance** moves from the app-bar icon to **Settings › Appearance** with
  System / Day / Night (`Appearance.kt`). System follows the phone; the legacy `night`
  preference is honoured until a mode is chosen. Notifications use the same resolved mode.
- **Titles:** root destinations show a large page title (no "GNSS Tracker" brand bar,
  "G" badge or "Operator device" line). Nested pages keep Back plus the page title.
- **Bottom navigation** uses icon + label tabs: Tracking · Settings · Diagnostics.
- **Sync now** lives in the Delivery card and stays mounted at a fixed size (#125): disabled
  while nothing is eligible, enabled for eligible history or resume, and reading "Syncing…"
  or "Waiting for Command" while the Sender's manual drain is active. Saved data & sync
  offers "Continue in background" when that drain lacks a foreground service.
- **Command alerts** arrive on Tracking as one warning-tinted cue row directly above the
  status card (below any SOS card): "Command alert" / "Urgent alert", the message, and
  "Open", "N new" or "Read" (#125). Opening the alert dialog or record advances the cue
  through unread alerts, urgent first. Stop output, Acknowledge and Close keep their
  separate meanings. The cue clears once the recipient has acknowledged all pending
  alerts. The records stay in Diagnostics → Activity → Alerts.
- **Diagnostics** sub-pages become the Health / Activity / Tools segments. Old routes
  (Saved data & sync, Diagnostic tools, Command Instructions, Phone Alerts, SOS event
  history) open the owning segment.

**Tracking** answers "Am I tracked and is it reaching Command?": one status card
(`Not tracking`, `Tracking`, or `Tracking · saving on phone` when Command does not
respond), one sentence and one action (Start Tracking, or the approved Stop with
confirmation). A **Needs attention** row (warning tint, above the status card) appears only
for a real issue and opens the owning Settings page. **Position** is four value tiles (Fix:
Fresh / Stale / Unavailable / Stopped, Accuracy, Last fix, Battery). **Delivery** is one card:
Command status (`Not set up` / `Not checked yet` / `Reachable` / `Unreachable` from
`Sender.commandReachable` only), then On phone → Delivered (real Room counts; Delivered means
Command ACK), one short line (Last ACK time, No ACK yet, or Sends automatically when reachable),
and the always-mounted Sync now. Saved data & sync keeps the full list. While an SOS has no applied operator
acknowledgement for that exact event (#125; receipt, sync and elapsed time never clear it), a card shows three separate checkpoints:
Saved on phone, Received by Command, Acknowledged by an operator (#87). Receipt is never shown
as human acknowledgement; the operator step completes only after an applied Command
`sos_acknowledged` notice and otherwise says "Not yet", "Not shown on this phone — enroll…"
or "Waiting until Command receives the SOS". Fresh/Stale uses `max(30 s, 2 × interval)`.

**Settings** is a short grouped list with current values: Party & Command (address,
party name) · Command access (Not enrolled / Enrolled / Disabled) · Tracking policy
(interval) · Field readiness (Ready / n issues) · Emergency · Appearance (mode). Each page
is one tap from Settings. Every Settings-family group is **one rounded surface** (`NativeUi.list`)
with hairline dividers inset to the row text; rows never draw their own border or card.
Settings landing rows carry a tinted 36dp icon tile (teal; amber when readiness has
issues; burgundy for Emergency; neutral for Appearance) (Issue #73):

- *Party & Command*: Party ID, Party name, Command address (example hints in empty
  fields); Save / Cancel appear only when a field differs from the saved value.
- *Command access* (`FLAG_SECURE`): a status group (Status pill, Authenticated contact
  when enrolled or disabled, Saved Command address when not enrolled). Not enrolled:
  **Pair this phone** group with one eight-character code field, inline feedback and
  **Continue**. Command approves the claimant in Phone controls before Android opens
  the named Command review dialog. Android's **Authorize Command** confirms the binding,
  and **Check status** checks a pending authorization after an interrupted reply (#118).
  Next is a Trust group (Last verified response, About trust disclosure). When
  enrolled the trust rows and **Recheck** join the status group, and an **Identity** group
  shows each ID once (monospaced, full width, Copy) plus the saved address. One
  **Evidence & rejection reasons** disclosure (#90): a list row whose subtitle summarises
  security rejections; expanded, its peer rows are *Last authenticated instruction or
  result* and one row per canonical rejection reason (plain title, code, count, latest
  `d MMM · HH:mm UTC`) that opens the existing Activity record sheet, or *Security
  rejections · None*; the trust note is a footer. Facts with their own rows on the page
  (IDs, address, contact state, last verified response) are not repeated there. **Change access** rows
  appear when an enrollment exists or access is disabled. Pairing again confirms replacement
  in the review. Disable retains its explicit confirmation.
- *Tracking policy*: segmented reporting interval 5 / 10 / 30 / 60 s / Custom (5–86 400 s
  in multiples of 5, inline error under the Seconds field) with its own Save bar; Storage
  (Adaptive storage switch; saving/fallback status only when it is not plain ON/OFF);
  one **In effect** list: Phone interval, Applied interval (with revision), Command request,
  Command override, Applied storage (with revision), Start from the app, and a
  Configuration error row only when one exists.
- *Field readiness*: one status row per requirement, a **Fix** action only where needed,
  Recheck.
- *Emergency*: mandatory protected SOS hold (Always on) and the optional volume-up
  shortcut. Physical-key testing is **not** here; it lives only in Diagnostics › Tools.
- *Appearance*: System / Day / Night.

**Diagnostics** segments:

- *Health*: seven rows (GNSS, Storage, Command, Sync, SOS, Device space, Remote control),
  then Saved data & sync (Waiting on phone, Delivered to Command, Unresolved, Last
  Command ACK, Sync All Now, Retry saved messages, Export evidence).
- *Activity*: chips All / Instructions / Alerts / SOS over the existing Command
  instructions, Phone alerts and SOS records owners, with search, the Applied / Unknown /
  Rejected-blocked filter, Canonical categories and the existing detail sheets and
  exports.
- *Tools*: Physical-key test (Start/Stop, detected events, Clear results, Export test
  results), diagnostic ZIP export and Advanced logs.

## Current Android V4.6 contract — operator refinement, 9 November 2026

*Superseded by the v3 contract above wherever they differ (Issue #68).*

Android follows the [immutable V4.6 reference](https://github.com/suraj-singh12/gnss-android-tracking/blob/8d95eafe6fdcd1423027194ea128ae7a8b91236d/docs/design/approved/android-v4.6-interactive.html)
and current Issue #39 decisions. This Android-specific section supersedes older
Android palette/prototype descriptions below; Command's approved design is unchanged.
Use the current semantic resources in `android/app/src/main/res/values/colors.xml`
and `values-night/colors.xml`, plus the shared `NativeUi` vocabulary.

- Appearance uses **one half-shaded circular native vector in both themes**: 24dp
  drawable bounds, approximately 21.6dp artwork, existing 48dp touch target. No sun,
  moon, emoji or font glyph. Accessible action names are “Switch to Night mode” /
  “Switch to Day mode”; the existing independent preference/lifecycle remains.
- Stop Tracking keeps **#F9E9ED fill / #E9BEC8 border / #8C3449 ink in both themes**.
  Centre its icon and label as a group. Do not replace it with solid red.
- Selectors use down-chevron vectors with a semantic resource stroke (native background tint resets must not turn them black in Night); navigation uses right-chevron vectors.
  Use shared outlined inputs, readable stateful disabled surfaces and quiet feedback.
- Read-only facts use shared label/value hierarchy; technical logs use selectable,
  wrapping monospace content in bounded surfaces. Preserve the original live sources,
  unknowns and evidence. Detailed trust evidence has one existing Evidence & rejection reasons disclosure.
- The weighted main ScrollView, fixed SOS dock and navigation are separate siblings.
  Apply system/cutout/IME insets once at their shared root; do not add a footer-height
  padding workaround to each destination. A partly visible row may be fully accessible
  by scrolling. Preserve the protected continuous 1.2-second touch hold and approved
  protected accessibility action.

[The acceptance ledger](ui-acceptance.md) retains the original 41-finding dispositions,
source-matched comparisons and executed evidence. Short screens need no filler.

Native implementation (20 November 2026 production polish): all Android styling comes
from semantic colours, `res/values/dimens.xml` tokens and the shared `NativeUi`
components and `TextRole` type roles. Following V4.6 CSS, status pills, the SOS dock,
the SOS button, the selected navigation tab and the app-bar Back target are borderless;
filled primary actions have no contrasting outline. Every change is checked by the
`VisualRegressionTest` layout audit and approved geometry baseline. Token tables,
component ownership, live inspection and the mandatory self-review are in
[android/UI-DEVELOPMENT.md](../android/UI-DEVELOPMENT.md).

Operator-approved refinement (20 November 2026): Tracking shows a persistent
**Command online / Command offline** pill (server icon; teal online, amber offline) in
the Delivery card, driven only by a real Command response (`Sender.commandReachable`);
Wi-Fi state never sets it. The offline sentence, the retention sentence and the
explanatory Tracking note are removed. A retryable delivery attempt (for example while a
saved SOS awaits Command) is no longer shown as a red error; paused receivers and
rejected rows still are. Party & Command and Tracking policy share one reporting-interval
selector. Field readiness is one status list with an action only where needed. Manage
access & trust shows identities and contact evidence directly. Diagnostic tools has one
Physical-key test card (results only after a real key event) and one Diagnostic export card.

21 November 2026 polish: SOS hold progress fills the SOS button (no track line beneath
it); fields are 44dp visual outlines in 48dp targets; identifiers use the standard sans
face; Tracking policy holds only Adaptive storage and Policy details (interval lives in
Party & Command); Command Instructions, History search and Phone Alerts share one list,
pill and fact grammar, with colour used only for operational meaning.

## Current Command V5.14 contract — Issue #66

Command follows the [approved V5.14 interactive reference](design/approved/command-v5.14-interactive.html)
(SHA-256 `5594847d65a10dabd066941930fae5fbe01aa007a71407b0f1d2127298faec81`), which was approved in #34.
The production implementation lives in `command/web`: `index.html`, the V5.14 layer at the end of `style.css`, and `workspace.js`.

- **Shell:** a 58 px header (identity, centred mode picker, then Maps / Records / Tools, Day/Night and SOS). The workspace is a three-column grid: Parties 242 px, map, Details 270 px. The centre column holds the context bar, the map and the bottom rail.
- **Breakpoints:** at ≤1250 px the header actions move into the ☰ menu; at ≤1190 px Details becomes a drawer; at ≤800 px Parties becomes a drawer; at ≤520 px the identity text and map tag are hidden.
- **Tokens:** the V5.14 palette (`--panel`, `--soft`, `--green`, `--amber`, `--red` plus their washes) is mapped onto the existing Command variable names. Day secondary text keeps Command's existing `#596970` instead of the prototype's `#6d7d80`. It needs at least 4.5:1 on the green and grey washes, which `#6d7d80` does not reach, so the axe checks would fail.
- **Controls:** binary settings (SOS audio, quality rule enablement, Follow Original, map layers) are switches. Modes are an exclusive menu and actions are buttons. The Day/Night control is an SVG sun / north-east-facing crescent.
- **Windows:** Records, Tools, Maps & Layers, Map layers, SOS emergencies, Event history and Phone controls share the `.v514-modal` family: centred 720 px, title + subtitle, tabs where needed, scrolling body and a footer. History (`#history-inspection`) and Recording facts (`#recording-facts`) are 640 px read-only sheets: a three-figure summary, titled row sections and raw JSON folded away by default. At ≤520 px windows use 16 px padding and full-width footer buttons.
- **Travel Back:** entry opens the Capture range window (date picker + 24-hour time per end, two filter switches, inline validation); the context bar shows the chosen range and a *New history* tag replaces status text when later data arrives.
- **Empty states:** a surface without data shows a labelled empty state (e.g. Get a Map's *Map preview* grid), never a blank canvas.
- **Truth:** the context bar, mode label and inspector only mirror `/local/state`, the recording state and the playback mode. Stale GNSS is never styled as fresh; "Connected" means current Command contact only.

## Operator UI/UX quality gate — 15 reusable rules

These operator-established, cross-screen rules come from approved/refined Command V5.4–V5.14 and Android V4-series design reviews. Apply them to every future proposed UI-affecting change **before** requesting operator design approval. They supplement, not override, a pinned approved screen-specific design. Cross-project reference: [Design Quality Rules in Systems Library](https://app.notion.com/p/40e85dbdf080819297d0dcc92f7f0cf0).

1. **One function, one clear interface:** no duplicate screens, competing buttons or unnecessary navigation.
2. **Match control to intent:** switches for binary state, exclusive selection controls for modes, buttons for actions, chevrons for navigation.
3. **Put controls at point of use:** do not create extra pages for a setting already owned by the current task screen.
4. **Keep geometry stable:** opening pickers, switching tabs, status/telemetry refresh cannot unexpectedly reflow the workspace.
5. **Contain transient UI:** popovers and calendars remain within their parent dialog/workspace and never block required actions.
6. **Remove clutter:** redundant prose, grey explanation cards, repeated titles and excess controls need justification.
7. **Place separators only between peer rows:** not directly above/below a note, button, single content block or unrelated section.
8. **Use measured hierarchy:** compact, consistent typography, rows, space and alignment; avoid empty oversized containers.
9. **Make actions semantically distinct:** normal, affirmative and destructive actions follow consistent emphasis and confirmation.
10. **Preserve intent and drafts:** Cancel cancels, unsaved edits are protected, and switch/filter selections persist as intended.
11. **Do not reset active interactions:** refreshing live data preserves open menus, tabs, filters, focus, scroll and in-progress edits.
12. **Write precise labels:** clear task-oriented verbs/nouns; avoid ambiguous labels and gratuitous trailing ellipses.
13. **Tell the operational truth:** queued ≠ delivered, received ≠ applied, SOS transport ACK ≠ human ACK, output attempt ≠ audible sound.
14. **Test real workflows:** navigation, cancellation, failure, night/day, compact screens, overlays and state transitions—not only first screenshots.
15. **Preserve useful capability when simplifying:** remove duplicate presentation, never working security/recovery/evidence functionality.

**Android implementation of the rules.** Rules 2, 7 and 8 are enforced through the
shared `NativeUi` components (`switchRow`, `selector`, `menu` dividers, `TextRole`).
Rules 4, 6, 8 and 14 are checked automatically by `VisualRegressionTest`
(geometry baseline, `duplicate-header`, `empty-gap`, type/radius tokens, clipping,
overlap, Night, large text, short, landscape, keyboard and dialog states). Rule 9 maps
to `NativeUi.style` variants and `CAUTION_ACTIONS`. The rendered self-review in
[android/UI-DEVELOPMENT.md](../android/UI-DEVELOPMENT.md) §5 is mandatory before any
Android UI delivery. Distinguish Robolectric renders, emulator captures and
physical-device acceptance.

**Mandatory design self-review:** inventory affected screens and existing controls; trace the real source/action for each state; identify redundant competing UI; render and interact with main/nested/dialog states at representative sizes; review contrast/accessibility and platform conventions; reject the proposal if any rule fails. Stop for explicit operator approval before production UI implementation. Physical-device acceptance must be distinguished from simulated browser verification.

## Mandatory anti-regression audit before showing a UI proposal

Check the 15 core rules first, then screen the affected workflow against the 52 historical failure checks below. Scope checks to applicable surfaces but explicitly review *adjacent screens, dialogs and the whole task path*. Do not mark a prototype complete solely because it renders or click handlers execute.

**Required design quality gate:** (a) map every control to one clear purpose and owner, (b) challenge duplication, unnecessary prose, oversized actions and wrong control types, (c) verify stable layout and bounded transient surfaces, (d) compare Day/Night, narrow/short widths, larger text and empty/error/offline states, (e) exercise cancellation, drafts, real-status semantics and adjacent journeys, (f) check no previously working capability disappears, (g) record applicable exceptions and test evidence *before asking the operator to review*. When there is a genuine conflict with the pinned approved UI, ask for scope-specific approval instead of silently changing it.

These are **examples of past mistakes to proactively avoid**, not instructions to reproduce outdated screen content. The approved design and actual authoritative runtime state still govern.

### Command — 26 observed corrections

1. Avoid verbose technical prose and debug information cluttering the map-first workspace.
2. Do not render Capture Range or Diagnostics as naïve expanding boxes on top of the map.
3. Move debug and technical evidence into appropriate secondary disclosures.
4. Mode selection must be a compact anchored dropdown, not an oversized modal.
5. Eliminate redundant Library, Capture Range and Refresh entry-point buttons.
6. Use one contextual Phone Controls interface, not duplicated top-bar actions.
7. Keep map-dominant workspace; side panels compact, collapsible, organized.
8. Present actionable operational status before detailed technical evidence.
9. Unify Maps & Layers navigation, acquisition/import and saved-map management.
10. Do not add unnecessary map actions; put Details before Delete.
11. Keep selected states, neutral/positive/destructive actions and confirmation styles consistent.
12. Avoid oversized or inconsistently sized task dialogs.
13. Switching Tool tabs must not resize/reflow the parent dialog.
14. Use compact result rows rather than repeated explanatory grey cards.
15. Present Phone Control results in consistent condensed rows, not large cards.
16. Stop Recording must stop capture immediately and open Save Recording, not a confusing Save & Stop confirmation.
17. Preserve an unsaved stopped recording until the operator saves or explicitly confirms discard.
18. Follow Original must be a small, labeled switch, not an oversized button.
19. Avoid browser-default date/time picker styling that clashes with Command.
20. Opening a calendar must not push Observation Filters or other form elements downward.
21. Avoid huge empty space created by inline-expanded pickers.
22. Constrain calendar size and placement to its parent dialog, including on short screens.
23. Never let a picker obstruct Apply, Cancel or other required footer actions.
24. Tools → SOS Sound uses a right-aligned binary switch, not a large Enable Sound button.
25. SOS Emergencies audio control belongs in the content/status area as a switch, not the event-action footer.
26. Live/playback updates must preserve open menus, tabs, disclosures, speed choices and drafts.

### Android — 26 observed corrections

27. Reporting interval picker must represent valid legacy/custom values instead of silently coercing them.
28. Protected on-screen SOS requires a mandatory 1.2-second hold; do not offer a disabling switch.
29. Remove unreachable prototype-only Appearance and Notification Preview pages; keep actual controls/notifications.
30. Do not lose existing security/recovery/diagnostic functions when simplifying navigation.
31. Put Volume-key SOS shortcut switch on Emergency Controls, not behind another page.
32. Keep SOS History in Diagnostics; do not duplicate its Settings entry.
33. Use consistent switches, not checkboxes, for the approved instruction-filter selections.
34. Remove redundant Filter History control when the existing filter workflow already covers it.
35. Consolidate Physical Button Test controls and history into one owned interface.
36. Remove Test Volume + and Test Volume − screen buttons; an armed test observes actual physical keys.
37. A screen tap/synthetic event is never proof of genuine hardware-key observation.
38. Do not introduce a duplicate Physical Button Test destination when Diagnostic Tools can own the interface.
39. Do not create competing Advanced Diagnostics and Export Diagnostic ZIP interfaces for the same function.
40. Remove separators directly above notes, buttons, lone blocks or unrelated sections; separate peers only.
41. Remove redundant Command Contact explanation when honest state labels convey it.
42. Remove GNSS Details prose about Command-owned quality filters/derived distance when unnecessary.
43. Stop Tracking should be a pale-red, softly bordered caution action, not a generic neutral button.
44. Use the identical operator-approved pale-red Stop Tracking treatment in Day and Night modes.
45. Place dropdown chevrons at a deliberate consistent inset; avoid awkward excessive padding.
46. Remove repetitive Wi-Fi/IP trust disclaimer once the trust boundary is clear from the design.
47. Show Command authority UUID as read-only credential-derived identity, not an editable field or status.
48. Use a short compact Recheck action, not an oversized Recheck Authenticated Contact button.
49. Treat Enrollment Steps as quiet secondary help, not a competing full-sized primary action.
50. Do not mix badge sizes, font families, input styles and row patterns within the identity/status area.
51. Remove redundant Command Enrollment heading inside a page already titled Command Access.
52. Unenrolled and enrolled Command Access states must use the same read-only identity/status row grammar.

### Enforcement and maintenance

- **Before design:** owner inventory, redundancy scan and data/lifecycle semantics.
- **Before sharing design:** reject and fix any applicable listed failure; inspect real rendered flows, not isolated component screenshots.
- **Before implementation:** freeze approved prototype and record deliberate exceptions in the relevant issue.
- **Before PR completion:** attach test evidence for interaction, state persistence, visual parity and preservation; distinguish simulated rendering from native/device behavior.
- **On further operator correction:** update this same canonical rules/checklist section and the cross-project Systems Library record; do not scatter new design-rules files.

## Foundations

Neutral surfaces `#F3F5F4`, white cards, ink `#24343B`, secondary ink `#607077`,
borders `#DCE3DF`, primary action `#17654C`. Amber denotes degraded conditions;
Command red `#A51621` is reserved for SOS and critical errors. Android uses the
restrained V4 burgundy family: Day text `#843E4B`, action `#71333F`, tint `#F6E9EC`;
Night text `#D5A6B0`, action `#77434E`, tint `#38252D`. White emergency-action labels
exceed 7:1 contrast; emergency text on its tint exceeds 6:1. Android offline/off status pills use amber, distinct from emergency burgundy. Stable party colours come from Command's
existing device-ID palette; they do not encode health. Provisional paths are dashed,
qualified history muted, fresh GNSS filled, last-known GNSS hollow and labelled.

Use system sans-serif; native scalable sp on Android, 14–16 px desktop body,
12–13 px secondary information, 24–32 px primary state/distance. Tabular numerals
on desktop. Spacing follows 4/8/12/16/20/24/32 units. Group through alignment and
restrained borders, without decorative panels competing with the canvas.

One primary action per group. Start/Stop Tracking is a single native control;
Cancel Start is available while permission/configuration gating is pending. Command
Recording is separate from Android Tracking. Discard Recording and enrollment/retry
have explicit confirmations. Forms validate numeric ranges; failed backend requests
leave state unchanged and show an error. Polling preserves focused reporting edits
and event-specific SOS buttons. Quality application shows progress and consumes
backend projection state.

## Shared meanings

| Label | Meaning |
| --- | --- |
| Tracking | Android foreground service actively collects GNSS |
| Stopped / Starting / Error | Actual service startup/lifecycle/error state |
| GNSS Fresh | Recent usable original observation, independent of communication |
| GNSS Stale | Last observation is no longer current |
| Command Connected | Application communication succeeds; Wi-Fi alone is insufficient |
| Offline | Command communication unavailable |
| Reconnecting | Wi-Fi is available but Command communication is unavailable/unknown |
| Synchronizing | Outstanding historical observations are being delivered |
| History Incomplete | Unresolved observations or known collection loss remain |
| SOS Pending | Saved emergency awaiting durable Command receipt |
| SOS Received | Command durably stored and transport-ACKed the event |
| SOS Acknowledged | Human operator acknowledged the event on Command |

Never substitute contact for GNSS freshness or count a last-known point as live.
Last reported queue counts carry their freshness; unknown totals never get fabricated
percentages. Unknown battery/accuracy/communication remains unavailable, never zero.
Original observation, capture, receipt and human acknowledgement times remain separate.
Backend contact grace periods follow each device's effective reporting interval.

## Android navigation and flows

*Issue #68 v3 placement (above) supersedes the destination layout in this section; the lifecycle, Start/Stop, interval and SOS rules still apply.*

Three persistent destinations: **Tracking · Settings · Diagnostics**. Tracking shows
large lifecycle state, one Start/Stop control, GNSS accuracy/age, application contact
and last ACK, concise GNSS queue state, battery and a protected hold-to-activate SOS dock that stays visible above navigation. Tracking exposes local Sync Now. History-pause UI and notification actions are removed; internal OS/lifecycle pause mechanisms remain. Saved-history automatic delivery is available while visible with Tracking OFF. User-started manual drain also has a bounded dataSync foreground lifetime; neither action starts collection. The History card separates pending, durable ACK and unresolved counts, with reconstruction explicitly Command-owned.
Check setup opens Settings in one interaction. Settings starts with the Party and
Command form, then expandable emergency and permissions/battery sections. It contains field readiness
and permission/system-setting actions, identity labels, receiver address, reporting
interval, enrollment and foreground volume shortcut. Diagnostics contains technical
readable operational summaries and tools, retry and a secondary ZIP export button;
raw transport objects and SOS evidence are behind labelled expandable sections.

Start saves configuration, performs the existing permission/preflight gate and
requests the existing foreground service. Navigating or recreating the Activity
never registers GNSS or restarts collection. Stop is confirmed and retains pending
messages. Local interval accepts 5–86400 s in steps of 5; remote overrides remain
visible in Diagnostics and use the original ACK protocol.

SOS requires a continuous 1.2-second hold with progress/haptic feedback, or its
TalkBack long-click action. Ordinary
taps explain activation without saving an event. The opt-in triple Volume Up trigger
remains foreground-only; screen lock/other apps are unsupported. Phone receipt does
not imply human ACK; human acknowledgement remains Command-owned and reaches enrolled
phones only as an authenticated notice (#87).

## Command workspace

The workspace is viewport-bound, with no document scroll. Only party/event lists
and dialogs scroll. With selected details closed and sidebar open, the geographic
canvas occupies about 82.5% at 1280 px and 84.4% at 1440 px. Both secondary panels
collapse; narrow layouts use bounded overlays. Recording controls use the approved compact horizontal rail, state/duration left. Start opens the mode-selection dialog; no permanent
Start From selector remains.

Left: compact selectable parties, stable colour, independent contact/GNSS/history
labels, SOS attention and track visibility. Centre: dominant geographic canvas with
live, historical, provisional and diagnostic raw layers. Right: selected party's
coordinates, original observation time, accuracy, last contact, battery, queue state,
qualified distance and reporting override. Technical evidence is in a disclosure.
Accuracy is shown to one decimal place (`±9.9 m`, #125) wherever an operator reads it; the
stored measurement, exports and quality thresholds keep full precision.

Persistent compact recording rail has Start, Pause/Resume, separate Save and final Stop, with both start modes. Stop retains a durable Save/Discard choice. Save requires a name and at least one party; excluded identities remain participation metadata. Day/Night references are preserved in [`docs/design/issue27/`](https://github.com/suraj-singh12/gnss-android-tracking/tree/v1.0.0/docs/design/issue27/).
Duration is supplied by Command's backend recording windows. Quality dialog exposes
all eight enabled/value/unit controls and short descriptions; applying invokes the
existing full reprojection. Raw mode is clearly diagnostic and never changes qualified
distance. Display-dot interval affects presentation only.

Map tools: pointer pan, wheel/buttons zoom, Fit visible parties, Focus selected, point
inspection; canvas keyboard arrows pan, +/− zoom, F fits. Geographic projection uses
WGS84 coordinates in Web Mercator for both modes; authoritative geographic distance
continues to use the existing backend. No accuracy circles are introduced.

The persistent SOS header counter opens the SOS emergencies window; compact arrival notices
are dismissible without acknowledgement. A separate Event history window retains
acknowledged SOS and ordinary operation evidence. Event cards distinguish activation, snapshot,
Command receipt and human acknowledgement. Existing AudioContext alerts repeat while
unacknowledged after explicit enablement from the persistent toolbar, including before an SOS arrives; blocked/unavailable sound is shown visibly.
One shared immediate/one-second cadence continues until every event has a durable
human ACK. Recording, toast dismissal and history filtering cannot dismiss SOS.

## Exactly two map modes

**Blank canvas** is the default and invalid-map fallback, requiring no asset.
**Offline geographic map** accepts local RFC 7946 GeoJSON vector data in WGS84
longitude/latitude (EPSG:4326); display projection is EPSG:3857. Supports Point,
MultiPoint, LineString, MultiLineString, Polygon (holes), MultiPolygon and
GeometryCollection in Feature/FeatureCollection or geometry documents. Background
opacity, source filename, CRS, coverage and coordinate count are exposed. Out-of-coverage
GNSS remains visible with a warning. Coordinates and distances are never calibrated.

Limit: 20 MB / 100,000 coordinates, nesting depth 16. Reject invalid JSON, empty data,
invalid coordinates/rings, legacy CRS declarations, latitudes beyond ±85.05112878°,
and antimeridian-spanning bounds; export/split into compatible RFC 7946 first.
GeoTIFF, MBTiles, arbitrary raster images and manual calibration are not supported.
Online access is restricted to optional Nominatim/Overpass vector preparation;
there is no online operational map mode or bulk tile download. Imported/downloaded
maps persist in the existing Command SQLite library (64 maps / 256 MB, no automatic
deletion), remain exportable and reopen offline after restart. See Command README
for attribution, provider bounds, cooldowns and unsupported OSM relations.
Map failure cannot interrupt ingestion or recording.

## Accessibility and supported layouts

Native Android controls have 48 dp minimum touch targets (primary 56 dp, SOS 64 dp),
scalable text, labelled text fields, scrollable pages and selected navigation semantics.
Desktop controls have visible focus, text status cues, proper labels and modal focus
handling. No essential function depends on hover; points support focus/click and SOS
supports keyboard acknowledgement. Respect contrast at 4.5:1 body / 3:1 essential UI.

Target Android sizes: 360×800 dp and 480×960 dp, with 1.5× font scaling. Command:
1280×720, 1280×800 and 1440×900; at narrow widths selected details and party lists
become collapsible bounded overlays, without document scrolling. Secondary content scrolls;
SOS remains reachable. Verification evidence and remaining limits are recorded in
[UI acceptance](ui-acceptance.md); hardware behavior is separate from synthetic rendering.

### Extensible diagnostic tools

Diagnostics includes a named **Diagnostic tools** native vertical group
(`R.id.diagnostic_tools`) containing delivery retry and diagnostic export. Additional
tested tools can be appended to that group without adding a destination or changing
Tracking. The integrated Physical Button Test reuses the PR #15 controller/journal;
foreground routing and SOS suppression/restoration remain independent of appearance.
Background/locked-screen/screen-off observation is mechanism unavailable. Dependency
PRs remain unmerged without approval.

## Day/Night and terrain refinement

Day retains existing neutral surfaces. Night uses background `#111B22`, surfaces
`#1B2831`, ink `#E5EDF1`, secondary `#B2C2CC`, green `#8DDBBD`, warning `#F2C46D`
and alert `#FF9BA5`. Filled primary and SOS actions retain dark green/red with white
labels. Native Android resources and Command CSS semantic tokens apply throughout;
each app stores its independent choice. Command keeps About and Day/Night beside SOS;
connection and connected/total parties sit beneath identity. No Local workspace label.

Start dialog defaults From now (Current Time), requires confirmation, and explains unavailable
session metadata. About/appearance never acknowledge events or silence alarms.
Layers beside Focus selected is a compact nonmodal popover, disabled for missing
components, with local instant toggles. DEM availability is not inferred from checkbox
selection. Existing geographic renderer orders hillshade, vectors, contours, tracks,
live positions, SOS and controls; points/coordinates/distance remain authoritative.
See Command README for actual local DEM formats, provenance, bounds and provider limits.

## Issue #25 remote instructions

Phone controls reuse Command's live party selection, native browser controls,
semantic states and local same-origin API. Scope confirmation enumerates frozen
identities; queued/requested/sent-unknown/effective/result custody are distinct.
The individual party shortcut opens the same shared control dialog. Legacy reporting
forms remain for unenrolled v1 peers; enrolled phones use authenticated controls.
No historical recording/import/Travel Back object can issue live instructions.

Command's **Enrollment** tab creates a short code and reviews the requesting phone.
Android Settings uses its saved endpoint and asks the operator to authorize the
named Command. Technical identity and local Disable remain in Command access.
Diagnostics → Command Instructions uses the
same canonical Room journal for chronological stages, filter/expand/copy and ZIP.
Security-denied attempts carry local event IDs; absent offline commands have no
invented phone record. Existing Tracking and SOS geometry/behavior stays intact;
#39 refines Settings/Diagnostics as documented below.

### Radius acquisition in the existing map workflow

Geographic circle is the default requested coverage shape. Radius input is always
editable, with metres/km and no compulsory preset; the legacy rectangle is explicit.
Preview labels the ellipsoidal requested circle and conservative source envelope.
Saved Maps reports chunk-specific source availability and offers resumable partial
acquisition. Coverage outlines and processing errors do not alter original GNSS
coordinates. At overview scales exceeding the visible detail budget, explain the
required zoom instead of presenting a partial detail set as complete coverage.


The #28 extension presents three progressively disclosed choices in the existing
Map & Layers dialog: Download New Map, Use Existing Map, Import Map. Active map and
actual completeness stay above them. The existing selector activates a saved map;
there is no per-row Use or Reuse button. Network/resource details are expandable,
while approval amounts and missing coverage remain visible. Retry Missing,
Save & Use and Cancel preserve verified data. The toolbar Layers dialog remains
independent and distinguishes available/hidden/visible/processing failure.

### Get a Map, both map modes — Issue #111, operator approval 9 December 2026

Approved design: `evidence/issue-111-design/PROPOSAL.md` (branch
`evidence/issue-111-design`), with the operator's final decision to apply all six
improvements to the legacy default and the `-enhanced-map` launch alike. One flow,
two pipelines (`command/web/getmap.js` presents both; formats and engines stay apart):

- **Location:** one search field (Enter or Search); results are rows with name and
  wrapped context; typed coordinates set the centre directly.
- **Preview:** the planned geodesic boundary to scale on OSM Standard tiles for the
  visible viewport only (launch option `-map-preview-tiles`), labelled *Preview only ·
  online map, not part of the download*, attribution bottom-right, scale bar. Offline or
  disabled: the boundary stays on the grid with a one-line reason. Never an empty box.
- **Download size card:** one total with its parts and what is already on this Command;
  the primary button carries the size (`Download map · about 412 MB`). Legacy is titled
  *Estimated download* and lists Overpass and the regional fallback separately; an
  estimate is never called an upper bound.
  That press approves the full map without a byte cap. The card explains that usage may exceed the estimate and the operator can stop the transfer.
- **Progress card:** one segmented bar (green done, orange active filled by real bytes,
  grey waiting; striped step for processing without a byte count) and a legend row per
  part. Over-estimate says so without prompting. Footer primary becomes *Stop download*.
- **Completion:** switch to My Maps, green *Map download finished* banner above the list,
  new row outlined and tagged *New*. The active map is unchanged. For #124 and #137,
  one preparation job updates a single library row with the available layers. The row
  reports *Enhanced map ready* only with vectors, hillshade, elevation and land cover.
  Independent Legacy acquisitions, historical assets and imports keep their own rows.
- **Failure:** stays on Get a Map; red card with the plain cause, what was kept and folded
  technical details; footer primary *Retry* (no new approval while the area is unchanged).
- The terrain toggle is legacy-only. The former enhanced setup box, approval escalation
  and *Use this map now* are retired.

## Issue #39 native Android redesign

The operator supplied **GNSS-Tracker-Review-V3-native.pdf** (44 vector frames,
390 × 842, SHA-256 `db4a5e1e10ac9ea6ef432966034a662f3a396c44d9982385934f9d85581730a3`).
All frames were inspected. It supplies the Review V3 visual references after Figma
MCP quota exhaustion. Its sample data is visual reference only. The four written V4
requirements override its pause control, illustrative notifications, bright emergency
reds and text-labelled Tracking theme control. The newer full-app scope supersedes
Tracking pixel preservation; its operational contracts remain protected.

Android now uses the reference's cool neutral surfaces, teal positive states, quiet
blue secondary actions, amber offline/off states and restrained burgundy emergency
family. Day background `#F4F7F8`, ink `#182C36`, surface white; Night background
`#101820`, surface `#192833`, ink `#EAF4F5`. Day secondary ink `#5D727D` and positive
ink `#07796F` are slightly darker than the PDF to meet 4.5:1 normal-text contrast.
All semantic text/surface pairs have automated contrast checks. Typography is native
sans-serif: 23 sp app title, 22 sp screen title, 16–19 sp card titles, 12–14 sp
metadata/actions, 25 sp observation metrics. Native actions have 48 dp minimum targets.
Cards have restrained 1 dp edges, 16 dp corners, 14–16 dp inner padding and a
12–18 dp vertical rhythm, inside 20 dp page margins.

Tracking groups the party identity separately from state pills, GNSS and two balanced
Room/ACK metrics. Sync/Start/Stop retain one order across states; contextual alert
content follows the facts. The protected 1.2-second SOS dock stays above equal-width
text navigation. Large text keeps the same action row above SOS while facts scroll; landscape shares
a compact actions/SOS footer and keeps urgent acknowledgement reachable. Native status, lifecycle and queue data drive
all labels; there are no demonstration values in production.

Settings has five calm destination rows. Configuration, trust, readiness, policy,
appearance and enrollment have focused native screens. Readiness actions live in
the relevant card. Save/Cancel operate on the existing shared draft and transaction;
refresh does not overwrite edits. Caret restoration follows framework hierarchy
restoration. Adaptive storage is the real #24 ON/OFF Switch, OFF by default, with one
future-observations caption. Revision/request evidence is secondary.

Diagnostics separates four independent health facts from five destinations:
Instructions, Phone Alerts, Saved data & sync, SOS history and Diagnostic tools
(20 Nov 2026: GNSS details, Command contact, Transfer recovery and Storage health
retired; Saved data & sync owns counts, sync progress, Retry and export). Instructions use
compact outcome filters and chronological, bounded pages; dedicated details show
verification, attempts, stages and result custody. Full canonical evidence is optional.
Phone alerts and SOS history use actual persisted records; output attempts never
imply human acknowledgement. Advanced logs retain technical evidence. Physical Button
Test, retry and sanitized ZIP export remain discoverable in Diagnostic tools only.

App-owned dialogs and OS-owned notifications use native layouts. Tracking notification
Sync and confirmed Stop enter existing Activity workflows; alert ACK retains its
original receiver/journal. Android owns system surfaces and background restrictions.
Command web and its existing visual system remain unchanged.

## Issue #59 Command map-first layout

Command groups existing header actions into Workspace, Records, Tools and View;
the SOS counter, browser alarm readiness and connection remain directly visible.
Map actions remain direct canvas controls, with Layers at the top right. Parties
collapses and restores through edge arrows; selection opens Details. Narrow layouts
use bounded overlay panels and a compact header. Recording status is a compact
disclosure. Playback remains read-only, uses the existing map cell and exposes
unverified presentation intervals with the recorded reason and bounds when
available. Browser sound readiness does not establish speaker volume or audibility.

Live map labels use deterministic collision avoidance with selected and unacknowledged SOS parties prioritized. Markers remain selectable and keyboard accessible; a visible density notice explains omitted labels and suggests zoom or selection. Historical Follow Original retains the recorded presentation rather than reflowing immutable evidence.

Operator amendments to #59: Parties opens by default and collapses/restores through edge arrows. Details opens through party/marker selection and closes through its X. Map controls are direct, with Layers at the canvas top right. SOS and Event History share the responsive Details width. SOS cards retain event-specific actions and a persistent structured evidence disclosure across polling.

Visual correction to #59: direct +/−, Fit, Focus, Inspect and Layers retain the
right-aligned original order, with Layers at the upper right and the direction /
map-mode label shown when the map cell has room. Menu triggers omit redundant
chevrons; ordinary evidence disclosures retain their native single indicator.
Playback uncertainty appears as informational text immediately beneath the frozen
view status, with reasons and intervals in its disclosure. Narrow right panels
share a compact width and are bounded between the map controls/context and dock,
with internal scrolling. Superseded screenshot provenance is in
[`docs/design/issue59/README.md`](https://github.com/suraj-singh12/gnss-android-tracking/blob/v1.0.0/docs/design/issue59/README.md).

Final #59 density correction: at narrow widths (up to 1100 px), only Parties and
Selected Party Details use reduced padding, card gaps and restrained 12–15 px
text, retaining 40 px party-selection and dismissal targets. Historical inspection
facts use compact, wrapping rows; panel widths and dock-aware scroll bounds are
unchanged. Saved Recordings shares `--command-detail-width` at every breakpoint,
with wrapping names, sorting and management actions inside its existing drawer.
