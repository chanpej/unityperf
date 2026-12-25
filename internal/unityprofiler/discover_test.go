package unityprofiler

import (
	"net"
	"testing"
	"time"
)

func TestDiscoverFindsAnnouncedPlayer(t *testing.T) {
	probe, err := net.Dial("udp4", MulticastGroup+":54997")
	if err != nil {
		t.Skip("no multicast route:", err)
	}
	local := probe.LocalAddr().(*net.UDPAddr).IP.String()
	probe.Close()
	player := NewPlayer()
	player.Announce = true
	port, err := player.Start()
	if err != nil {
		t.Fatal(err)
	}
	defer player.Stop()
	// Multicast may be dropped on a busy machine. The app searches repeatedly too.
	for range 5 {
		found, err := Discover(t.Context(), time.Second)
		if err != nil {
			t.Fatal(err)
		}
		for _, info := range found {
			if info.Port == port {
				if info.IP != local || !info.SupportsProfile() {
					t.Fatalf("%+v, want the sender address %s", info, local)
				}
				return
			}
		}
	}
	t.Fatalf("player on port %d was not found", port)
}
