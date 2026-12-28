package services

import (
	"context"
	"encoding/binary"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"unityperf/internal/gpucounters"
	"unityperf/internal/profileframe"
	"unityperf/internal/protocol"
	"unityperf/internal/upac"
)

const gpuCatalog = "2 metrics supported.\nGPU:\n  1.\tClocks / Second\n  2.\tGPU % Utilization\n"

// gpuPhone answers adb and streams rows until the service asks it to stop.
type gpuPhone struct {
	catalog string
	streams chan *io.PipeWriter
	stop    chan struct{}
}

func (f *gpuPhone) run(_ context.Context, args ...string) (string, error) {
	line := strings.Join(args, " ")
	switch {
	case strings.Contains(line, "GLES:"):
		return "/dev/kgsl-3d0\nGLES: Qualcomm, Adreno (TM) 616, OpenGL ES 3.2\nbusy=\n", nil
	case strings.HasPrefix(line, "devices"):
		return "List of devices attached\nUSB1 device model:PCGM00\n", nil
	case strings.Contains(line, "r l -v"):
		return f.catalog, nil
	case strings.HasSuffix(line, "/stop"):
		f.stop <- struct{}{}
	}
	return "", nil
}

func (f *gpuPhone) open(context.Context, ...string) (io.ReadCloser, error) {
	r, w := io.Pipe()
	f.streams <- w
	return r, nil
}

func gpuService(t *testing.T, catalog string) (*PerfService, *gpuPhone) {
	t.Helper()
	p := newTestService()
	t.Cleanup(func() { p.ServiceShutdown() })
	f := &gpuPhone{catalog, make(chan *io.PipeWriter, 4), make(chan struct{}, 4)}
	p.gpu.open, p.adbRun = f.open, f.run
	return p, f
}

func waitGPU(t *testing.T, p *PerfService, ready func(GPUCounterView) bool) GPUCounterView {
	t.Helper()
	for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		v := p.GPUCounterWindow(0, 0, -1, []string{"Clocks / Second"})
		if ready(v) {
			return v
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out: %+v", v)
		}
	}
}

func TestGPUCounterRecordingLifecycle(t *testing.T) {
	p, phone := gpuService(t, gpuCatalog)
	if err := p.SetGPUCounterCapture(true, "", "core"); err != nil {
		t.Fatal(err)
	}
	stream := <-phone.streams
	io.WriteString(stream, "F\nDGPU % Utilization,Clocks / Second,\nD70,500,\nT\n")
	v := waitGPU(t, p, func(v GPUCounterView) bool { return v.Samples == 1 })
	if !v.Enabled || v.Status != "采集中" || v.Serial != "USB1" || v.GPU != "Adreno 616" || !v.SampleAxis || *v.Latest[0] != 70 ||
		len(v.Series) != 1 || *v.Series[0].Values[299] != 500 {
		t.Fatalf("%+v", v)
	}
	if !p.Status().Unsaved {
		t.Fatal("GPU samples do not count as unsaved data")
	}

	// Rows sdpcli writes while it stops still belong to the recording.
	p.SetRecording(false)
	<-phone.stop
	if v = p.GPUCounterWindow(0, 0, -1, nil); v.Status != "已暂停" {
		t.Fatal(v.Status)
	}
	io.WriteString(stream, "D71,501,\nT\n")
	waitGPU(t, p, func(v GPUCounterView) bool { return v.Samples == 2 && v.Status == "已暂停" })
	p.SetRecording(true) // Must wait for the previous run to leave the phone.
	time.Sleep(50 * time.Millisecond)
	if len(phone.streams) != 0 {
		t.Fatal("two runs at once")
	}
	stream.Close()
	stream = <-phone.streams
	io.WriteString(stream, "F\nDGPU % Utilization,Clocks / Second,\nD72,502,\nT\n")
	waitGPU(t, p, func(v GPUCounterView) bool { return v.Samples == 3 })
	if s := p.gpu.track.Samples; s[0].Segment != s[1].Segment || s[1].Segment == s[2].Segment {
		t.Fatal(s)
	}

	// Clearing drops rows still on their way.
	p.Clear()
	<-phone.stop
	io.WriteString(stream, "D73,503,\nT\n")
	stream.Close()
	stream = <-phone.streams
	if v = p.GPUCounterWindow(0, 0, -1, nil); v.Samples != 0 || !v.Enabled {
		t.Fatalf("%+v", v)
	}
	if err := p.SetGPUCounterCapture(false, "", ""); err != nil {
		t.Fatal(err)
	}
	<-phone.stop
	stream.Close()
}

