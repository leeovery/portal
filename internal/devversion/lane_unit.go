//go:build !integration

package devversion

// integrationBuild reports whether this build has the integration tag, whose
// test sandboxes no release carries.
const integrationBuild = false
