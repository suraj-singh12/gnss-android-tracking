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

Use [Quick start](../README.md) and the [device checklist](../android/DEVICE-ACCEPTANCE.md). Keep the dashboard local. Confirm the phone uses the laptop’s LAN address. Physical-key SOS requires the app in the foreground.

### Android review build only · #150

On a spare test phone, set the party and laptop address in **Settings → Party & Command**. Open **Field readiness** and use **Fix** for each required permission. Pair separately under **Command access** for remote instructions.

The Tracking title says whether collection is running. Check **Fix** and **Last fix** before relying on the accuracy value. When Command is unreachable, watch **On phone**. Tap the **Command** row in Delivery to check saved messages, unresolved items and the last receipt. **Sync now** stays in place and enables when a transfer is eligible. Reconnect before retrying. A receipt confirms storage. Only acknowledgement by an operator resolves the corresponding SOS.

Use **Diagnostics → Activity → Alerts** to reopen a message. **Close** and **Stop output** leave the recipient decision open. Use **Acknowledge** to respond. Do not install a PR-signed test APK over a field installation.

Before changing versions, stop Command and privately back up its database. Preserve phone data. If a build fails, verify database and Android signing compatibility before restoring a known-good setup. Never uninstall a phone holding unsent data.
