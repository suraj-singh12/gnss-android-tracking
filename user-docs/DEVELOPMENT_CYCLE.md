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
```

Check Android, Command, browser, maps and the real sender-to-Command bridge as applicable. The promotion check can reuse retained evidence for an identical tree. [SOP](../docs/SOP.md)
