# Issue 114 preparation resources and reliability

Baseline `8074239647a0fed700ed3ed9b21a84a3fbf1cc68` is the merged #113 result on `dev`. The checkout was clean and `AGENTS.md` matched `dev` and `main`. Work takes place on `devX/issue-114-preparation-reliability`. [Accepted source and map behavior](../issue-113/REPORT.md)

## Frozen workload and limits

The performance replay uses the 10 km-radius request at 39.745°N, 75.548°W. It serves the original checksum-verified Delaware OSM extract and controlled HGT and categorical WorldCover source bytes via loopback. All products, including native numeric elevation and the version-bound WorldCover window, run through Command. The authenticated Linux x64 preparation pack is v1.1.0. The active case prepares the same map again from a warm cache while the browser workload sends 600 observations per starting phone, with a late 21st joining while HTTP uploads are outstanding. An idle case holds the same map and warmed inputs. Runs with one or five starting phones are diagnostic. The Cloud host has five visible logical CPUs with a four-CPU quota and a 16 GiB memory limit. The Linux process-tree RSS sample may double-count shared pages. This experiment does not qualify an individual 8 GB laptop or a physical phone network.

Acceptance requires exact stored observation and distance verification, successful publication of all products at the original detail, one native preparation operation at a time and the existing durable receipt, control, LIVE and SOS gates. For this replay the warm map must finish within 60 seconds. The Command and native tree must stay below 2.25 GiB sampled RSS, with a 1.5 GiB native-worker budget, keeping over 5 GiB available on an 8 GiB-class system for the OS, browser and other load. New staging has a 2 GiB limit and requires a 512 MiB free-disk reserve. A tree cancellation must clear the test workers within three seconds. Bounded native stdout is 8 MiB and retained stderr is 16 KiB. The replay will report history ACK p95, fresh LIVE and SOS ACK worst case, browser SOS visibility and backlog drain. For those latency comparisons the active run may use up to twice the paired idle measurement plus 250 ms of jitter, and must pass the existing ten-second priority gate. The same limits apply before and after the changes. The retained source, approval and package limits still apply.

## Impact map

| Requirement | Existing owner | Verification |
| --- | --- | --- |
| Resource containment and throughput | Preparation stage orchestration, native pack runner, existing terrain guard and SQLite publication | Native replay under fleet load, matching product bytes, process output and tree fault tests |
| Source integrity, freshness and recovery | Regional publisher snapshots, Skadi source cache, WorldCover coverage and block cache, pack validation | Conditional publisher fixtures, checksum and fault injection, offline and restart recovery |
| Retention and immutability | Source-cache staging and existing map library and pins | Concurrent preparation and cleanup, retained recovery inputs and pin regressions |
| Equivalent preparation | GTERR001 source provenance and immutable Format 2 publication | Repeat the same source inputs, compare stored products and IDs, reopen the store and repeat |

## Execution record

The #113 checkout is the comparison control. The diagnostic baseline confirmed that warm estimate and native work run while the HTTP application is in use. It also reproduced a second map ID for an identical warm request. The native settings, stored product identities, focused tests and full acceptance status are recorded after verification.
