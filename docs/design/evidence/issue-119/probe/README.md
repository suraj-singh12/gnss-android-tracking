# Phase A native View probes

These tests were loaded from an audit-only directory against the clean Android baseline. The application and its committed test source were unchanged. The probes intentionally use synthetic `Operational` and Room states.

- `RefreshAuditTest.kt` compares the same readiness control through idle, six distinct GNSS age changes and an active form. It records view attachment, focus, caret and TextView assignments. The test does not claim that intermediate TextView values were drawn to screen.
- `StateCaptureAuditTest.kt` renders the exact current MainActivity with explicit synthetic reachability, no fix, freshness, waiting delivery, paused/rejected delivery and all SOS steps in both themes. `VisualCapture` writes the images under `app/build/visual-qa/issue119-*`.

Run from Android in a clean disposable checkout with those two files in an otherwise empty external folder. Supply a Gradle init script which adds that folder to the existing test source set:

```groovy
gradle.projectsEvaluated {
    gradle.rootProject.findProject(':app').android.sourceSets.test.java.srcDir('/absolute/path/to/audit-probe')
}
```

```bash
./gradlew -I /path/to/audit-init.gradle :app:testDebugUnitTest \
  --tests '*RefreshAuditTest' --tests '*StateCaptureAuditTest' --console=plain
```

This audit reproduces Activity content churn and focus loss. Window frame timing and a physical display diagnosis need a suitable Android runtime and the original reproduction.
