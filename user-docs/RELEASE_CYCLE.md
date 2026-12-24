# GNSS Android Tracking · release cycle

[Owner guide](README.md) · [Project state](../docs/PROJECT_STATE.md)

```mermaid
flowchart TD
  Version[Prepare version and notes in dev] --> Main[Approved main]
  Main --> Ref[Exact release/vX.Y.Z revision]
  Ref --> Gate[Owner starts pre-release workflow]
  Gate --> Test[Qualify signed APK and native Command builds]
  Test --> Match[Check manifest and hashes]
  Match --> Publish[Publish tag and verify downloads]
  Publish --> Field[Record physical acceptance separately]
```

Use the same revision for the APK and laptop build. The preparation pack has its own release process. A successful software check leaves field acceptance to the operator. [Release verification](../README.md)

If publication stops part-way, re-run the failed jobs with the same inputs. The workflow continues the existing draft and adds only missing files. It stops and changes nothing if the draft or release differs from the tested files. Inspect such a draft before deleting it.
