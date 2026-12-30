//go:build (darwin && !cgo) || (!linux && !windows && !darwin)

package desktopcontrol

// newPlatformController is the fallback for a build with no real
// screen-capture/input-injection backend: macOS without cgo (the
// CGO_ENABLED=0 darwin cross-compile leg -- CGEvent/CGDisplay have no
// pure-Go syscall equivalent, so only the native, cgo-enabled
// darwin-release build gets the real implementation in
// controller_darwin.go), or any OS this package hasn't been taught
// about yet. Screenshot/Input calls against a Manager built on this
// return ErrUnsupported rather than the manager ever claiming a
// session succeeded.
func newPlatformController() (Controller, error) {
	return nil, ErrUnsupported
}
