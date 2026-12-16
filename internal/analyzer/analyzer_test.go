package analyzer

import (
	"math"
	"strings"
	"testing"

	"unityperf/internal/profileframe"
	"unityperf/internal/protocol"
)

// steadyFrames 生成 n 帧平稳的 60fps 数据。
func steadyFrames(n int) []protocol.FrameData {
	frames := make([]protocol.FrameData, n)
	for i := range frames {
		frames[i] = protocol.FrameData{
			FrameIndex:  uint64(i),
			TimestampMs: int64(i) * 16,
			FPS:         60,
			CPUTimeMs:   16,
			DrawCalls:   200,
			GCAllocKB:   4,
			UsedMemMB:   512,
		}
	}
	return frames
}

func hasRule(issues []Issue, rule string) bool {
	for _, is := range issues {
		if is.Rule == rule {
			return true
		}
	}
	return false
}

func TestAnalyzeEmpty(t *testing.T) {
	r := Analyze(nil)
	if r.FrameCount != 0 || len(r.Issues) != 0 {
		t.Fatalf("empty analyze = %+v", r)
	}
	if r.Summary == "" {
		t.Fatal("summary should not be empty")
	}
}

func TestAnalyzeCleanRun(t *testing.T) {
	r := Analyze(steadyFrames(120))
	if len(r.Issues) != 0 {
		t.Fatalf("expected no issues, got %+v", r.Issues)
	}
	if !strings.Contains(r.Summary, "未发现") {
		t.Fatalf("summary = %q", r.Summary)
	}
}

func TestDetectFrameSpike(t *testing.T) {
	frames := steadyFrames(100)
	frames[50].CPUTimeMs = 120 // 明显尖峰
	r := Analyze(frames)
	if !hasRule(r.Issues, "frame_spike") {
		t.Fatalf("expected frame_spike, got %+v", r.Issues)
	}
	for _, is := range r.Issues {
		if is.Rule == "frame_spike" && is.FrameIndex != 50 {
			t.Fatalf("spike frame = %d, want 50", is.FrameIndex)
		}
	}
}

func TestFrameSpikeCapped(t *testing.T) {
	frames := steadyFrames(200)
	for i := range frames {
		if i%2 == 0 {
			frames[i].CPUTimeMs = 200
		}
	}
	r := Analyze(frames)
	count := 0
	for _, is := range r.Issues {
		if is.Rule == "frame_spike" {
			count++
		}
	}
	if count > maxReportedSpikes {
		t.Fatalf("spike issues = %d, want <= %d", count, maxReportedSpikes)
	}
}

func TestDetectGCSpike(t *testing.T) {
	frames := steadyFrames(60)
	frames[10].GCAllocKB = 1024
	r := Analyze(frames)
	if !hasRule(r.Issues, "gc_spike") {
		t.Fatalf("expected gc_spike, got %+v", r.Issues)
	}
}

func TestDetectLowFPS(t *testing.T) {
	frames := steadyFrames(60)
	for i := range frames {
		frames[i].FPS = 20
		frames[i].CPUTimeMs = 50
	}
	r := Analyze(frames)
	if !hasRule(r.Issues, "low_fps") {
		t.Fatalf("expected low_fps, got %+v", r.Issues)
	}
}

func TestDetectHighDrawCalls(t *testing.T) {
	frames := steadyFrames(60)
	frames[30].DrawCalls = 1500
	r := Analyze(frames)
	found := false
	for _, is := range r.Issues {
		if is.Rule == "high_drawcalls" {
			found = true
			if is.Severity != SeverityCritical {
				t.Fatalf("severity = %s, want critical", is.Severity)
			}
		}
	}
	if !found {
		t.Fatalf("expected high_drawcalls, got %+v", r.Issues)
	}
}

func TestDetectMemoryGrowth(t *testing.T) {
	frames := steadyFrames(120)
	// 短窗口可提示实际增量，但不能据此外推每分钟速率。
	for i := range frames {
		frames[i].UsedMemMB = 512 + float32(i)/3
	}
	r := Analyze(frames)
	if len(r.Issues) != 1 || r.Issues[0].Rule != "memory_growth" ||
		r.Issues[0].Severity != SeverityInfo || strings.Contains(r.Issues[0].Detail, "分钟") {
		t.Fatalf("expected short-window observation, got %+v", r.Issues)
	}
}