func TestGPUCountersGiveUpWithoutData(t *testing.T) {
	p, phone := gpuService(t, `CANNOT LINK EXECUTABLE "./sdpcli": library "libadsprpc.so" not found`)
	if err := p.SetGPUCounterCapture(true, "USB1", "core"); err != nil {
		t.Fatal(err)
	}
	v := waitGPU(t, p, func(v GPUCounterView) bool { return v.Failed })
	if v.Enabled || !strings.Contains(v.Status, "模拟器不支持") || len(phone.streams) != 0 {
		t.Fatalf("%+v", v)
	}
}

func TestGPUCountersFollowFramesAndArchive(t *testing.T) {
	p := newTestService()
	defer p.ServiceShutdown()
	const ms = int64(time.Millisecond)
	for i := range int64(4) {
		f := profileframe.New(protocol.FrameData{FrameIndex: uint64(i)}, nil)
		f.ClockEpoch, f.PlayerStartNS, f.PlayerEndNS = 1, (100+i*100)*ms, (200+i*100)*ms
		p.session.AppendFrame(f)
	}
	names := []string{"Clocks / Second", "GPU % Utilization"}
	p.gpu.track = gpucounters.Track{Device: "USB1", GPU: "Mali-G77 MC9", Offsets: map[int]int64{1: 1000 * ms}}
	p.gpu.track.Append(1200*ms, 1, names, []float64{10, 1})
	p.gpu.track.Append(1400*ms, 1, names, []float64{30, 3})
	check := func(p *PerfService) {
		t.Helper()
		v := p.GPUCounterWindow(1, 9, -1, []string{"Clocks / Second", "missing"})
		if v.GPU != "Mali-G77 MC9" || v.SampleAxis || len(v.Series) != 1 || !slices.Equal(v.Metrics, names) {
			t.Fatalf("%+v", v)
		}
		got := v.Series[0].Values
		if len(got) != 3 || *got[0] != 30 || *got[1] != 30 || got[2] != nil {
			t.Fatal(got)
		}
	}
	check(p)
	path := filepath.Join(t.TempDir(), "gpu.upac")
	if err := p.ExportCapture(path); err != nil {
		t.Fatal(err)
	}
	file, err := upac.LoadFile(path)
	if err != nil || !reflect.DeepEqual(file.GPU, p.gpu.track) {
		t.Fatal(file.GPU, err)
	}
	replay := newTestService()
	defer replay.ServiceShutdown()
	if _, err = replay.ImportCapture(path); err != nil {
		t.Fatal(err)
	}
	check(replay)
	// Recordings made before the model was stored name it after the phone.
	replay.gpu.track.GPU, replay.capturePhone = "", &PhoneInfo{GPU: "ARM Mali-G77 MC9"}
	if v := replay.GPUCounterWindow(0, 0, -1, nil); v.GPU != "ARM Mali-G77 MC9" {
		t.Fatal(v.GPU)
	}
	if err = replay.SetGPUCounterCapture(true, "USB1", "core"); err == nil {
		t.Fatal("started sampling during replay")
	}

	// Without the track the format stays readable by earlier versions.
	if err = p.ExportCaptureSelected(path, ExportSelection{Frames: true}); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(path); binary.LittleEndian.Uint16(data[4:]) != 4 {
		t.Fatal("unexpected archive version")
	}
}
