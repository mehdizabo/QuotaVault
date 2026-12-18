//go:build !darwin || !cgo

package wallet

// BiometricAvailable reports whether Touch ID can be evaluated on this Mac.
// Non-darwin builds (and darwin builds without cgo) have no Touch ID gate.
func BiometricAvailable() bool {
	return false
}

// AuthenticateBiometric is a no-op outside macOS with cgo: the vault stays
// unguarded there.
func AuthenticateBiometric(reason string) error {
	return nil
}
