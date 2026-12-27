# Repository agent instructions

Applies to the entire `gnss-android-tracking` repository. These are stable **working rules**, not a substitute for the checked-out source, current GitHub Issues or canonical documentation. If reality differs from an older note, verify the implementation and update the owning documentation; do not silently assume either is correct.

## 1. Current state and safe Git workflow

- Before edits, check `git status --short`, active branch, `git rev-parse HEAD`, upstream ancestry and a small relevant `git log`. Inspect the **current issue and PR state** using GitHub when available. Do not rely on SHA values, issue status or architecture summaries copied into old prompts.
- **Issue first, branch second.** Every finalized feature/fix must have one appropriately scoped GitHub Issue (or a deliberate set of linked, independently deliverable issues). Inspect existing issues for overlap and acceptance completeness before creating another. Do not create speculative feature branches or duplicate issues. Create exactly one independent working branch for each approved implementation issue, containing `devX` in its name (for example `feature/issue-22-devX-sync`). Branch naming is a convention, not permission to start implementation.
- **Historical field-tested stable reference (not a new-branch parent):** `d78ef85e689ca43281127599e814b04cb99aefc8` remains the operator-accepted field-tested application baseline as of 2026-10-15. Preserve this reference for provenance/comparison; it is **not** the default starting point for new work, and integration CI passing does not make an integration revision field-tested stable.
- **Starting point:** fetch the latest remote `dev`, verify ancestry and a clean checkout, and branch from its exact SHA for the approved issue. Record the parent in the PR.
- **Branch flow:** latest remote `dev` → issue-specific `devX` → reviewed PR into `dev` → integrated qualification → owner-approved `dev`-to-`main` promotion PR → `release/vX.Y.Z` → exact-revision qualification → immutable `vX.Y.Z` tag → verified GitHub release. Feature branches target only `dev`. Keep `main` at the approved release baseline. Each promotion leaves a merge commit on `main` that `dev` lacks; reconcile it into `dev` by PR before the next promotion ([SOP](docs/SOP.md) step 5).
- Prepare the Android version name and increasing version code, changelog and release documentation in `dev` before promotion. Reconcile release-only corrections into `dev` through the issue workflow before starting further development. Preserve historical refs and aliases.
- The owner authorizes feature merges, main promotion and publication. A passing check does not authorize any of these operations.
- **Stable is an operator acceptance decision, not a CI label.** Green checks and matched assets are evidence, not proof of field stability. Preserve the approved `d78ef85e` reference and do not call a new commit stable until the operator accepts it.
- Do not close issues, create releases, delete branches, reset shared state, force-push or rewrite unrelated commits without explicit approval. Leave unrelated working-tree changes untouched.
- Existing stacked feature/terrain PRs and other in-progress branches must not be merged, retargeted or overwritten incidentally. Check for overlaps before changing shared code.
- Implement one coherent approved issue per branch. If a feature is too broad, define independently testable linked issues before branching; if several changes form one inseparable acceptance outcome, keep them in one issue and execution. Open a reviewable PR with linked issue, exact head SHA, tests and limitations. Wait for operator approval before integration.
- **Single workspace:** work only in the permanent checkout (no extra clones or external worktrees); never overwrite uncommitted work. Current release line: 2.1.0 (versionCode 5), see `docs/project-handoff.md` for state and open acceptance items. Map downloads have no total deadline by design (stall watchdog plus 6 h job ceiling); keep `map_transfer_deadline_test.go` passing.
- **Canonical agent guidance:** `AGENTS.md` on `main` is the canonical copy (the former documentation-only `chore/codex-repo-instructions` branch was retired on 2026-11-23). Change it only through the normal issue → `dev` → `main` flow. Feature specifications belong in GitHub Issues, not in this universal policy.

## 2. Mandatory reading order

Start with these repository instructions, then read the [product overview](README.md), [handoff](docs/project-handoff.md), [operating procedure](docs/SOP.md), [project state](docs/PROJECT_STATE.md) and affected [owner guides](user-docs/README.md). Follow the topic order below for the task.

Use the current checkout and live GitHub state to separate the last published build, stable source, work on dev and operator acceptance. Keep private locations and enrollment data out of documentation.

