# GNSS Android Tracking · installation and recovery

[Owner guide](README.md) · [Project state](../docs/PROJECT_STATE.md)

```mermaid
flowchart TD
  Download[Get matching APK and Command build] --> Verify[Verify manifest and checksums]
  Verify --> Setup[Install phone app and start Command]
  Setup --> Map[Save and check offline maps]
  Map --> Test[Check phone permissions and LAN receipt]
  Test --> Run[Track and monitor last contact]
  Run -->|Link lost| Queue[Preserve pending fixes]
  Queue --> Retry[Reconnect and verify acknowledgements]
```

Use [Quick start](../README.md#quick-start) and the [device checklist](../android/DEVICE-ACCEPTANCE.md). Keep the dashboard local. Confirm the phone uses the laptop’s LAN address. Physical-key SOS requires the app in the foreground.

Before changing versions, stop Command and privately back up its database. Preserve phone data. If a build fails, verify database and Android signing compatibility before restoring a known-good setup. Never uninstall a phone holding unsent data.
