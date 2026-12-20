package ipc

import "fmt"

const (
	invalidUIDAllOnes uint32 = 0xffffffff // -1
	macNobodyUID      uint32 = 0xfffffffe // -2 (nobody on macOS)
	unixNobodyUID     uint32 = 65534      // nobody on Linux/Unix
)

// ValidatePeerCred enforces spec section 2.3: accept only valid local users
// (UID 0 or regular local login users; reject anonymous/invalid credentials).
func ValidatePeerCred(cred PeerCred) error {
	if !cred.Valid {
		return fmt.Errorf("missing or invalid peer credentials")
	}
	if cred.UID == invalidUIDAllOnes || cred.UID == macNobodyUID || cred.UID == unixNobodyUID {
		return fmt.Errorf("rejected anonymous/nobody peer uid %d", cred.UID)
	}
	return nil
}
