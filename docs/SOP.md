# GNSS Android Tracking operating procedure

[Instructions](../AGENTS.md) · [Handoff](project-handoff.md) · [State](PROJECT_STATE.md) · [Owner guides](../user-docs/README.md)

## Change and verify

1. Inspect current refs, pending PRs and the relevant issue. Preserve local edits and the historical field baseline. Follow the [issue and approval rules](../AGENTS.md). Start one issue branch containing `devX` from live `dev`.
2. Read the affected [architecture](architecture.md), [Android](../android/README.md), [Command](../command/README.md) and [wire contract](../protocol/protocol-v1.md) sections. Keep evidence synthetic. Preserve identity, offline durability, receipt before acknowledgement and the independent human SOS decision.
3. Use the [source checks](../user-docs/COMMANDS.md) and [integration guide](../test-tools/integration/README.md). Record the actual environment, skipped tests and exact revision. For guides, resolve links, compare command paths and flags with source and render diagrams.
4. Review the full diff and proposed merge into dev. Require owner authorization and successful **GNSS qualification**. Check the landed tree. [Promotion validation](../.github/release/evidence.py) requires this repository’s dev branch, main ancestry and an identical integrated tree. If unrelated changes are pending, hold promotion until the complete diff is separately approved. Never bypass the gate for documentation.
5. After a promotion merges, `main` holds a merge commit that `dev` lacks. Reconcile it before further promotion. Open a PR into `dev` from a `devX` branch whose head contains the `main` tip, and merge it with a merge commit once **GNSS qualification** passes. Rulesets block direct pushes to `dev` and `main`.

## Distribution and recovery

Use the [release procedure](../README.md) only with separate authorization. Keep publication, native evidence and operator field acceptance distinct. For failure, preserve the immutable candidate, run ID and evidence before assessing a draft or retry. Re-run the failed jobs or re-dispatch the same candidate; the publish step resumes a matching draft and stops without writing when a release differs. Never delete a release tag or published asset to force a retry. For an interrupted field session, preserve queues and the stopped Command database. Follow [recovery](../user-docs/DEPLOYMENT_CYCLE.md) and report security concerns [privately](../SECURITY.md).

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

**Before work**, read the mandatory records and [live tracker](PROJECT_STATE.md), then [handoff](project-handoff.md), this procedure, [system map](../user-docs/SYSTEM_MAP.md) and the [owner guides](../user-docs/README.md). Reconcile them with live refs, PRs, issues, the implementation and relevant evidence. Identify design intent, constraints, owners and approvals. Reopen a settled decision only with a recorded reason.

**At each meaningful milestone**, update the owning record. Date the outcome, link evidence and record the decision, rationale, remaining risk and next action. Preserve prior entries. Keep credentials and private data out of Git. Separate proposals from owner approvals, and planned, in progress, blocked and completed work. Track implementation, merge, release, deployment or installation and independent verification separately. Distinguish production from development and software checks from hardware or field acceptance.

**Before handoff**, record results, skipped checks, limitations, dependencies, responsible person and the exact next action with its acceptance criterion. The next agent must be able to resume from this repository alone. **A task is not complete until its relevant project records are current.**
