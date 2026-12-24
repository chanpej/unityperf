package unityprofiler

import (
	"net"

	"golang.org/x/sys/windows"
)

// receiveLocal 允许收到本机发出的组播。net.ListenMulticastUDP 会关闭回环，
// 而 Windows 的这个选项作用在接收端，不打开就发现不了本机运行的 Player。
func receiveLocal(conn *net.UDPConn) {
	raw, err := conn.SyscallConn()
	if err != nil {
		return
	}
	_ = raw.Control(func(fd uintptr) {
		_ = windows.SetsockoptInt(windows.Handle(fd), windows.IPPROTO_IP, windows.IP_MULTICAST_LOOP, 1)
	})
}
