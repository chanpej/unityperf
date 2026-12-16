package ioslogs

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"strings"
	"testing"
	"time"
)

func TestDeviceReportBoundary(t *testing.T) {
	for _, name := range []string{"Game.ips", "WeChat-2026.ips.synced", "Retired/测试.crash", "JetsamEvent.IPS", "panic-full.panic"} {
		if !ValidName(name) {
			t.Fatal(name)
		}
	}
	for _, name := range []string{"../Game.ips", "Retired/../Game.ips", "a/b.ips", "/abs.log", "Retired/x\\y.ips", "a.ips.exe", "x.log:other.log", "a\r.ips", "other.synced", ""} {
		if ValidName(name) {
			t.Fatal(name)
		}
	}
	if _, err := Read(context.Background(), "other", "a.ips", true, io.Discard); err == nil {
		t.Fatal("missing device key")
	}
}

func TestIOSReportBytes(t *testing.T) {
	data := []byte("a\n\x00\xff测试\r\n")
	var dst bytes.Buffer
	header := fmt.Sprintf("{\"count\":%d,\"size\":%d}\r\n", len(data), len(data))
	size, err := readReport(io.MultiReader(strings.NewReader(header), bytes.NewReader(data)), &dst, false)
	if err != nil || int(size) != len(data) || !bytes.Equal(data, dst.Bytes()) {
		t.Fatal(size, err)
	}
	for _, bad := range []string{header + "x", header + string(data) + "more", "invalid\n", "{\"size\":4,\"count\":3}\nabc", "{\"error\":\"请解锁\"}\n", "{\"size\":134217729,\"count\":134217729}\n"} {
		if _, err := readReport(strings.NewReader(bad), io.Discard, false); err == nil {
			t.Fatal("invalid input accepted")
		}
	}
	long := fmt.Sprintf("{\"count\":%d,\"size\":%d}\n", PreviewBytes, PreviewBytes+100) + strings.Repeat("y", PreviewBytes)
	if size, err := readReport(strings.NewReader(long), io.Discard, true); err != nil || size != PreviewBytes+100 {
		t.Fatal(err)
	}
}

func TestLiveIOSLogs(t *testing.T) {
	if os.Getenv("UNITYPERF_TEST_IOS_LOGS") != "1" {
		t.Skip("requires one paired iPhone")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 35*time.Second)
	defer cancel()
	ready, rows := false, 0
	err := Stream(ctx, func() { ready = true }, func(e Entry) {
		if e.Time != "" && e.Level != "" {
			rows++
		}
		if rows >= 50 {
			cancel()
		}
	})
	if !ready || rows == 0 {
		t.Fatal(ready, rows, err)
	}
	t.Log("syslog entries", rows)
	listCtx, stop := context.WithTimeout(context.Background(), 40*time.Second)
	defer stop()
	reports, err := List(listCtx)
	if err != nil {
		t.Fatal(err)
	}
	t.Log("diagnostic reports", len(reports.Names))
	if len(reports.Names) > 0 {
		var dst bytes.Buffer
		size, err := Read(listCtx, reports.Device, reports.Names[0], true, &dst)
		if err != nil || dst.Len() == 0 {
			t.Fatal(err)
		}
		if size <= MaxCopyBytes {
			var copy bytes.Buffer
			n, err := Read(listCtx, reports.Device, reports.Names[0], false, &copy)
			if err != nil || n != size || !bytes.HasPrefix(copy.Bytes(), dst.Bytes()) {
				t.Fatal("incomplete transfer", err)
			}
			t.Log("verified original byte count", n)
		}
	}
}
