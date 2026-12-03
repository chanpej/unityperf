package services

import (
	"context"
	"os"
	"strings"
	"testing"
)

func TestADBLogTailTargetsSelectedDevice(t *testing.T) {
	p := &PerfService{adbRun: func(ctx context.Context, args ...string) (string, error) {
		if strings.Join(args, " ") != "-s wifi:5555 logcat -d -t 500 -v threadtime *:V" {
			t.Fatal(args)
		}
		return "Android log", nil
	}}
	if _, err := p.ADBLogTail(""); err == nil {
		t.Fatal("accepted empty device")
	}
	if s, err := p.ADBLogTail("wifi:5555"); err != nil || s != "Android log" {
		t.Fatal(s, err)
	}
}
func TestADBLogTailOnPhone(t *testing.T) {
	serial := os.Getenv("UNITYPERF_TEST_ADB_LOG_SERIAL")
	if serial == "" {
		t.Skip("requires authorized phone")
	}
	p := NewPerfService()
	defer p.ServiceShutdown()
	s, err := p.ADBLogTail(serial)
	if err != nil || len(s) == 0 {
		t.Fatal(err)
	}
	t.Logf("returned %d logcat lines", strings.Count(s, "\n")+1)
}
