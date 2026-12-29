// Package build holds version metadata injected at build time via -ldflags.
package build

var (
	Version   = "dev"
	GitCommit = "unknown"
	BuildTime = "unknown"

	// Source is where this version's source can be found. The AGPL asks that
	// people using a changed version over a network be offered it.
	Source = "https://github.com/Missions21-Ecosystems/joseph"
)
