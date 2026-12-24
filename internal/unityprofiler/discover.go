package unityprofiler

import (
	"context"
	"net"
	"strconv"
	"sync"
	"time"
)

// Discover 在 timeout 内监听 Unity Player 组播，返回去重后的 Development Player 列表。
// 与 Editor Attach to Player 下拉框的发现机制相同。
func Discover(ctx context.Context, timeout time.Duration) ([]PlayerInfo, error) {
	if timeout <= 0 {
		timeout = 2 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	group := net.ParseIP(MulticastGroup)
	var mu sync.Mutex
	seen := map[string]PlayerInfo{}
	var conns []*net.UDPConn
	defer func() {
		for _, c := range conns {
			c.Close()
		}
	}()

	for _, listen := range multicastListens() {
		addr := &net.UDPAddr{IP: group, Port: listen.port}
		c, err := net.ListenMulticastUDP("udp4", listen.iface, addr)
		if err != nil {
			continue
		}
		_ = c.SetReadBuffer(64 << 10)
		receiveLocal(c)
		conns = append(conns, c)
		go func(conn *net.UDPConn) {
			buf := make([]byte, 2048)
			for {
				_ = conn.SetReadDeadline(time.Now().Add(200 * time.Millisecond))
				n, from, err := conn.ReadFromUDP(buf)
				if ctx.Err() != nil {
					return
				}
				if err != nil || n == 0 {
					continue
				}
				info, err := ParseAnnouncement(string(buf[:n]))
				if err != nil {
					continue
				}
				// Player 可能有多个网卡，宣告里的 IP 不一定可达。用实际来源地址。
				info.IP = from.IP.String()
				key := net.JoinHostPort(info.IP, strconv.Itoa(info.Port))
				mu.Lock()
				seen[key] = info
				mu.Unlock()
			}
		}(c)
	}
	if len(conns) == 0 {
		return nil, nil
	}
	<-ctx.Done()
	mu.Lock()
	out := make([]PlayerInfo, 0, len(seen))
	for _, v := range seen {
		out = append(out, v)
	}
	mu.Unlock()
	return out, nil
}

type multicastListen struct {
	iface *net.Interface
	port  int
}

// multicastListens 在每个可用网卡上监听。系统默认网卡可能是 VPN 或虚拟网卡，收不到手机的宣告。
func multicastListens() []multicastListen {
	var ifaces []*net.Interface
	all, _ := net.Interfaces()
	for i := range all {
		if all[i].Flags&net.FlagUp != 0 && all[i].Flags&net.FlagMulticast != 0 {
			ifaces = append(ifaces, &all[i])
		}
	}
	if len(ifaces) == 0 {
		ifaces = []*net.Interface{nil}
	}
	var out []multicastListen
	for _, iface := range ifaces {
		for _, port := range MulticastPorts {
			out = append(out, multicastListen{iface, port})
		}
	}
	return out
}
