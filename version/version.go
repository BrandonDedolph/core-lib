// Package version exposes the build version and the identity of the program
// linking core-lib: each front end (core, core-app, core-tui) sets Product and
// Repo before anything reads them: in an init() of a package its main links
// (core-desktop-app's internal/identity), so its tests see them too.
//
// At build time the linker stamps these via -ldflags. Without
// stamping the strings remain "(devel)" and "unknown".
package version

import (
	"fmt"
	"runtime"
)

var (
	// Version is the semver tag at build time, or "(devel)".
	Version = "(devel)"

	// Commit is the git SHA at build time, or "unknown".
	Commit = "unknown"

	// Date is the build date (RFC3339), or "unknown".
	Date = "unknown"

	// Product names the program in the User-Agent the cover-art lookups
	// send ("core", "core-app", "core-tui"). The default is the CLI,
	// cmd/core, which lives in this repository.
	Product = "core"

	// Repo is the owner/name of the repository the program's own releases
	// come from: the "is there a newer version?" check and self-update read
	// it. A front end that bundles cmd/core stamps both with -X (core-app's
	// release builds core with Repo=BrandonDedolph/core-desktop-app), so
	// the bundled CLI updates with the program it came with.
	Repo = "BrandonDedolph/core-lib"
)

// Full returns a human-readable version string for the --version flag.
func Full() string {
	return fmt.Sprintf("%s (commit %s, built %s, %s/%s)",
		Version, Commit, Date, runtime.GOOS, runtime.GOARCH)
}
