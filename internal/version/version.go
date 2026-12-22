// Package version holds build metadata injected at link time via -ldflags.
package version

// These are overridden at build time, e.g.
//
//	go build -ldflags "-X github.com/TuetrungNguyen/vaultwatch/internal/version.Version=v0.1.0"
var (
	Version = "dev"
	Commit  = "none"
)

// String returns a human-readable version string.
func String() string {
	return Version + " (" + Commit + ")"
}
