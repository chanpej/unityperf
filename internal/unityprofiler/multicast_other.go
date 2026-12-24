//go:build !windows

package unityprofiler

import "net"

func receiveLocal(*net.UDPConn) {}
