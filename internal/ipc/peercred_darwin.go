//go:build darwin && cgo

package ipc

/*
#include <sys/types.h>
#include <sys/socket.h>
#include <sys/un.h>
#include <sys/ucred.h>
#include <errno.h>

static int get_peer_cred(int fd, unsigned int *uid, unsigned int *gid, int *pid) {
	struct xucred cred;
	socklen_t len = sizeof(cred);
	if (getsockopt(fd, SOL_LOCAL, LOCAL_PEERCRED, &cred, &len) != 0) {
		return errno;
	}
	if (cred.cr_version != XUCRED_VERSION) {
		return EINVAL;
	}
	*uid = (unsigned int)cred.cr_uid;
	if (cred.cr_ngroups > 0) {
		*gid = (unsigned int)cred.cr_groups[0];
	} else {
		*gid = 0;
	}

	pid_t peer_pid = 0;
	socklen_t pid_len = sizeof(peer_pid);
	if (getsockopt(fd, SOL_LOCAL, LOCAL_PEERPID, &peer_pid, &pid_len) == 0) {
		*pid = (int)peer_pid;
	} else {
		*pid = 0;
	}
	return 0;
}
*/
import "C"

import (
	"fmt"
	"net"
	"syscall"
)

// GetPeerCred extracts peer UID/GID via LOCAL_PEERCRED and PID via LOCAL_PEERPID on macOS.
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
		var uid, gid C.uint
		var pid C.int
		rc := C.get_peer_cred(C.int(fd), &uid, &gid, &pid)
		if rc != 0 {
			callErr = syscall.Errno(rc)
			return
		}
		cred = PeerCred{
			UID:   uint32(uid),
			GID:   uint32(gid),
			PID:   int(pid),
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
