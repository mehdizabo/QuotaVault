//go:build darwin && cgo

package wallet

/*
#cgo darwin LDFLAGS: -framework LocalAuthentication -framework Foundation
#include <stdlib.h>

int qv_biometric_available(void);
int qv_biometric_authenticate(const char *reason);
*/
import "C"

import (
	"errors"
	"unsafe"
)

// BiometricAvailable reports whether Touch ID can be evaluated on this Mac.
func BiometricAvailable() bool {
	return C.qv_biometric_available() != 0
}

// AuthenticateBiometric asks the user to unlock the vault with Touch ID.
// Machines without Touch ID (or without enrolled fingerprints) return nil so
// the app stays usable; a cancelled or failed prompt returns an error.
func AuthenticateBiometric(reason string) error {
	cReason := C.CString(reason)
	defer C.free(unsafe.Pointer(cReason))
	switch int(C.qv_biometric_authenticate(cReason)) {
	case 0, 2:
		return nil
	default:
		return errors.New("wallet: Touch ID authentication failed")
	}
}
