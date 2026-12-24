# GNSS Android Tracking · system map

[Owner guide](README.md) · [Project state](../docs/PROJECT_STATE.md)

```mermaid
flowchart TD
  Sat[GNSS satellites] --> Phones[Android tracking phones]
  Phones --> Store[Room on each phone]
  Store -->|Local Wi-Fi| Receiver[Command receiver on laptop]
  Receiver --> DB[Private SQLite history]
  DB --> UI[Local browser dashboard]
  Prep[Map and terrain sources] -->|Before field use| Maps[Saved offline maps]
  Maps --> UI
  Receiver -->|Durable receipt| Phones
```

Field tracking uses the local network. The laptop can keep displaying saved history while a phone is out of range. Check the age of each position. [Components](../README.md#components)
