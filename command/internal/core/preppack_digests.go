package core

// Compiled-in official preparation pack archive digests (issue #98). These are
// the trust anchors for managed acquisition: measured from the exact validated
// candidate artifacts, never from anything the download itself carries. The
// all three digests are measured from the exact CI-built v1.1.0 candidates of
// preparation-pack run 46200618904 (native per-platform builds, smoke-verified
// on each runner). The operator action for durable official hosting is to
// publish those exact artifact files byte-identical at the compiled-in release
// location; any rebuild produces different archive bytes (tar/zip metadata is
// not normalized), so the published files must be these exact artifacts.
const (
	prepPackDigestLinuxX64   = "28d9f63c912c5b651174c02ea42dbbdefd05f496032365289a65ebd18ab3958d"
	prepPackDigestWindowsX64 = "58d53bd0e0eee52bf2176a173762546ce6430ef2eec2eddf092b2fd25214b6bc"
	prepPackDigestMacosARM64 = "c00725072439c54ae40032a7ed7bd2c0499462ac03e7b55bd0d803cc5e303a19"
)
