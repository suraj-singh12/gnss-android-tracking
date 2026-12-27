# GNSS Android Tracking · development cycle

[Owner guide](README.md) · [Project state](../docs/PROJECT_STATE.md)

```mermaid
flowchart TD
  Issue[Approved issue] --> Work[Branch from dev with devX in name]
  Work --> PR[PR to dev]
  PR --> Check[Qualify proposed merge and review]
  Check --> Dev[Verify landed dev tree]
  Dev --> Scope{Full change set approved?}
  Scope -->|No| Hold[Hold promotion]
  Scope -->|Yes| Main[Qualify dev to main PR and verify merge]
  Main --> Sync[Reconcile main into dev by PR]
```

Check Android, Command, browser, maps and the real sender-to-Command bridge as applicable. The promotion check can reuse retained evidence for an identical tree. Each promotion adds a merge commit to main, so reconcile main into dev before the next promotion. [SOP](../docs/SOP.md)

## Find the evidence for a milestone

Follow the commit-pinned archive link in the [project tracker](../docs/PROJECT_STATE.md) or PR. The [Android review example](https://github.com/suraj-singh12/gnss-android-tracking/tree/68efc9271d400c80b88cdf9bbb3c40b2789335df/docs/design/evidence/issue-150/bb9813bab84a) has separate downloads for highlights and the full gallery. Extract the ZIP before opening its HTML. The README explains which revision was tested, how to check the files and which field checks remain open. Keep each revision’s evidence under the [retention procedure](../docs/SOP.md), even after CI artifacts expire.
