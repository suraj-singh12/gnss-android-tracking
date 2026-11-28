package core

// Compiled-in official preparation pack archive digests (issue #98). These are
// the trust anchors for managed acquisition: measured from the exact validated
// candidate artifacts, never from anything the download itself carries. The
// linux-x64 digest matches the natively built, smoke-verified candidate
// referenced in the issue #98 evidence. Windows/macOS digests are filled from
// the CI-built candidates before publication; empty means managed acquisition
// is honestly unavailable for that target until the operator publishes.
const (
	prepPackDigestLinuxX64   = "16ca19ccd4495531fe5079f1bbfc5ae6ba639df65ed5aa2fd33782f0942f4341"
	prepPackDigestWindowsX64 = ""
	prepPackDigestMacosARM64 = ""
)