### Task-specific references

1. **Read `AGENTS.md` at the start of every task**, compare it with `AGENTS.md` on `main` and current operator instructions. Report any contradictions or outdated rules to the operator before implementation. Do not silently assume the file remains aligned.
2. **The current GitHub Issue/PR** for feature requirements, acceptance conditions and dependencies; inspect its latest comments and relevant recent code changes.
3. **`README.md`** for the product map and build entry points.
4. **`docs/architecture.md`** for cross-component authority, recording, data flow and persistence; consult affected sections, not necessarily the entire file.
5. **`protocol/protocol-v1.md`** and `protocol/fixtures/` for wire contracts or compatibility work. This is the normative cross-app contract.
6. Component guidance **only for components touched**: `android/README.md`, `command/README.md`, `test-tools/README.md`, `test-tools/integration/README.md`, `android/DEVICE-ACCEPTANCE.md`. For UI changes also consult `docs/design-system.md`, `docs/ui-acceptance.md` and `docs/ui-preservation-matrix.md`. For Command UI implementation, the approved V5.14 reference (`docs/design-system.md` § Current Command V5.14 contract) is the visual authority, `command/web/workspace.js` stays presentation-only, and `test-tools/integration/command-v514-workspace.cjs` is the primary browser gate alongside the affected existing suites. For Android UI implementation, follow `android/UI-DEVELOPMENT.md` (design tokens, shared `NativeUi` components, live inspection, `VisualRegressionTest` and the mandatory rendered self-review).
7. Read the **actual relevant source, callers/callees, tests, configuration and recent diffs**. Broaden inspection only when dependency edges or a failing test justify it.

No generated “current architecture” snapshot or previous agent summary is authoritative. Source + present Git state + current issue + canonical contract establish the truth. Avoid repeatedly dumping/reading the whole repository, unrelated issues or all documents on every task. If using a retained understanding from earlier work, quickly verify the specific changed interfaces and upstream diffs before relying on it.

## 3. Preserve the system's authorities

- **Android** owns actual GNSS measurements, local Room durability, tracking sessions and outbound transmission. **Command** owns durable receipt/ACK, raw SQLite history, quality policy, recording windows, chronological projection, distance and display. `protocol-v1.md` owns interchange.
- Reuse and extend the existing architecture, canonical IDs, persistence, sender, transaction boundaries, evidence, correction/projection/checkpoint machinery and tests. Do not add competing databases, parallel tracking/recording authorities, duplicate queue engines or architecture rewrites without evidence that existing mechanisms cannot safely satisfy requirements.
- Preserve immutable original message/observation identities, session sequences, measurement timestamps, accepted/rejected reasoning, transactional **durable storage before ACK**, idempotent retries, retained raw data, SOS and its separate operator acknowledgement.
- Never invent GNSS fixes, connect recording/session/unknown gaps as real traveled distance, convert old history into fresh live position or claim synchronization solely because a request returned 200. Quality and operator recording controls remain authoritative.
- Field operation is **offline-first**: local Wi-Fi, no SIM/internet/cloud dependency, offline assets; Android and portable Command must work independently. Command source development must remain practical on macOS and Windows, separately from packaged/release binaries.
- The number of phones is **variable**. Use **20 simultaneous phones as the ordinary capacity/performance benchmark**, including a 21st joining later where relevant, but never hard-code a 20-device maximum.
- Android OS restrictions, background-service behavior, timing and battery limits must be represented accurately. A successful Linux CI cross-build is not proof of actual Android, macOS or Windows runtime behavior.

## 4. Efficient implementation and verification

