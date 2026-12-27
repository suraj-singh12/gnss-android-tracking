# Android UI development, design system and visual QA

This is the canonical engineering guide for Android user-interface work. It covers
where styling lives, how to inspect the rendered app, how the automated visual
regression suite works, and the self-review every UI change must pass before delivery.

The #150 review candidate follows the [field UI changes](../docs/design-system.md#android-field-ui-under-review--27-december-2026).
The owner requested autonomous implementation on this branch and retains visual approval before merge.
The baseline design authority is the operator-approved
[Android v3 prototype](../docs/design/approved/android-v3-simplified-interactive.html)
([Issue #68](https://github.com/suraj-singh12/gnss-android-tracking/issues/68)), which
supersedes the [Android V4.6 reference](https://github.com/suraj-singh12/gnss-android-tracking/blob/8d95eafe6fdcd1423027194ea128ae7a8b91236d/docs/design/approved/android-v4.6-interactive.html)
for placement and hierarchy while keeping its tokens and components; the v3 and Android
sections and the 15 operator rules in [design-system.md](../docs/design-system.md),
the [preservation matrix](../docs/ui-preservation-matrix.md) and the decisions and
evidence in [ui-acceptance.md](../docs/ui-acceptance.md). This guide says how to
implement and verify that design. It does not authorize a redesign; new or changed
visual behaviour still needs operator approval (AGENTS.md §6–7).

## 1. UI architecture

The app has one Activity, `MainActivity`, built from native framework Views in Kotlin
(no XML layouts, no Compose, no Material Components library). Its presentation is
layered for historical reasons:

1. `onCreate` builds the original operational controls and binds them to their owners
   (Room, `Sender`, `SosHoldGesture`, `CommandControl`, preflight and so on).
2. `installReferenceScreens` and then `installV46Screens` re-parent those same controls
   into the V4.6 destinations. **The V4.6 layer is what users see.** It never creates a
   second state owner; it moves and restyles existing views. Since Issue #68 the same
   layer lays out the v3 hierarchy: root tabs get a large in-page title (`rootTitle`) and
   the app bar shows only on nested pages; Tracking uses a state heading and grouped readings; the Settings landing is rebuilt from current state by
   `renderSettingsLanding`; Diagnostics embeds the existing Saved data, Tools,
   Instructions, Phone Alerts and SOS history pages into Health / Activity / Tools
   segments. Old route names stay as aliases (`navigate` maps them to their v3 owner).
3. `Appearance.kt` owns the System / Day / Night preference (legacy `night` boolean is
   still read until a mode is chosen). `TrackingNotification` uses the same resolution.

When you change how something looks, change it in the V4.6 layer or in the shared
components below. Do not restyle a control in `onCreate` and expect the result to
survive: later layers move and restyle it. Behaviour (listeners, IDs, validation,
transactions, SOS hold) stays with the original owner.

Window insets (system bars, display cutout, IME) are applied once at the shared root
(`root.setOnApplyWindowInsetsListener`). The weighted main `ScrollView`, the fixed SOS
dock and the navigation bar are siblings in that root. Do not add per-screen footer
padding.

## 2. Design system: where styling lives

| Layer | File | Owns |
|---|---|---|
| Colour roles | `app/src/main/res/values/colors.xml`, `values-night/colors.xml` | Semantic Day/Night palette: `background`, `surface`, `ink`, `muted`, `line`, `control_line`, `accent`, `action`, `secondary`, `secondary_surface`, `positive_surface`, `warning`/`warning_surface`, `danger`, `emergency_action`/`emergency_surface`, `disabled_ink`, `disabled_surface`, `disabled_line`, approved `stop_surface`/`stop_line`/`stop_ink` (identical in both themes), `ripple`. |
| Dimension tokens | `app/src/main/res/values/dimens.xml` | Spacing steps, page/card/list insets, section rhythm, radii, stroke, control heights, button/input/pill padding, icon sizes and the type scale (sp). |
| Typography roles | `NativeUi.kt` → `TextRole` | Each role = one size token + weight + ink: `Display`, `DialogTitle`, `AppBarTitle`, `AppBarSubtitle`, `Hero`, `Heading`, `Body`, `Input` (fields and selectors), `Button`, `RowTitle`, `Value`, `Label`, `Caption`, `FieldLabel`, `Meta`, `Pill`, `Section`, `Micro`, `Metric`, `Mono`. |
| Components | `NativeUi.kt` → `NativeUi` | Shared View vocabulary (table below). |
| Theme | `res/values/styles.xml`, `values-v27/styles.xml` | Framework `Theme.Material` Day/Night, system bar colours (navigation bar = `surface` from API 27; API 26 Day keeps a dark bar because it cannot draw dark icons), sans font family. |

To restyle the whole app, change a token or a `NativeUi` component. Examples:

- Card corner radius: `radius_card` in `dimens.xml`.
- Secondary-text size everywhere: `text_caption` / `text_meta`.
- All button heights: `control_height`; button label type: `TextRole.Button`.
- Night surface colour: `surface` in `values-night/colors.xml`.

### Shared components (`NativeUi`)

| Component | Use for | Notes |
|---|---|---|
| `label(text, TextRole, tone?)`, `text(view, role)` | Every TextView | `label(text, size: Float, …)` is a legacy overload that snaps to the nearest role; new code must pass a `TextRole`. |
| `shape(tone, radiusToken, stroke?)` | Any rounded surface | `stroke = null` for borderless. `surface(tone, radiusDp)` remains for legacy call sites. |
| `card(parent, gap, tone)` | Grouped content | 10dp radius, borderless, 14dp padding. |
| `section(parent, title)` | Uppercase group heading | 18dp above, 8dp below; accessibility heading. |
| `menu(parent, title, subtitle, status?, value?, action)` | Navigation rows | Title + muted subtitle + optional trailing value or status pill + right chevron; 56dp minimum. Grouped rows share one surface with dividers only between peers. The Settings landing uses `value` for the current setting ("10 s", "System"). |
| `fact(parent, label, value)` | Read-only label/value | Selectable value, end-aligned. |
| `pill(view, positive)` | Status | Borderless full pill; teal positive, amber degraded/unknown. |
| `statusText(view, tone)` | Inline statuses | No badge or border. Use words and a semantic colour together. |
| `segment(view, selected)` | Diagnostics and interval options | Shared selected surface and foreground, native state and ripple. |
| `statusPill(view, StatusTone)` | Status with a neutral option | `POSITIVE`, `WARNING`, `NEUTRAL` (quiet informational, e.g. "Test inactive"). |
| `iconPill(view, icon, positive)` | Status with an icon | Legacy; v3 Tracking shows Command reachability as a plain value row. |
| `style(button, primary, danger)` | Actions | Secondary (tinted fill), primary (filled `action`), danger (caution wash). Disabled uses `disabled_*` with readable `disabled_ink`. |
| `stopStyle(button)` | Stop Tracking (hero and its confirmation) | Approved pale-red treatment in both themes. Do not replace. |
| `quiet(button)` | Cancel/Close/inline links | Text action with ripple. |
| `iconButton(button, icon, description)` | App bar actions | Borderless 48dp target, centred 24dp vector. |
| `equalHeights(row)` | Peer actions in one row | Keeps row actions the same height when large text wraps a label. |
| `input(editText)`, `formField(parent, label, editor)` | Text fields | 48dp target with a 44dp visual outline (`fieldOutline`), 8dp radius, `Input` 16sp, 1.5dp accent focus stroke, disabled state, sans even for password types; `formField` applies label and gap tokens. |
| `list(parent)`, `menu(…, status)` , `rowRipple()` | Record lists | One shared list with peer dividers; rows may carry a trailing `statusPill`. Used by Command Instructions and History search. |
| `selector(spinner)` + `selectorAdapter(items)` / `selectorItem(view)` | Exclusive choices | Outlined field, single down-chevron at a fixed 12dp end inset, Body type in field and popup. |
| `switchRow(switch)` | Binary settings | Label start, Switch end, 48dp. Use a Switch, never a CheckBox, for a binary setting. |
| `intervalPicker(card, editor, …)` (in `installV46Screens`) | Reporting interval | Segmented `RadioGroup` (5/10/30/60 s, Custom) + Custom field on Tracking policy, with its own Save bar over the same canonical draft. |
| `metric(parent, value, caption)` | Large counts | 26sp autosizing value with caption. |
| `tileRow(parent, gap)` + `tile(row, caption, value)` | Tracking home values | Equal-width readings sharing a surface (`tile_padding_v`), caption over a 20sp `Tile` value; each tile is one TalkBack item. Used for Position (Fix, Accuracy, Last fix, Battery). |
| `feedback(view)`, `collapsingLabel(role)` | Status/error text | A collapsing label measures 0 height while empty, so an idle slot leaves no gap. |
| `dialog(alertDialog)`, `dialogContent`, `dialogListAdapter` | App-owned dialogs | 16dp radius, 18sp title, 14sp body, quiet negative, primary or caution positive (`CAUTION_ACTIONS`), 12dp bottom inset, 64dp minimum action width. |
| `evidence(source)` | Structured read-only evidence | Presentation adapter over an existing bound TextView. |
| `menu(…)` + `expand(row, open)` | In-place disclosure row in a list | The menu row's chevron points down while open, right while closed; TalkBack reads Expanded/Collapsed. Expanded content is peer rows of the same list, never a nested card (Command access › Evidence & rejection reasons, #90). |
| `icon(resource, size, tint)` | Vector artwork | Tinted with a semantic colour. Navigation chevrons point right; selectors use the down chevron. |

The 1.2-second SOS hold dock and Stop Tracking are protected approved treatments.
Appearance is chosen in Settings › Appearance (v3); do not reintroduce an app-bar
theme control, sun/moon artwork or text glyphs.

### Rules for new UI code

- Use a `TextRole`, a dimension token and a semantic colour. A literal size, radius or
  hex colour in a screen is a review defect unless it is recorded as an exception.
- Reuse a `NativeUi` component before creating a new pattern. If a pattern is missing,
  add it to `NativeUi`, document it in the table above and use it everywhere it applies.
- Controls match intent: Switch for binary, selector for exclusive choice, button for
  action, chevron row for navigation.
- Touch targets are at least 48dp (`control_height`). Text is scalable sp.
- Separators go only between peer rows.

## 3. Live UI inspection

Robolectric renders (section 4) run anywhere. Live inspection needs a real Android
runtime: an emulator with hardware acceleration (KVM on Linux, Hypervisor on macOS,
WHPX on Windows) or a USB device with developer options.

### Android Studio (interactive)

1. Open `android/` in Android Studio. Create a Pixel-class emulator, API 34 or 35.
2. Run the `app` configuration (debug build). The debug APK is debuggable.
3. **Layout Inspector** (`View → Tool Windows → Layout Inspector`) shows the live View
   tree with each view's bounds, padding, margins, text size and drawable. Enable
   *Show layout bounds* to see padding/margins over the running app.
4. Developer options on the emulator/device: *Show layout bounds*, *Font size* and
   *Display size*, *Dark theme* (system; the app also has its own control).

### Command line (`android/tools/ui-inspect.sh`)

Requires `adb` on `PATH` and `python3`. Output goes to `android/build/ui-inspect/`
(override with `OUT=`); use `SERIAL=` to choose a device.

```sh
cd android
./gradlew assembleDebug --console=plain
tools/ui-inspect.sh install           # adb install -r -g the debug APK
tools/ui-inspect.sh launch
tools/ui-inspect.sh tap Settings      # tap by visible text or content description
tools/ui-inspect.sh tap "Party & Command"
tools/ui-inspect.sh shot party        # party.png + party.xml (UI Automator hierarchy)
tools/ui-inspect.sh bounds party      # print on-screen bounds of every labelled node
tools/ui-inspect.sh font 1.5          # system font scale
tools/ui-inspect.sh size 720x1280 320 # smaller display; `size reset` restores
tools/ui-inspect.sh night             # the app's own Day/Night toggle
tools/ui-inspect.sh tour day-1.0-     # capture every destination and nested Settings/Diagnostics page
```

`*.xml` files are UI Automator dumps with the real on-screen bounds of every node; use
them to check alignment, sizes and overlap on the running app.

Command access and its credential/review states set `FLAG_SECURE`, so `screencap`
returns an empty image there by design (the UI Automator dump still works). Use the
Robolectric captures or Layout Inspector for those screens.

Captures wait for real readiness, not a fixed delay: `shot` dumps the hierarchy until no
loading placeholder (`Loading settings`, `Loading…`, `Reading …`, `Checking…`) remains
and two consecutive dumps are identical, captures, then verifies the hierarchy did not
change during the capture (up to three attempts; `READY_TIMEOUT`, default 20 s). The
tour also captures the bottom of Tracking policy and Command access.

### CI emulator capture

The `android-emulator-ui` job in `.github/workflows/ci.yml` boots an
API 34 x86_64 emulator, installs the exact-SHA debug APK and runs
`tools/ci-emulator-tour.sh` (Day/Night × font 1.0/1.5). The artifact
`Android-emulator-ui-<sha>` contains the PNG/XML captures, `device.txt` and logcat.
It is emulator evidence, not physical-device acceptance.

## 4. Automated visual regression

`app/src/test/java/org/gnss/tracking/VisualRegressionTest.kt` renders the real
`MainActivity` with Robolectric native graphics (Android View/Skia), deterministic Room
fixtures at a fixed instant (`FIXTURE_TIME`, UTC), a fixed test-only phone UUID
(`FIXTURE_DEVICE`) and xhdpi density, for six profiles:

| Profile | Purpose |
|---|---|
| `day-360x800-1.0` | Reference phone, dialogs, keyboard |
| `night-360x800-1.0` | Night palette, dialogs |
| `day-360x800-1.5` | Large text, dialogs, keyboard |
| `night-360x640-1.3` | Short screen, increased text, keyboard |
| `day-480x960-1.0` | Large phone |
| `night-800x360-1.0` | Landscape |

Each profile visits six Tracking states, SOS pending, an urgent alert (top and
scrolled), every Settings and Diagnostics destination (top and scrolled end),
instruction details, the physical-key listening and real key-event result states, the
keyboard state (300dp IME inset) and, where marked, nine app-owned dialogs. Synthetic 24dp status and navigation
bar insets are applied throughout.

For every capture it does three things:

1. **Layout audit** (`VisualQa.kt`, `VisualAudit`). Rules: `text-clipped`,
   `text-ellipsized` (unless the view is explicitly a bounded single line),
   `offscreen`, `escapes-parent`, `overlap` (visible leaves, clipped to scroll
   viewports), `touch-target` (< 48dp), `type-token` (text size not in the type scale),
   `radius-token` (corner radius not a shape token), `empty-gap` (empty text taking
   space), `duplicate-header` (in-page "‹" back link or title repeating the app bar),
   `row-mismatch` (peer actions of different heights) and `insets` (SOS outside the
   safe area, `VisualAudit.safeArea`). Radius checks inspect every rounded layer of the
   real background: ripple content and mask, every state-list state, inset and layer
   wrappers. `VisualAuditSelfTest` has one test per rule proving it fires on a
   deliberately broken layout, plus checks that a declared bounded line, content
   scrolled out of its viewport and a layout built from shared components produce no
   finding.
2. **Geometry comparison** against the approved baseline in
   `app/src/test/resources/visual-baseline/<profile>.json`: the dp bounds of every
   visible button, input, selector, switch, icon and rounded surface per screen.
   Movement or resizing beyond 2dp fails the test with a per-component diff. Each screen
   entry also stores `_pixels`, the SHA-256 of the exact rendered ARGB pixels; any pixel
   change fails ("rendered pixels changed"). Host- or clock-dependent captures
   (`VisualBaseline.hostDependent`: Advanced logs, the physical-key event time) keep Captures are drawn without scroll indicators: their fade is a transient animation, and a mid-fade, partly transparent thumb blended differently on different CI hosts (#90).
   geometry and audit only.
3. **Capture output**: `app/build/visual-qa/<profile>/*.png`, `index.html` (contact
   sheet with findings) and `report.json`. With `GNSS_SCREENSHOT_DIR` set they go to
   `$GNSS_SCREENSHOT_DIR/visual-qa/` (CI uploads them in the acceptance evidence).

```sh
cd android
./gradlew testDebugUnitTest --tests '*VisualRegressionTest' --tests '*VisualAuditSelfTest' --console=plain
# open app/build/visual-qa/<profile>/index.html
```

### Changing the approved baseline

A geometry or pixel failure means the rendering changed. Do **not** re-record just to
make it pass.

1. Open the failing profile's `index.html` and compare against the V4.6 reference and
   the previous accepted captures (CI artifact of the approved commit).
2. If the change is a defect, fix the code.
3. If it is an intended, approved change, re-record:
   `GNSS_VISUAL_BASELINE=record ./gradlew testDebugUnitTest --tests '*VisualRegressionTest'`.
4. `VisualBaselineApprovalTest` now fails: every baseline file must match an approval
   line (file, SHA-256, reason) in `visual-baseline/APPROVALS.md`. Get the hashes with
   `sha256sum app/src/test/resources/visual-baseline/*.json`, replace the affected
   lines with a specific reason, and add the change to the ledger in
   `docs/ui-acceptance.md`. Reviewers see the JSON diff, the hash change and the reason
   together in the PR.

### Pixel comparison: evaluation

The same commit rendered on the local sandbox and on a GitHub runner produced 268 of
278 pixel-identical captures; the 10 differences were confined to host data (device
storage free space) on Storage health and Advanced logs. Robolectric's native renderer
is therefore deterministic for fixed fixtures, so exact pixel digests are enforced for
every other capture. Golden PNGs are not committed (about 17 MB per profile set);
digests detect a change and the CI capture artifact shows it. A Robolectric, JDK or
font upgrade can change every digest; treat that as a reviewed re-record.

To accept a layout-audit finding as intentional, add a `(Regex, reason)` entry to
`allowed` in `VisualRegressionTest`. The list is empty today; every entry needs a reason.

## 5. Mandatory self-review before delivering UI changes

Compilation and green functional tests are not evidence of good UI. Automated checks
and visual inspection complement each other; neither replaces the other.

1. Build the debug APK and run the visual suite (section 4).
2. Open the contact sheets for at least `day-360x800-1.0`, `night-360x800-1.0`,
   `day-360x800-1.5` and `night-800x360-1.0`. Inspect every changed screen and its
   neighbours yourself.
3. For each changed screen check: alignment to the 16dp page margin and 14dp card
   inset; consistent type roles; spacing rhythm; borders only where the pattern has
   them; corner radii; icon size/weight/alignment; chevron placement; action hierarchy
   (one primary per group, caution for destructive); disabled controls look disabled;
   no clipping, truncation, overlap or blank gaps; SOS dock and navigation intact.
4. Compare the same component across screens (rows, pills, inputs, buttons, dialogs).
5. Where an emulator is available, run `tools/ui-inspect.sh tour` or the CI emulator
   job and inspect the real rendering and UI Automator bounds.
6. Fix what you find and re-run the suite. Record new findings and fixes in the ledger.
7. Run the full gate: `./gradlew testDebugUnitTest lintDebug assembleDebug --console=plain`.
   Lint must not gain warnings from your change.

### Release criteria for UI work

- Visual suite and self-test pass; baseline changes are justified in the ledger.
- Full Android suite, lint and debug APK pass at the exact delivered SHA.
- Rendered self-review completed and recorded, including Night, large text, short and
  landscape layouts and dialogs.
- Physical-device items in [DEVICE-ACCEPTANCE.md](DEVICE-ACCEPTANCE.md) listed as open
  until the operator verifies them.

## 6. Coverage matrix

`●` covered by audit + geometry + capture in that profile. `K` keyboard state. `D` dialogs.

| Surface | day 360 1.0 | night 360 1.0 | day 360 1.5 | night 360×640 1.3 | day 480 | night landscape |
|---|---|---|---|---|---|---|
| Tracking: stopped / active / offline / reachable / permission / error | ● | ● | ● | ● | ● | ● |
| Tracking: SOS pending, urgent alert (+ scrolled) | ● | ● | ● | ● | ● | ● |
| Settings landing and its nested pages (Party & Command, Command access, Tracking policy, Field readiness, Emergency, Appearance) | ● | ● | ● | ● | ● | ● |
| Diagnostics Health / Activity / Tools (legacy routes open the owning segment), record details | ● | ● | ● | ● | ● | ● |
| Physical-key listening and real key-event result | ● | ● | ● | ● | ● | ● |
| Party & Command with keyboard | K | | K | K | | |
| Dialogs: stop tracking, review authorization, disable, re-enroll, instruction filter, retry, phone alert, invalid interval, unsaved edits | D | D | D | | | |
| Notifications (OS-owned content) | `NotificationVisualTest` | | | | | |

Retired on 20 Nov 2026 and no longer reachable: Identity & verification details,
Transfer recovery, Storage health, GNSS details, Command contact (old restored routes
map to their owners; `V46RefinementTest`).

Robolectric does not cover real IME
windows, OS permission and document-picker screens, toasts, TalkBack/Switch Access or
OEM rendering.

## 7. Known limitations

- Robolectric native rendering uses real framework Views and Skia but not a real
  device window manager, IME, GPU or OEM fonts. Emulator capture (CI) and physical
  devices are separate evidence levels.
- The local agent sandbox has no KVM, so emulator inspection runs in CI, not locally.
- Landscape on short phones: the SOS dock and navigation keep a fixed footer, so the
  scrolling content area is small (about 100dp at 800×360 with 24dp system bars).
  A side navigation rail or hiding navigation in landscape would need operator design
  approval.
- With the keyboard open, the SOS dock and navigation stay above it by design, which
  leaves a small form viewport on short screens. Real-device IME behaviour must be
  checked.
- Nested app-bar titles can ellipsize. The SOS caption wraps. Root tabs use a wrapping in-page title. The full text stays available (screen content, content descriptions,
  SOS history).
