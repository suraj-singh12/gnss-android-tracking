# GNSS Android Tracking · infrastructure

[Owner guide](README.md) · [Project state](../docs/PROJECT_STATE.md)

| Resource | Controlled by | Purpose |
|---|---|---|
| Android 8+ phone | Party member | Precise location permission, tracking service and local queue |
| Trusted Wi-Fi | Field team | Phones send to the laptop LAN address on TCP 8080 by default |
| Command laptop | Operator | SQLite, saved maps, recording and local dashboard on 127.0.0.1 port 8081 |
| Map preparation | Operator | Online preview and source downloads before offline use |
| GitHub Actions and Releases | Maintainer | Qualify source and distribute matched builds |

Keep the dashboard on the laptop and protect database backups like credentials. Remote phone controls require enrollment and approval on both sides. [Android guide](../android/README.md) · [Command settings](../command/README.md)