- Inspect first, identify/reproduce a failure or measurable bottleneck, then implement the smallest coherent safe change. Prefer **one complete execution** covering targeted implementation, regression tests, self-review, documentation, commits and a review PR, rather than unnecessary staged re-prompts.
- Start with fast, relevant tests; use existing build/test caches when safe. Do not rerun expensive full suites after every small edit. **Before marking a PR ready**, run required complete regressions, end-to-end real Room/Sender → Command checks for cross-app changes, browser/UI tests for UI changes, and measured stress/race tests for concurrency/performance changes.
- Existing verification entry points: `cd android && ./gradlew testDebugUnitTest lintDebug assembleDebug --console=plain`; `cd command && go test -race ./... && go vet ./...`; `cd test-tools && go test -race ./... && go vet ./...`; `test-tools/integration/run.sh --console=plain`. Follow the component guides for setup, execution and any additional checks.
- For real cross-app integration, a skipped bridge test is **not** a pass. Keep unit tests, race checks, native-runtime acceptance, network fault injection and actual field validation distinct. Never fabricate counts, performance, timings, device reachability or verified artifacts.
- Maintain compatibility for old stored data and negotiated older protocol peers. Add tests for restart, error/ACK loss, duplicates, malformed input, partial synchronization, device churn, SOS/live priority and policy/recording boundaries as appropriate.
- Prefer profiling to speculative performance rewrites. Record comparable baseline/after metrics, exact workload and environment, including bytes, observation counts and stage timings when throughput is involved.
- Update the **existing owning documentation** for any changed behavior; avoid parallel documents or duplicated instructions. Preserve the established design/UI vocabulary and existing interfaces unless the issue explicitly authorizes a change.

## 5. Pull request and reporting contract

- Use a focused issue-linked PR normally **to `dev`**, unless the operator explicitly approves another destination. Re-fetch the `dev` target before PR review, reconcile approved upstream updates safely (without rewriting unrelated/shared branch history), then verify the exact parent/source/test and current target SHAs. Review the actual diff for scope, data loss, security, compatibility and unintended rewrites.
- The required `GNSS qualification` check runs on GitHub’s proposed PR merge revision. Promotion PRs come from this repository’s `dev`, contain the current `main` in their ancestry, and qualify the proposed integrated tree. Release qualification binds the APK, three Command executables and CI evidence to the immutable release candidate SHA.
- Release/acceptance gates must distinguish Android real-device behavior, macOS native Command, Windows native Command, browser UI and offline/LAN operation from cross-compiled CI artifacts. Explicitly list platforms not actually tested. Final report: root cause/requirements, concrete modifications, tests with pass/fail/skip, performance numbers where applicable, exact branch and commit, PR + CI/artifact links, unsolved issues, and field/native limitations. Never claim a future test, upload, merge or release has happened unless confirmed.
- Merge or close an issue only with explicit owner authorization.
- **Publication:** the owner dispatches `Publish GNSS pre-release` from `main` with version, canonical release branch and full candidate SHA. The workflow verifies retained exact-revision evidence or runs qualification, checks the permanent APK signer and the exact native executables, and verifies all six downloads. See the Build and release verification section of [README.md](README.md). To recover a stopped publication, re-run it with the same candidate; never delete a tag or published asset to force a retry. Keep field acceptance separate from the CI-qualified pre-release.
- The software is licensed under GPL-3.0-only. New dependencies must be GPL-3.0-compatible and listed in `THIRD_PARTY_NOTICES.md`.

## 6. Mandatory UI/UX design intelligence and operator design gate (Issue #62)

**No application UI implementation before explicit design approval.** For any new or modified user-facing screen, control, workflow, interaction, layout or visual behavior, first prepare a design proposal, show it to the operator and stop. A request to implement a feature, previously approved unrelated design, or existing component convention does **not** constitute acceptance of a new visual design. After explicit approval of the specific proposal and scope, implement it in the linked issue; do not use approval as permission to merge. Pure documentation/prototyping and non-visual code work can continue without changing the app UI.

**Persistent repository intelligence, not repeated screenshot loops.** Read and maintain the existing `docs/design-system.md` (design language, screen ownership, component and navigation inventory, prior decisions and reference patterns), `docs/ui-preservation-matrix.md` (authoritative functionality/placement to preserve), and `docs/ui-acceptance.md` (evidence and quality gates). Prefer updating these documents and existing components over spawning parallel design documents, new controls, or a replacement architecture. Read only the affected portions and verify against current relevant source/PR changes before relying on them.

