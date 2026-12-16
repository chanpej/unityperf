package services

import (
	"math"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"unityperf/internal/iosenergy"
	"unityperf/internal/profileframe"
	"unityperf/internal/protocol"
	"unityperf/internal/screenshots"
	"unityperf/internal/upac"
)

func TestOpenExampleReplay(t *testing.T) {
	svc := newTestService()
	defer svc.ServiceShutdown()
	count, err := svc.OpenExample()
	if err != nil || count != 240 {
		t.Fatalf("OpenExample() = %d, %v", count, err)
	}
	st := svc.Status()
	if st.Connected || st.SourceFile != exampleName || !st.HasRaw || st.Device.UnityVersion != "2022.3.47f1" {
		t.Fatalf("example status = %+v", st)
	}
	peak := 0
	for i, f := range svc.Frames(0, count) {
		if f.FrameIndex != uint64(i+1) || f.GPUTimeMs <= 0 || f.DrawCalls == 0 || f.UsedMemMB <= 0 || f.CPUScriptsMs <= 0 {
			t.Fatalf("invalid example frame at %d: %+v", i, f)
		}
		nodes := svc.FrameHierarchy(i)
		if len(nodes) == 0 || len(nodes[0].Children) == 0 || math.Abs(float64(nodes[0].TotalMs-f.CPUTimeMs)) > .001 {
			t.Fatalf("frame %d: CPU %.3f ms, hierarchy %+v", i, f.CPUTimeMs, nodes)
		}
		if f.CPUTimeMs > svc.FrameAt(peak).CPUTimeMs {
			peak = i
		}
	}
	spike := svc.FrameAt(peak)
	context := svc.FrameTimelineContext(peak, spike.FrameIndex)
	if spike.CPUTimeMs < 30 || len(context) != 7 || !context[3].Selected || len(context[3].Threads) == 0 || len(context[3].Threads[0].Samples) == 0 {
		t.Fatalf("missing spike timeline for frame %d (%.3f ms), context size %d", spike.FrameIndex, spike.CPUTimeMs, len(context))
	}

	path := filepath.Join(t.TempDir(), "example.upac")
	report := svc.Analyze()
	var growth string
	for _, issue := range report.Issues {
		if issue.Rule == "memory_growth" {
			growth = issue.Detail
			if issue.Severity != "info" || strings.Contains(growth, "分钟") || strings.Contains(growth, "泄漏") {
				t.Fatalf("short recording triggered a leak warning: %+v", issue)
			}
		}
	}
	if !strings.Contains(growth, "4.1 秒内") || !strings.Contains(growth, "42.3 MB") {
		t.Fatalf("example should report observed memory change: %q", growth)
	}
	t.Log(growth)
	if err := svc.ExportCapture(path); err != nil {
		t.Fatal(err)
	}
	tree := svc.FrameHierarchy(peak)
	svc.Clear()
	n, err := svc.ImportCapture(path)
	if err != nil || n != count || !svc.Status().HasRaw {
		t.Fatalf("reopening example returned %d frames, %v", n, err)
	}
	if !reflect.DeepEqual(tree, svc.FrameHierarchy(peak)) || !reflect.DeepEqual(context, svc.FrameTimelineContext(peak, spike.FrameIndex)) {
		t.Fatal("replay did not preserve hierarchy and timeline")
	}
	if got := svc.Analyze(); !reflect.DeepEqual(got, report) {
		t.Fatalf("replaying changed the report: %+v vs %+v", got, report)
	}
}

func TestOpenExampleProtectsSession(t *testing.T) {
	for _, tc := range []struct {
		name  string
		setup func(*PerfService)
	}{
		{"reconnecting", func(s *PerfService) { s.wantLive = true; s.reconnecting = true }},
		{"frames", func(s *PerfService) {
			s.session.AppendFrame(profileframe.New(protocol.FrameData{FrameIndex: 777}, nil))
		}},
		{"raw", func(s *PerfService) { s.session.SetRaw([][]byte{{1, 2}}) }},
		{"archive", func(s *PerfService) { s.sourceFile = "existing.upac" }},
		{"memory", func(s *PerfService) { s.memoryEntries = []upac.MemoryEntry{{Source: "snap"}} }},
		{"screenshots", func(s *PerfService) { s.screen.track.Shots = []screenshots.Shot{{TimeNS: 1}} }},
		{"energy", func(s *PerfService) { s.energy.track.Samples = []iosenergy.Sample{{TimeNS: 1}} }},
		{"energy capture", func(s *PerfService) { s.energy.enabled = true }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc := newTestService()
			defer svc.ServiceShutdown()
			tc.setup(svc)
			status, tracks, raw := svc.Status(), svc.AvailableExportData(), svc.session.Raw()
			if n, err := svc.OpenExample(); err == nil || n != 0 {
				t.Fatalf("OpenExample() = %d, %v, want refusal", n, err)
			}
			if svc.Status() != status || svc.AvailableExportData() != tracks || !reflect.DeepEqual(svc.session.Raw(), raw) {
				t.Fatal("opening example changed existing capture")
			}
		})
	}
}
