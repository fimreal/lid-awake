package version

import (
	"fmt"
	"runtime"
)

var (
	Version   = "v0.1.0-dev"
	Commit    = "unknown"
	BuildDate = "unknown"
)

// String formats version output according to spec section 3.3.7.
func String() string {
	return fmt.Sprintf("lid-awake %s (commit %s, built %s, %s/%s)", Version, Commit, BuildDate, runtime.GOOS, runtime.GOARCH)
}