For each UI-impacting issue:
1. **Understand and scope:** locate the user goal, screen, ownership, existing component(s), navigation paths, adjacent experiences and backend safety/authority constraints. Record `keep / affected / proposed`. Check desktop/narrow/native layouts, empty/populated/loading/error states, disclosures, long text, keyboard/accessibility, SOS visibility and overlap.
2. **Research selectively:** consult authoritative Apple Human Interface Guidelines for clarity, hierarchy, progressive disclosure, layout and interaction quality, *adapted* to Android native conventions and Command's offline browser platform. Study proven, relevant map/time/operational applications when a problem is new; cite what pattern is applicable and why. Do not repeat research for already-settled patterns or imitate visual styling blindly.
3. **Design intentionally:** choose placement based on task frequency and importance. Preserve map-first work, status truth, safety access, no overwhelming permanent diagnostics, one consistent design language, reusable components, quiet surfaces and accessible controls. Use progressive disclosure for secondary/technical detail; ensure responsive behavior.
4. **Present exact, app-specific proposed UI:** show actual proposed GNSS layout and content—not generic reference images—with realistic controls, interactions, appropriate states, desktop/mobile as relevant and a clickable prototype where interactions materially affect the result. Label simulations and source revision; distinguish current captured evidence from proposed rendering. Explain what remains unchanged and what changes. **STOP for explicit operator selection/approval.**
5. **Only after approval:** implement against the frozen approved proposal, update the relevant existing design inventory and decisions, run targeted functional/accessibility/interaction checks plus proportionate rendered verification for substantial UI changes. For Android, use the existing tokens/components, run the visual regression suite and complete the rendered self-review in `android/UI-DEVELOPMENT.md` §4–5 before delivery; never re-record the geometry baseline merely to pass, and justify every baseline change. Do not repeatedly screenshot-review already-settled unchanged components. Report any material visual divergence for a new operator decision instead of improvising.
6. **PR gate:** include issue link, approved design reference and decision, component reuse, affected states and verification evidence; do not claim screenshot fidelity, real-device behavior or design approval that was not actually obtained.

Operator intent: consistent and attractive professional UI, easy comprehension, high-value information in focus, little visual noise, discoverable secondary tools, and deliberate rather than merely functional interactions. Prefer Apple-style *principles* over copying an Apple appearance into GNSS.

## 7. UI proposal quality: reject before operator review (Issue #62, second pass 2026-11-01)

The operator rejected first-pass interactive proposals for duplicated facts, inconsistent components, overflowing labels, and uneven hierarchy. **The first-pass proposals are superseded, not approved implementation targets.** Never reuse their screenshots as proof of the present application. Use the exact latest relevant application branch/commit and inspect **current source and newly rendered live captures where possible**, explicitly distinguishing source inspection, old evidence, and newly captured evidence. A screenshot from an old/closed issue is not evidence of the current screen.

**Design acceptance is a hard gate before presenting even a proposal:**
- **Information economy:** one authoritative home for each fact and action within a workflow. Duplicating vital SOS status in an independent safety dock and its diagnostic record may be justified; redundant headings, modes, breadcrumbs, dates and generic help text may not. Give a concrete purpose to each repeated value.
- **Hierarchy:** protect primary task/canvas; show immediate actionable state first, context second and raw diagnostics only by an intentional disclosure. No raw JSON, large accordion, or permanently expanded technical block on the map.
- **Visual grammar:** use shared components/tokens and common labels, radii, spacing and interaction semantics; do not invent a new miniature UI language in each feature. Do not trade visibility or accessibility for ornamental minimalism.
- **Bounded rendering:** test realistic longest names, dates, translated/large text, errors, empty/loading/overflow, touch and keyboard, all relevant panel states. No unintentional clipping, horizontal page overflow, off-screen actions, obscured SOS, multi-line controls that collide, or content hidden below sticky rails. A deliberately scrollable content area must be visibly bounded, keyboard-reachable and retain important actions.
- **Responsive architecture:** choose different arrangements for compact/wide layouts where needed; never merely compress desktop controls onto a phone width. Prioritize map, playback/recording and SOS, then move secondary tools into a predictable menu/sheet.
- **Interaction fidelity:** preview opened/closed panels, click targets, cancel/confirm/error, navigation, focus return and scroll containment. Interactive mockups are **simulations**; do not falsely claim they perform GNSS, SOS, recording, ACK or saved evidence.
- **Independent self-critique before review:** run a brief adversarial pass across every affected surface: *What is redundant, confusing, clipped, illegible, displaced, unreachable, inconsistent, or misleading?* Correct issues without repeatedly recapturing unaffected screens. Inspect one representative rendered state per important layout/state change, plus focused interaction/overflow checks.

