//go:build linux

package ipc

import (
	"fmt"
	"net"
	"syscall"
)

// GetPeerCred extracts SO_PEERCRED on Linux (for Linux CI unit tests).
func GetPeerCred(conn net.Conn) (PeerCred, error) {
	uc, ok := conn.(*net.UnixConn)
	if !ok {
		return PeerCred{}, fmt.Errorf("not a unix socket connection")
	}
	raw, err := uc.SyscallConn()
	if err != nil {
		return PeerCred{}, fmt.Errorf("syscall conn: %w", err)
	}

	var (
		cred    PeerCred
		callErr error
	)
	if err := raw.Control(func(fd uintptr) {
		ucred, err := syscall.GetsockoptUcred(int(fd), syscall.SOL_SOCKET, syscall.SO_PEERCRED)
		if err != nil {
			callErr = err
			return
		}
		cred = PeerCred{
			UID:   ucred.Uid,
			GID:   ucred.Gid,
			PID:   int(ucred.Pid),
			Valid: true,
		}
	}); err != nil {
		return PeerCred{}, err
	}
	if callErr != nil {
		return PeerCred{}, fmt.Errorf("SO_PEERCRED failed: %w", callErr)
	}
	return cred, nil
}
