//go:build darwin && !cgo

package ipc

import (
	"fmt"
	"net"
	"syscall"
	"unsafe"
)

const (
	solLocal       = 0
	localPeerCred  = 0x001
	localPeerPID   = 0x002
	xucredVersion  = 0
	xucredNgroups  = 16
)

type darwinXucred struct {
	Version uint32
	UID     uint32
	Ngroups int16
	_       [2]byte
	Groups  [xucredNgroups]uint32
}

// GetPeerCred extracts LOCAL_PEERCRED and LOCAL_PEERPID on darwin without cgo.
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
		var xu darwinXucred
		xuLen := uint32(unsafe.Sizeof(xu))
		_, _, errno := syscall.Syscall6(
			syscall.SYS_GETSOCKOPT,
			fd,
			uintptr(solLocal),
			uintptr(localPeerCred),
			uintptr(unsafe.Pointer(&xu)),
			uintptr(unsafe.Pointer(&xuLen)),
			0,
		)
		if errno != 0 {
			callErr = errno
			return
		}
		if xu.Version != xucredVersion {
			callErr = fmt.Errorf("unexpected xucred version %d", xu.Version)
			return
		}
		gid := uint32(0)
		if xu.Ngroups > 0 {
			gid = xu.Groups[0]
		}
		pid, _ := syscall.GetsockoptInt(int(fd), solLocal, localPeerPID)
		cred = PeerCred{
			UID:   xu.UID,
			GID:   gid,
			PID:   pid,
			Valid: true,
		}
	}); err != nil {
		return PeerCred{}, err
	}
	if callErr != nil {
		return PeerCred{}, fmt.Errorf("LOCAL_PEERCRED failed: %w", callErr)
	}
	return cred, nil
}