**Stop conditions:** if the proposal has known material defects, clearly label it **not ready** and do not seek approval. Provide the concrete defects and corrected exact-app proposal first. Approval must name the specific version, screen scope and design artifact; otherwise remain in design-only mode. No runtime UI implementation from a merely discussed or superseded proposal.

## Documentation maintenance after every merge into main

The developer or agent responsible for the merge must complete this review, including for documentation-only merges.

1. Inspect the actual landed `main` commit, its tree and the relevant diff against the previous tip.
2. Review affected engineering documents and the handoff against that implementation.
3. Review the corresponding owner guides in `user-docs/`.
4. Update affected architecture diagrams, system maps, commands, workflows, infrastructure descriptions and project state.
5. Correct outdated references and broken links. Check command names against the implementation and render changed diagrams.
6. Distinguish implemented, merged, released, deployed or installed, and verified states. Tie evidence to the revision and environment tested.
7. Record unresolved work, limitations and the next safe action.
8. Confirm the documentation review in the completion report before declaring the work complete.

Include foreseeable documentation changes in the original PR. After integration check consistency once more. If a discrepancy remains, make a focused documentation correction through the normal workflow. Leave accurate files alone. Record a clean review in the closeout without creating a follow-up commit just to record the review.

## Live Project Tracker Standard

**Before work**, read the mandatory records and [live tracker](docs/PROJECT_STATE.md), then [handoff](docs/project-handoff.md), [SOP](docs/SOP.md), [system map](user-docs/SYSTEM_MAP.md) and the [owner guides](user-docs/README.md). Reconcile them with live refs, PRs, issues, the implementation and relevant evidence. Identify design intent, constraints, owners and approvals. Reopen a settled decision only with a recorded reason.

**At each meaningful milestone**, update the owning record. Date the outcome, link evidence and record the decision, rationale, remaining risk and next action. Preserve prior entries. Keep credentials and private data out of Git. Separate proposals from owner approvals, and planned, in progress, blocked and completed work. Track implementation, merge, release, deployment or installation and independent verification separately. Distinguish production from development and software checks from hardware or field acceptance.

**Before handoff**, record results, skipped checks, limitations, dependencies, responsible person and the exact next action with its acceptance criterion. The next agent must be able to resume from this repository alone. **A task is not complete until its relevant project records are current.**

## Permanent milestone evidence

Before closing, handing off or reporting any milestone as complete, preserve its authentic evidence in GitHub. Follow the [operating procedure](docs/SOP.md). A local workspace, a chat attachment or expiring CI artifacts alone cannot satisfy this requirement.

- Keep large media on a separate `evidence/issue-<number>-<description>` branch. Preserve the original screenshots, before-and-after comparisons, available recordings, test reports, CI failures and retries, build provenance and SHA-256 manifest. Identify simulations, intermediate builds, missing evidence and unverified claims explicitly.
- Use an immutable commit link and a revision-specific path. Add new snapshots without replacing earlier files or rewriting history. Link the archive from the issue, PR, live tracker, handoff and affected documentation. Record the exact source head, tested merge, tree, run and attempt.
- Review all files for sensitive data before uploading. Never publish credentials, private field data, sensitive logs or debug-signed binaries. Retain restricted artifacts only in an authorized private destination. If unavailable, preserve safe metadata and checksums, and report the gap.
- Verify the published snapshot from a clean, isolated read-only checkout or archive export. Check hashes, links, original media, offline galleries and qualification records. The single-workspace rule allows this disposable verification copy. Record the outcome and any remaining owner action before closeout. Preservation never grants acceptance or permission to merge or release.
