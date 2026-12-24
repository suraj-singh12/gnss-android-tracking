# GNSS Android Tracking · architecture

[Owner guide](README.md) · [Project state](../docs/PROJECT_STATE.md)

```mermaid
flowchart TD
  Fix[Save fix and session on phone] --> Send[Send pending message]
  Send --> Commit[Validate and commit once on laptop]
  Commit --> Ack[Return receipt to phone]
  Ack -->|Receipt missing| Send
  Commit --> Quality[Apply quality and recording rules]
  Quality --> Track[Display track and distance]
  Commit -->|SOS| Alert[Show pending alert]
  Alert --> Human[Operator acknowledges separately]
```

The phone retains unconfirmed data for retry. Command keeps raw history and avoids counting gaps as movement. Delivery alone leaves an SOS awaiting human acknowledgement. [Detailed architecture](../docs/architecture.md) · [Protocol](../protocol/protocol-v1.md)
