package services

import (
	"context"
	"testing"
	"unityperf/internal/ioslogs"
)

func TestIOSLogsRing(t *testing.T) {
	p := &PerfService{}
	s := &p.iosLogs
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s.state, s.cancel, s.generation, s.ring = "live", cancel, 3, make([]ioslogs.Entry, iosLogLimit)
	for i := 0; i < iosLogLimit+9; i++ {
		s.append(ioslogs.Entry{PID: i})
	}
	p.StopIOSLogs(2)
	if p.ClearIOSLogs(2) != 0 || ctx.Err() != nil || p.IOSLogsAfter(2, 0).State != "stopped" {
		t.Fatal("stale session affected the new device")
	}
	first := p.IOSLogsAfter(3, 0)
	if first.Dropped != 9 || len(first.Rows) != 1000 || first.Rows[0].ID != 10 || first.Rows[999].PID != 1008 {
		t.Fatal("wrong ring window")
	}
	s.state, s.problem = "error", "disconnected"
	if got := p.IOSLogsAfter(3, 1009); got.State != "live" || got.Error != "" {
		t.Fatal("discarded final batches")
	}
	if got := p.IOSLogsAfter(3, 5008); len(got.Rows) != 1 || got.Error == "" {
		t.Fatal(got)
	}
	end := p.ClearIOSLogs(3)
	s.append(ioslogs.Entry{Message: "new"})
	if got := p.IOSLogsAfter(3, 0); len(got.Rows) != 1 || got.Rows[0].ID != end+1 {
		t.Fatal("cleared lines still visible")
	}
	p.StopIOSLogs(3)
	if ctx.Err() == nil || s.ring != nil {
		t.Fatal("session not released")
	}
}