func TestMemoryGrowthUsesPlayerInterval(t *testing.T) {
	frames := make([]profileframe.Frame, 121)
	for i, f := range steadyFrames(len(frames)) {
		f.UsedMemMB += float32(i)
		f.TimestampMs = int64(i / 24) // 5 ms to decode 120 s of data
		start := int64(1<<57) + int64(i)*1e9
		frames[i] = profileframe.Frame{Summary: f, PlayerStartNS: start, PlayerEndNS: start + 1e9}
	}
	r := AnalyzeFrames(frames)
	if len(r.Issues) != 1 || r.Issues[0].Severity != SeverityWarning ||
		!strings.Contains(r.Issues[0].Detail, "60.0 MB/分钟") {
		t.Fatalf("wrong rate for 120 MB in 120 seconds: %+v", r.Issues)
	}
	frames[120].Summary.UsedMemMB = 572
	if hasRule(AnalyzeFrames(frames).Issues, "memory_growth") {
		t.Fatal("rate at threshold must not warn")
	}
}

func TestMemoryGrowthLegacyMixedFPS(t *testing.T) {
	frames := steadyFrames(91)
	for i := range frames {
		frames[i].TimestampMs = 3000
		frames[i].UsedMemMB += float32(i)
		if i < 30 {
			frames[i].FPS = 30
		}
	}
	got := detectMemoryGrowth(frames)
	if len(got) != 1 || !strings.Contains(got[0].Detail, "2.0 秒内") {
		t.Fatalf("expected one second at 30 FPS plus one at 60 FPS, got %+v", got)
	}
}

func TestMemoryGrowthSeparatesRecordings(t *testing.T) {
	for _, reason := range []string{"frame gap", "restart", "clock reset", "new epoch"} {
		t.Run(reason, func(t *testing.T) {
			frames := make([]profileframe.Frame, 180)
			for i, f := range steadyFrames(len(frames)) {
				start := int64(i) * 16e6
				epoch := 1
				if i >= 90 {
					f.UsedMemMB += 240
					switch reason {
					case "frame gap":
						f.FrameIndex += 15
					case "restart":
						f.FrameIndex -= 90
					case "clock reset":
						start -= 90 * 16e6
					case "new epoch":
						epoch++
					}
				}
				frames[i] = profileframe.Frame{Summary: f, PlayerStartNS: start, PlayerEndNS: start + 16e6, ClockEpoch: epoch}
			}
			if got := AnalyzeFrames(frames); hasRule(got.Issues, "memory_growth") {
				t.Fatalf("compared across %s: %+v", reason, got.Issues)
			}
		})
	}
}

func TestMemoryGrowthRejectsUnreliableSamples(t *testing.T) {
	for _, tc := range []struct {
		name  string
		setup func([]protocol.FrameData)
	}{
		{"missing memory", func(fs []protocol.FrameData) { fs[0].UsedMemMB = 0 }},
		{"sparse samples", func(fs []protocol.FrameData) {
			for i := 1; i < len(fs)-1; i++ {
				fs[i].UsedMemMB = 0
			}
			fs[len(fs)-1].UsedMemMB += 100
		}},
		{"missing mask", func(fs []protocol.FrameData) {
			fs[0].MemoryCounterMask = protocol.MemoryCounterGCUsed
			fs[0].UsedMemMB = 1
		}},
		{"invalid memory", func(fs []protocol.FrameData) { fs[len(fs)-1].UsedMemMB = float32(math.NaN()) }},
		{"subsecond", func(fs []protocol.FrameData) {
			for i := range fs {
				fs[i].FPS = 144
			}
			fs[len(fs)-1].UsedMemMB += 40
		}},
		{"missing duration", func(fs []protocol.FrameData) { fs[5].FPS = 0; fs[len(fs)-1].UsedMemMB += 40 }},
		{"small fluctuation", func(fs []protocol.FrameData) { fs[len(fs)-1].UsedMemMB += 2 }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fs := steadyFrames(120)
			tc.setup(fs)
			if got := detectMemoryGrowth(fs); got != nil {
				t.Fatalf("unexpected issue %+v", got)
			}
		})
	}
}

func TestMemoryGrowthNeedsEnoughFrames(t *testing.T) {
	frames := steadyFrames(10)
	for i := range frames {
		frames[i].UsedMemMB = 512 + float32(i*100)
	}
	if issues := detectMemoryGrowth(frames); issues != nil {
		t.Fatalf("should skip short sessions, got %+v", issues)
	}
}

func TestMedian(t *testing.T) {
	if m := median(nil); m != 0 {
		t.Fatalf("median(nil) = %v", m)
	}
	if m := median([]float64{3, 1, 2}); m != 2 {
		t.Fatalf("median odd = %v", m)
	}
	if m := median([]float64{4, 1, 3, 2}); m != 2.5 {
		t.Fatalf("median even = %v", m)
	}
}

func TestSummaryCountsSeverities(t *testing.T) {
	frames := steadyFrames(60)
	frames[10].GCAllocKB = 1024
	frames[20].DrawCalls = 1500
	r := Analyze(frames)
	if !strings.Contains(r.Summary, "发现") {
		t.Fatalf("summary = %q", r.Summary)
	}
}
