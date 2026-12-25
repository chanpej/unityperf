package services

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"unityperf/internal/iosenergy"
	"unityperf/internal/screenshots"
	"unityperf/internal/upac"
)

func TestUPACSplitAndCombine(t *testing.T) {
	p := newTestService()
	defer p.ServiceShutdown()
	if _, err := p.OpenExample(); err != nil {
		t.Fatal(err)
	}
	p.memoryEntries = []upac.MemoryEntry{
		{Source: "snap", Data: []byte("snap"), Thumbnail: []byte("preview")},
		{Source: "pss"},
	}
	watts := 2.5
	for i, sec := range []int64{0, 30, 45, 95} {
		p.energy.track.Samples = append(p.energy.track.Samples, iosenergy.Sample{TimeNS: sec * int64(time.Second), Segment: i / 2, PID: 3, Values: [5]*float64{&watts}})
	}
	p.gpu.track.Append(1, 1, []string{"Clocks / Second"}, []float64{5})
	p.screen.track.Shots = []screenshots.Shot{{Epoch: 1, TimeNS: 2, JPEG: []byte("screen")}}
	p.playerLogs.track.Entries = []upac.UnityLog{{ID: 1, ReceivedAt: 1, Level: "Log", Text: "start"}}
	info := p.UPACExportInfo()
	if info.FrameCount != 240 || info.Snapshots != 1 || info.PSS != 1 || info.EnergyMs != 80000 || info.Thumbnails != 1 || info.Screens != 1 || info.LogCount != 1 {
		t.Fatal(info)
	}
	dir := t.TempDir()
	save := func(target string, split bool) UPACExportResult {
		t.Helper()
		result, err := p.ExportUPAC(target, info.Available, split, info.Stamp, info.Revision)
		if err != nil || result.SessionID == "" {
			t.Fatal(result, err)
		}
		return result
	}
	existing := filepath.Join(dir, "内存-"+info.Stamp+".upac")
	if err := os.WriteFile(existing, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	combined := save(filepath.Join(dir, "合并.upac"), false)
	second := save(filepath.Join(dir, "合并.upac"), false)
	if filepath.Base(second.Paths[0]) != "合并 (1).upac" {
		t.Fatal(second)
	}
	all, err := upac.LoadFile(combined.Paths[0])
	if err != nil || all.SessionID != combined.SessionID || len(all.Memory) != 2 || len(all.Raw) == 0 || len(all.Logs.Entries) != 1 {
		t.Fatal(err)
	}
	var progress int
	p.emit = func(name string, data any) {
		if name != ExportProgressEventName {
			return
		}
		ev := data.(ExportProgressEvent)
		if ev.Path != dir || ev.Percent < progress || ev.Percent > 99 {
			t.Errorf("progress %v", ev)
		}
		if progress == 0 {
			// A live log arriving after the first file must not leak into the last.
			p.mu.Lock()
			p.playerLogs.track.Entries[0].Text = "new"
			p.mu.Unlock()
		}
		progress = ev.Percent
	}
	res := save(dir, true)
	if len(res.Paths) != 7 || progress != 99 || res.SessionID != combined.SessionID {
		t.Fatal(res, progress)
	}
	replay := newTestService()
	defer replay.ServiceShutdown()
	expected := []ExportSelection{{Snapshots: true, Screens: true}, {Energy: true}, {GPU: true}, {Frames: true}, {PSS: true}, {Screens: true}, {Logs: true}}
	for i, part := range res.Paths {
		name := []string{"内存", "功耗", "GPU硬件", "性能帧", "PSS", "截图", "Unity日志"}[i] + "-" + info.Stamp
		if i == 0 {
			name += " (1)"
		}
		if filepath.Base(part) != name+".upac" {
			t.Fatal(part)
		}
		f, err := upac.LoadFile(part)
		if err != nil || f.SessionID != res.SessionID {
			t.Fatal(part, err)
		}
		if _, err = replay.ImportCapture(part); err != nil {
			t.Fatal(part, err)
		}
		if got := replay.AvailableExportData(); got != expected[i] {
			t.Fatalf("%s contains %+v", name, got)
		}
		if i == 0 && (len(f.Screen.Shots) != 0 || string(f.Memory[0].Thumbnail) != "preview") {
			t.Fatal("bad thumbnail")
		}
		if i == 6 && f.Logs.Entries[0].Text != "start" {
			t.Fatal("mixed snapshot times")
		}
	}
	reexport := filepath.Join(dir, "再次导出.upac")
	if err = replay.ExportCapture(reexport); err != nil {
		t.Fatal(err)
	}
	reopened, err := upac.LoadFile(reexport)
	if err != nil || reopened.SessionID != res.SessionID {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(existing); err != nil || string(data) != "keep" {
		t.Fatal("overwrote existing file")
	}
	p.Clear()
	if _, err = p.ExportUPAC(dir, info.Available, true, info.Stamp, info.Revision); err == nil || !strings.Contains(err.Error(), "切换") {
		t.Fatal(err)
	}
}

func TestCustomUPACNames(t *testing.T) {
	p := newTestService()
	defer p.ServiceShutdown()
	if _, err := p.OpenExample(); err != nil {
		t.Fatal(err)
	}
	p.playerLogs.track.Entries = []upac.UnityLog{{ID: 1, ReceivedAt: 10, Level: "Warning", Text: "example"}}
	info := p.UPACExportInfo()
	dir := t.TempDir()
	export := func(names map[string]string) (UPACExportResult, error) {
		return p.ExportNamedUPAC(dir, info.Available, true, info.Stamp, info.Revision, names)
	}
	for _, bad := range []string{"", ".upac", "../x.upac", `..\x.upac`, `C:\x.upac`, "name:stream.upac", "NUL.upac", "com2.txt.upac", "x?.upac", "bad..upac", "wrong.exe", "EXAMPLE.upac", strings.Repeat("名", 251) + ".upac"} {
		if _, err := export(map[string]string{"logs": bad, "frames": "example.upac"}); err == nil {
			t.Fatalf("accepted %q", bad)
		}
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) != 0 {
		t.Fatal(files, err)
	}
	names := map[string]string{"frames": "主城-帧数据.upac", "logs": "加载 日志.upac"}
	got, err := export(names)
	if err != nil || len(got.Paths) != 2 {
		t.Fatal(got, err)
	}
	for key, name := range names {
		f, err := upac.LoadFile(filepath.Join(dir, name))
		if err != nil || f.SessionID != got.SessionID || (len(f.Raw) > 0) != (key == "frames") || (len(f.Logs.Entries) > 0) != (key == "logs") {
			t.Fatal(key, err)
		}
	}
	again, err := export(names)
	if err != nil || filepath.Base(again.Paths[0]) != "主城-帧数据 (1).upac" || filepath.Base(again.Paths[1]) != "加载 日志 (1).upac" {
		t.Fatal(again, err)
	}
}

func TestUPACSplitKeepsGoodPartsWhenOneFails(t *testing.T) {
	p := newTestService()
	defer p.ServiceShutdown()
	p.memoryEntries = []upac.MemoryEntry{{Source: "snap", Data: []byte("test"), Thumbnail: []byte("thumb")}}
	p.playerLogs.track.Entries = []upac.UnityLog{{Text: "broken entry without a cursor"}}
	dir := t.TempDir()
	info := p.UPACExportInfo()
	r, err := p.ExportUPAC(dir, info.Available, true, info.Stamp, info.Revision)
	if err != nil || len(r.Paths) != 1 || len(r.Warnings) == 0 {
		t.Fatal(r, err)
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) != 1 {
		t.Fatal(files, err)
	}
	if !p.Status().Unsaved {
		t.Fatal("an incomplete export counts as saved")
	}
	// Nothing else to save: report the failure and leave no empty file.
	info.Available = ExportSelection{Logs: true}
	if _, err := p.ExportUPAC(dir, info.Available, true, info.Stamp, info.Revision); err == nil || !strings.Contains(err.Error(), "不要关闭") {
		t.Fatal(err)
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) != 1 {
		t.Fatal(files, err)
	}
}
