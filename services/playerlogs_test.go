package services

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"testing"
	"time"

	"unityperf/internal/profileframe"
	"unityperf/internal/protocol"
	"unityperf/internal/upac"
)

func TestLogCaptureLifetimeAndFrameAnchor(t *testing.T) {
	p := newTestService()
	defer p.ServiceShutdown()
	p.transport = "tcp"
	p.onFrame(profileframe.Frame{Summary: protocol.FrameData{FrameIndex: 9007199254740993}, ClockEpoch: 2})
	p.appendLogLocked("Warning", "previous", 1234, true)
	p.onPlayerLog("Exception", "加载场景\nGame.Start()")
	p.SetRecording(false)
	p.onPlayerLog("Log", "paused")
	p.SetRecording(true)
	p.onPlayerLog("Log", "resumed")
	if len(p.PlayerLogs(0)) != 4 || p.Status().LogCount != 3 {
		t.Fatal("pause must stop archive, not live display")
	}
	path := filepath.Join(t.TempDir(), "logs.upac")
	if err := p.ExportCapture(path); err != nil {
		t.Fatal(err)
	}
	p.Clear()
	if len(p.PlayerLogs(0)) != 0 || p.AvailableExportData().Logs {
		t.Fatal("live clear left stale logs")
	}
	p.onPlayerLog("Log", "other")
	if _, err := p.ImportCapture(path); err != nil {
		t.Fatal(err)
	}
	p.onPlayerLog("Error", "live during replay")
	p.ClearPlayerLogs(99)
	rows := p.PlayerLogs(0)
	if len(rows) != 3 || rows[0].LastFrameIndex != "" || !rows[0].History || rows[0].DeviceAt != 1234 || rows[1].ClockEpoch != 2 || rows[1].LastFrameIndex != "9007199254740993" || rows[1].Text != "加载场景\nGame.Start()" || rows[2].Text != "resumed" || rows[2].LastFrameIndex != "" {
		t.Fatal(rows)
	}
	again := filepath.Join(t.TempDir(), "again.upac")
	if err := p.ExportCaptureSelected(again, ExportSelection{Logs: true}); err != nil {
		t.Fatal(err)
	}
	if n, err := p.ImportCapture(again); err != nil || n != 0 || !reflect.DeepEqual(rows, p.PlayerLogs(0)) {
		t.Fatal(n, err)
	}
	p.ReturnToLive()
	if len(p.PlayerLogs(0)) != 0 {
		t.Fatal("stale logs after replay")
	}
}

func TestArchivedLogLimitAndClearCursor(t *testing.T) {
	p := newTestService()
	defer p.ServiceShutdown()
	p.transport = "adb"
	for i := range upac.MaxUnityLogs + 2 {
		p.onPlayerLog("Log", strconv.Itoa(i))
	}
	if got := p.Status(); got.LogCount != upac.MaxUnityLogs || got.LogsDropped != 2 {
		t.Fatal(got)
	}
	p.ClearPlayerLogs(upac.MaxUnityLogs + 1)
	if rows := p.PlayerLogs(0); len(rows) != 1 || rows[0].ID != upac.MaxUnityLogs+2 || p.Status().LogCount != 1 {
		t.Fatal(rows)
	}
	p.ClearPlayerLogs(upac.MaxUnityLogs + 2)
	if p.AvailableExportData().Logs || p.playerLogs.bytes != 0 {
		t.Fatal("log track not cleared")
	}
}

func TestDefaultAutoconnectPortBusyAndUSBRetry(t *testing.T) {
	socket, err := net.Listen("tcp4", ":0")
	if err != nil {
		t.Fatal(err)
	}
	defer socket.Close()
	port := socket.Addr().(*net.TCPAddr).Port
	service := newTestService()
	t.Cleanup(func() { _ = service.ServiceShutdown() })
	service.startDefaultAutoconnect(port)
	if status := service.Status(); status.LastError == "" || status.Reconnecting {
		t.Fatalf("occupied port should be reported without entering wait state: %+v", status)
	}
	_ = socket.Close()
	service.startDefaultAutoconnect(port)
	if status := service.Status(); !status.Reconnecting || status.LastError != "" {
		t.Fatalf("startup should listen and clear the previous error: %+v", status)
	}
	called := false
	service.adbRun = func(context.Context, ...string) (string, error) {
		called = true
		return "List of devices attached\n", nil
	}
	if _, err := service.ConnectUSB("", "com.company.game"); err == nil || !called {
		t.Fatalf("USB should attempt to connect while waiting for a Mini Game: %v", err)
	}
	if status := service.Status(); !status.Reconnecting || status.Transport != autoConnectTransport {
		t.Fatalf("failed USB attempt should restore autoconnect: %+v", status)
	}
	service.Disconnect()
	socketAfterDisconnect, err := net.Listen("tcp4", ":"+strconv.Itoa(port))
	if err != nil {
		t.Fatalf("listener remains open after disconnect: %v", err)
	}
	_ = socketAfterDisconnect.Close()
}

func TestPlayerLogsRetainLatestEntriesAndUseCursor(t *testing.T) {
	service := newTestService()
	t.Cleanup(func() { _ = service.ServiceShutdown() })
	service.mu.Lock()
	service.transport = "adb"
	service.mu.Unlock()
	for index := range playerLogCapacity + 2 {
		service.onPlayerLog("Log", strconv.Itoa(index))
	}
	logs := service.PlayerLogs(0)
	if len(logs) != playerLogCapacity || logs[0].ID != 3 || logs[0].Text != "2" {
		t.Fatalf("unexpected log retention: count=%d", len(logs))
	}
	latest := logs[len(logs)-1].ID
	if batch := service.PlayerLogs(latest - 1); len(batch) != 1 || batch[0].ID != latest {
		t.Fatalf("unexpected incremental result: %+v", batch)
	}
}

func TestDirectPlayerLogs(t *testing.T) {
	svc := newTestService()
	defer svc.ServiceShutdown()
	svc.transport = "tcp"
	svc.onPlayerLog("Warning", "Player log")
	logs := svc.PlayerLogs(0)
	if len(logs) != 1 || logs[0].Text != "Player log" {
		t.Fatal(logs)
	}
}

func TestDirectAndroidDeviceLogs(t *testing.T) {
	host := os.Getenv("UNITYPERF_TEST_LOG_PHONE_IP")
	if host == "" {
		t.Skip("requires authorized Android Player")
	}
	svc := newTestService()
	defer svc.ServiceShutdown()
	svc.mu.Lock()
	svc.transport = "tcp"
	svc.startAndroidLogsLocked(svc.adbRun, "", "", host, true)
	svc.mu.Unlock()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if logs := svc.PlayerLogs(0); len(logs) > 0 {
			t.Logf("received %d log entries", len(logs))
			return
		}
		time.Sleep(150 * time.Millisecond)
	}
	t.Fatal("no Unity log from matching Android device")
}
