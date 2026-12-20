//go:build !darwin && !linux

package ipc

import (
	"fmt"
	"net"
)

func GetPeerCred(_ net.Conn) (PeerCred, error) {
	return PeerCred{}, fmt.Errorf("peer credentials unsupported on this platform")
}
