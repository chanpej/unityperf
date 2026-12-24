package services

import (
	"context"
	"errors"
	"net"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"unityperf/internal/unityprofiler"
)

// silentPlayer accepts connections but never answers, like a Player that is
// already serving another Profiler.
func silentPlayer(t *testing.T) (port int, accepted chan struct{}) {
	t.Helper()
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	accepted = make(chan struct{}, 8)
	t.Cleanup(func() { listener.Close() })
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			t.Cleanup(func() { conn.Close() })
			accepted <- struct{}{}
		}
	}()
	return listener.Addr().(*net.TCPAddr).Port, accepted
}

func within(t *testing.T, limit time.Duration, what string, run func()) {
	t.Helper()
	done := make(chan struct{})
	go func() { defer close(done); run() }()
	select {
	case <-done:
	case <-time.After(limit):
		t.Fatalf("%s did not finish within %v", what, limit)
	}
}

func TestDisconnectCancelsPendingConnect(t *testing.T) {
	port, accepted := silentPlayer(t)
	p := newTestService()
	result := make(chan error, 1)
	go func() { _, err := p.Connect("127.0.0.1", port); result <- err }()
	<-accepted
	if !p.Status().Connecting {
		t.Fatal("connecting state is not reported")
	}
	within(t, 2*time.Second, "disconnect", p.Disconnect)
	if err := <-result; !errors.Is(err, unityprofiler.ErrConnectCanceled) {
		t.Fatal(err)
	}
	if st := p.Status(); st.Connecting || st.Connected || st.Reconnecting || st.Transport != "" || st.LastError != "" {
		t.Fatalf("%+v", st)
	}

	player := unityprofiler.NewPlayer()
	port, err := player.Start()
	if err != nil {
		t.Fatal(err)
	}
	defer player.Stop()
	defer p.Disconnect()
	if _, err := p.Connect("127.0.0.1", port); err != nil {
		t.Fatal("cannot connect after cancelling:", err)
	}
}

func TestDisconnectCancelsHangingADB(t *testing.T) {
	p := newTestService()
	started := make(chan struct{}, 8)
	p.adbRun = func(ctx context.Context, args ...string) (string, error) {
		started <- struct{}{}
		<-ctx.Done()
		return "", ctx.Err()
	}
	result := make(chan error, 1)
	go func() { _, err := p.ConnectUSB("", "com.example.game"); result <- err }()
	<-started
	within(t, 2*time.Second, "disconnect", p.Disconnect)
	if err := <-result; !errors.Is(err, unityprofiler.ErrConnectCanceled) {
		t.Fatal(err)
	}
}

// The old reconnect attempt must neither delay a disconnect nor touch the
// connection that is opened afterwards.
func TestDisconnectWaitsForReconnectToStop(t *testing.T) {
	player := unityprofiler.NewPlayer()
	port, err := player.Start()
	if err != nil {
		t.Fatal(err)
	}
	p := newTestService()
	if _, err := p.Connect("127.0.0.1", port); err != nil {
		t.Fatal(err)
	}
	silent, accepted := silentPlayer(t)
	p.mu.Lock()
	p.livePort = silent
	p.mu.Unlock()
	player.Stop()
	select {
	case <-accepted:
	case <-time.After(3 * time.Second):
		t.Fatalf("no reconnect attempt: %+v", p.Status())
	}
	within(t, 2*time.Second, "disconnect", p.Disconnect)
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	if err := p.startAutoconnect(listener); err != nil {
		t.Fatal(err)
	}
	defer p.Disconnect()
	time.Sleep(200 * time.Millisecond)
	if st := p.Status(); !st.Reconnecting || st.Transport != autoConnectTransport {
		t.Fatalf("old reconnect changed the new session: %+v", st)
	}
}

func TestDisconnectWirelessADB(t *testing.T) {
	const wireless, stale = "10.1.2.3:36901", "10.1.2.9:5555"
	p := newTestService()
	defer p.ServiceShutdown()
	var mu sync.Mutex
	links := []string{"USB1 device model:Test", wireless + " device model:Test", stale + " offline"}
	p.adbRun = func(_ context.Context, args ...string) (string, error) {
		mu.Lock()
		defer mu.Unlock()
		switch args[0] {
		case "devices":
			return "* daemon started successfully\nList of devices attached\n" + strings.Join(links, "\n"), nil
		case "disconnect":
			before := len(links)
			links = slices.DeleteFunc(links, func(line string) bool { return strings.HasPrefix(line, args[1]+" ") })
			if len(links) == before {
				return "error: no such device '" + args[1] + "'", errors.New("exit status 1")
			}
			return "disconnected " + args[1], nil
		}
		return "Brand\nTest\n10\n29\narm64\n\n3: wlan0 inet 10.1.2.3/24 scope global\nhardware-id=ABC", nil
	}
	want := []WirelessLink{{wireless, true, "USB1"}, {stale, false, ""}}
	if inv := p.ConnectedPhones(); len(inv.Devices) != 1 || !slices.Equal(inv.Wireless, want) {
		t.Fatalf("%+v", inv)
	}
	if err := p.DisconnectWirelessADB("USB1"); err == nil {
		t.Fatal("a USB connection was accepted")
	}

	stopped := false
	p.mu.Lock()
	p.screen.cancel, p.screen.serial = func() { stopped = true }, wireless
	p.energy.enabled, p.energy.target = true, "android:"+stale
	p.mu.Unlock()
	if err := p.DisconnectWirelessADB(wireless); err != nil {
		t.Fatal(err)
	}
	if !stopped || !p.energy.enabled {
		t.Fatal("only the capture on this phone should stop")
	}
	for range 2 { // The second call finds the link gone already.
		if err := p.DisconnectWirelessADB(stale); err != nil {
			t.Fatal(err)
		}
	}
	if p.energy.enabled {
		t.Fatal("power capture still uses the closed link")
	}
	if inv := p.ConnectedPhones(); len(inv.Devices) != 1 || len(inv.Wireless) != 0 {
		t.Fatalf("%+v", inv)
	}
}
