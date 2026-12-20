//go:build !darwin || !cgo

package sys

import "errors"

// ProbeSACLockScreenSymbol is unavailable on non-darwin or non-cgo builds.
func ProbeSACLockScreenSymbol() error {
	return errors.New("SACLockScreenImmediate requires darwin with cgo enabled")
}

// LockScreenImmediate is unavailable on non-darwin or non-cgo builds.
func LockScreenImmediate() error {
	return errors.New("SACLockScreenImmediate requires darwin with cgo enabled")
}
