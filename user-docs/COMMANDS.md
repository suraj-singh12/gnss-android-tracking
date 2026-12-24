# GNSS Android Tracking · commands

[Owner guide](README.md) · [Project state](../docs/PROJECT_STATE.md)

| Location | Purpose |
|---|---|
| Release folder | Check all downloads against the published list |
| Repository root | Check source and test both apps |

On macOS, in the folder containing all listed release files, stop on any mismatch.

```bash
shasum -a 256 -c SHA256SUMS
```

With the [development prerequisites](../README.md#build-and-test-from-source), run each command from the repository root. The last command exercises the Android sender and Command together.

```bash
git rev-parse HEAD
(cd android && ./gradlew testDebugUnitTest lintDebug assembleDebug --console=plain)
(cd command && go test -race ./... && go vet ./...)
(cd test-tools && go test -race ./... && go vet ./...)
test-tools/integration/run.sh --console=plain
```

[Bridge and browser checks](../test-tools/integration/README.md) · [Field setup](../README.md#quick-start)
