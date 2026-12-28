package gpucounters

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"unityperf/internal/adbforward"
)

const catalogText = `3 metrics supported.

GPU:
===================
  31.	Clocks / Second
  GPU clocks.
  -----------------
  9.	GPU % Utilization
  Maximum clock unavailable.
Note: a default value is used.
  -----------------
CPU:
===================
  99.	CPU 0 Core Load
  -----------------
sdpcli has finished executing, exiting...
`

func TestCatalogAndPreset(t *testing.T) {
	list, err := parseCatalog(Adreno, catalogText)
	if err != nil || len(list) != 3 {
		t.Fatal(list, err)
	}
	ids, names, err := choose(list, Adreno, "core")
	if err != nil || ids != "9,31" || !slices.Equal(names, []string{"GPU % Utilization", clock}) {
		t.Fatal(ids, names, err)
	}
	if _, _, err = choose(list[2:], Adreno, "core"); err == nil {
		t.Fatal("accepted a phone without any of the counters")
	}
	if _, _, err = choose(list, Adreno, "nope"); err == nil {
		t.Fatal("unknown preset accepted")
	}
	_, err = parseCatalog(Adreno, `CANNOT LINK EXECUTABLE "./sdpcli": library "libadsprpc.so" not found: needed by main executable`)
	if err == nil || !strings.Contains(err.Error(), "模拟器不支持") {
		t.Fatal(err)
	}
	for _, p := range Presets {
		for _, vendor := range []Vendor{Adreno, Mali, PowerVR} {
			if n := len(p.Metrics[vendor]); n < 2 || n > 9 {
				t.Fatal(p.ID, vendor, n)
			}
		}
	}
}

func TestPowerVRNamesDependOnTheDriver(t *testing.T) {
	list := []metric{{1, "Frames"}, {2, "% Tiler active"}, {3, "% Renderer active"}}
	if ids, _, err := choose(list, PowerVR, "core"); err != nil || ids != "3,2" {
		t.Fatal(ids, err)
	}
	if ids, _, err := choose(list[:1], PowerVR, "core"); err != nil || ids != "1" {
		t.Fatal("no fallback for unknown names:", ids, err)
	}
	if _, _, err := choose(list[:1], PowerVR, "texture"); err == nil {
		t.Fatal("showed unrelated counters as texture counters")
	}
}

func TestParseVendor(t *testing.T) {
	for _, c := range []struct {
		output string
		vendor Vendor
		model  string
		busy   bool
	}{
		{"/dev/kgsl-3d0\negl=adreno\nGLES: Qualcomm, Adreno (TM) 616, OpenGL ES 3.2\nbusy=\n", Adreno, "Adreno 616", false},
		{"/dev/mali0\r\negl=meow\r\nGLES: ARM, Mali-G77 MC9, OpenGL ES 3.2\r\nbusy=12 34\r\n", Mali, "Mali-G77 MC9", true},
		{"egl=\nGLES: ARM, Immortalis-G715, OpenGL ES 3.2\nbusy=\n", Mali, "Immortalis-G715", false},
		{"egl=powervr\nbusy=\n", PowerVR, "PowerVR", false},
		{"egl=\nGLES: Imagination Technologies, PowerVR Rogue GE8320, OpenGL ES 3.2\nbusy=\n", PowerVR, "PowerVR Rogue GE8320", false},
		// Emulators only claim a GPU; the tool then reports the missing driver.
		{"egl=emulation\nGLES: Qualcomm, Adreno (TM) 640, OpenGL ES 3.1\nbusy=\n", Adreno, "Adreno 640", false},
	} {
		vendor, model, busy, err := parseVendor(c.output)
		if err != nil || vendor != c.vendor || model != c.model || busy != c.busy {
			t.Errorf("%q: %v %q %v %v", c.output, vendor, model, busy, err)
		}
	}
	if _, _, _, err := parseVendor("egl=\nGLES: Samsung, Xclipse 940, OpenGL ES 3.2\nbusy=\n"); err == nil || !strings.Contains(err.Error(), "Xclipse 940") {
		t.Fatal(err)
	}
	if _, _, _, err := parseVendor(""); err == nil {
		t.Fatal("recognized nothing")
	}
}

func TestFailureNamesTheDriverProblem(t *testing.T) {
	for output, want := range map[string]string{
		"Could not get available realtime metrics. No Mali or PowerVR driver":           "模拟器不支持",
		"Could not get available realtime metrics. Mali: Permission denied":             "（Mali: Permission denied）",
		"Could not get available realtime metrics. Mali: unsupported GPU or driver":     "Mali-T",
		"Could not start monitoring realtime metrics. backend sampler creation failure": "（backend sampler creation failure）",
	} {
		if got := failure(Mali, output); !strings.Contains(got, want) {
			t.Errorf("%q -> %q", output, got)
		}
	}
}

func TestReaderSpreadsBursts(t *testing.T) {
	base := time.Unix(100, 0)
	var rows []Row
	r := &reader{emit: func(row Row) { rows = append(rows, row) }}
	feed := func(at time.Duration, lines ...string) {
		t.Helper()
		for _, line := range lines {
			if err := r.line(line, base.Add(at)); err != nil {
				t.Fatal(err)
			}
		}
	}
	feed(0, "F", "D\ufeffClocks / Second,GPU % Utilization,", "T")
	feed(time.Second, "D100,1,", "D200,2,", "T")
	feed(2*time.Second, "T")
	feed(3*time.Second, "D300,3,\r", "D400,4,", "D500,5,", "D600,6,", "T")
	feed(4*time.Second, "D700,7,", "P")
	want := []time.Duration{800, 1000, 1500, 2000, 2500, 3000, 3800}
	for i, row := range rows {
		if got := row.Time.Sub(base); got != want[i]*time.Millisecond || row.Values[1] != float64(i+1) || row.First != (i == 0) {
			t.Fatalf("row %d: %v %+v", i, got, row)
		}
	}
	if len(rows) != len(want) {
		t.Fatal(len(rows))
	}
	feed(9*time.Second, "F", "DOther,", "D1,", "T")
	if last := rows[len(rows)-1]; !last.First || last.Names[0] != "Other" || last.Time.Sub(base) != 9*time.Second {
		t.Fatalf("%+v", last)
	}
	for _, bad := range []string{"D1,2,", "Dnan,", "Dx,"} {
		if r.line(bad, base) == nil {
			t.Fatal("accepted", bad)
		}
	}
}

func TestTrackMean(t *testing.T) {
	var track Track
	const ms = int64(time.Millisecond)
	add := func(at int64, segment int, names []string, values ...float64) {
		t.Helper()
		if !track.Append(at*ms, segment, names, values) {
			t.Fatal("rejected", at)
		}
	}
	add(1000, 1, []string{"a"}, 10)
	add(1200, 1, []string{"a"}, 20)
	add(5000, 1, []string{"a"}, 30)         // A long stall is not filled in.
	add(9000, 2, []string{"b", "a"}, 7, 40) // Another preset after a pause.
	if track.Append(9000*ms, 2, []string{"a"}, []float64{1}) {
		t.Fatal("time went backwards")
	}
	for _, c := range []struct {
		metric     int
		start, end int64
		want       float64
	}{{0, 850, 950, 10}, {0, 950, 1050, 15}, {0, 1100, 1116, 20}, {0, 2000, 3000, -1}, {0, 4100, 4200, 30},
		{0, 5100, 5200, -1}, {0, 8810, 8820, 40}, {1, 8810, 8820, 7}, {1, 1100, 1116, -1}, {0, 700, 790, -1}, {0, 9000, 9100, -1}} {
		got := track.Mean(c.metric, c.start*ms, c.end*ms)
		if (got == nil) != (c.want < 0) || (got != nil && *got != c.want) {
			t.Errorf("%+v: %v", c, got)
		}
	}
	if err := track.Validate(); err != nil {
		t.Fatal(err)
	}
}

// phone emulates adb. Everything runs in a local folder through a real shell,
// so the script shipped to phones is what gets tested.
type phone struct {
	t      *testing.T
	root   string
	sh     string
	tool   string
	probe  string // Answer to the GPU probe.
	mu     sync.Mutex
	pushed string
}

func newPhone(t *testing.T, tool string) *phone {
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("needs a POSIX shell")
	}
	return &phone{t: t, root: filepath.ToSlash(t.TempDir()), sh: sh, tool: tool, probe: "/dev/kgsl-3d0\nbusy=\n"}
}

func (f *phone) local(s string) string {
	return strings.NewReplacer("/data/local/tmp", f.root, "mkdir -m 700", "mkdir").Replace(s)
}

func (f *phone) run(ctx context.Context, args ...string) (string, error) {
	switch args[2] {
	case "push":
		data, err := os.ReadFile(args[3])
		if err != nil {
			return "", err
		}
		if name := filepath.Base(args[4]); name != "run.sh" {
			f.mu.Lock()
			f.pushed = name + " " + string(data)
			f.mu.Unlock()
			data = []byte(f.tool)
		}
		return "", os.WriteFile(f.local(args[4]), data, 0o755)
	case "shell":
		if args[3] == vendorProbe {
			return f.probe, nil
		}
		out, err := exec.CommandContext(ctx, f.sh, "-c", f.local(args[3])).CombinedOutput()
		if err != nil {
			err = fmt.Errorf("%s: %w: %s", args[3], err, out)
		}
		return string(out), err
	}
	return "", errors.New("unexpected " + strings.Join(args, " "))
}

func (f *phone) open(ctx context.Context, args ...string) (io.ReadCloser, error) {
	cmd := exec.CommandContext(ctx, f.sh, "-c", f.local(args[3]))
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err = cmd.Start(); err != nil {
		return nil, err
	}
	return process{out, func() error { cmd.Process.Kill(); return cmd.Wait() }}, nil
}

func (f *phone) leftovers() []os.DirEntry {
	entries, _ := os.ReadDir(f.root)
	return entries
}

const fakeCatalog = "#!/bin/sh\nif [ \"$2\" = l ]; then cat <<'X'\n" + catalogText + "X\nexit; fi\necho \"$*\" >>../calls\n"

func collect(t *testing.T, f *phone, patience time.Duration, want int) ([]Row, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancel()
	var rows []Row
	err := Stream(ctx, Options{Serial: "S", Tool: func(v Vendor) ([]byte, error) { return []byte(v), nil }, Preset: "core", Run: f.run, Open: f.open, Patience: patience}, func(row Row) {
		if rows = append(rows, row); len(rows) == want {
			cancel()
		}
	})
	return rows, err
}

func TestStreamThroughShell(t *testing.T) {
	f := newPhone(t, fakeCatalog+`f=out/realtime_results_1.csv
echo 'Clocks / Second,GPU % Utilization,' >$f
i=0; while [ $i -lt 100 ]; do i=$((i+1)); printf '%s,' $i >>$f; sleep 0.1; echo "$((i*2))," >>$f; done
`)
	rows, err := collect(t, f, 0, 6)
	if !errors.Is(err, context.Canceled) || len(rows) < 6 {
		t.Fatal(len(rows), err)
	}
	for i, row := range rows {
		if row.Values[0] != float64(i+1) || row.Values[1] != float64(2*i+2) || (i > 0 && !row.Time.After(rows[i-1].Time)) {
			t.Fatalf("row %d: %+v", i, row)
		}
	}
	calls, _ := os.ReadFile(filepath.Join(f.root, "calls"))
	if strings.TrimSpace(string(calls)) != "r c -p 200 -o ./out 9,31" {
		t.Fatalf("%q", calls)
	}
	if left := f.leftovers(); len(left) != 1 {
		t.Fatal("files left on the phone:", left)
	}
}

func TestStreamPicksTheProgramForMali(t *testing.T) {
	f := newPhone(t, "#!/bin/sh\nif [ \"$2\" = l ]; then printf '2 metrics supported.\\n 1.\\t%% Tiler Utilization\\n 2.\\tGPU Active Cycles / Second\\n'; exit; fi\n"+
		`f=out/realtime_results_1.csv
echo 'GPU Active Cycles / Second,% Tiler Utilization,' >$f
i=0; while [ $i -lt 100 ]; do i=$((i+1)); echo "$i,5," >>$f; sleep 0.1; done
`)
	f.probe = "/dev/mali0\nbusy=\n"
	rows, err := collect(t, f, 0, 3)
	if !errors.Is(err, context.Canceled) || len(rows) < 3 || rows[0].Names[0] != active {
		t.Fatal(rows, err)
	}
	if f.pushed != "gpuprobe Mali" {
		t.Fatal("pushed", f.pushed)
	}
}

func TestStreamSwitchesToShortRuns(t *testing.T) {
	// This tool only writes its CSV when a counted run ends.
	f := newPhone(t, fakeCatalog+`if [ "$3" != -c ]; then sleep 60; exit; fi
printf 'Clocks / Second,GPU %% Utilization,\n1,2,\n3,4,\n' >out/realtime_results_1.csv
sleep 0.3
`)
	rows, err := collect(t, f, 2*time.Second, 4)
	if !errors.Is(err, context.Canceled) || len(rows) < 4 || !rows[0].First || rows[1].First || !rows[2].First {
		t.Fatal(rows, err)
	}
	if left := f.leftovers(); len(left) != 1 {
		t.Fatal("files left on the phone:", left)
	}
}

func TestStreamReportsToolFailure(t *testing.T) {
	f := newPhone(t, fakeCatalog+"echo 'Could not start monitoring realtime metrics. Possible reasons:'\nexit 1\n")
	rows, err := collect(t, f, 0, 1)
	if len(rows) != 0 || err == nil || !strings.Contains(err.Error(), "拒绝开启") {
		t.Fatal(rows, err)
	}
	if left := f.leftovers(); len(left) != 1 {
		t.Fatal("files left on the phone:", left)
	}
}

func TestStreamRefusesBusyPhone(t *testing.T) {
	run := func(_ context.Context, args ...string) (string, error) { return "/dev/kgsl-3d0\nbusy=4242", nil }
	err := Stream(t.Context(), Options{Preset: "core", Run: run}, func(Row) {})
	if err == nil || !strings.Contains(err.Error(), "已有") {
		t.Fatal(err)
	}
}

// Set UNITYPERF_TEST_GPU_SERIAL and UNITYPERF_TEST_GPU_TOOL (the matching
// program) to sample a phone. UNITYPERF_TEST_GPU_VENDOR overrides detection.
func TestLivePhone(t *testing.T) {
	serial, tool := os.Getenv("UNITYPERF_TEST_GPU_SERIAL"), os.Getenv("UNITYPERF_TEST_GPU_TOOL")
	if serial == "" || tool == "" {
		t.Skip("needs a phone and its counter tool")
	}
	data, err := os.ReadFile(tool)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 40*time.Second)
	defer cancel()
	run := adbforward.DefaultRun
	if vendor := os.Getenv("UNITYPERF_TEST_GPU_VENDOR"); vendor != "" {
		run = func(ctx context.Context, args ...string) (string, error) {
			if args[len(args)-1] == vendorProbe {
				return "egl=" + vendor + "\nbusy=", nil
			}
			return adbforward.DefaultRun(ctx, args...)
		}
	}
	start, n := time.Now(), 0
	err = Stream(ctx, Options{Serial: serial, Tool: func(Vendor) ([]byte, error) { return data, nil }, Preset: "core", Run: run, Open: OpenADB}, func(row Row) {
		n++
		t.Logf("%6d ms (%+d ms) %v", row.Time.Sub(start).Milliseconds(), time.Until(row.Time).Milliseconds(), row.Values)
		if n == 1 {
			t.Log(row.Names)
		}
		if n == 25 {
			cancel()
		}
	})
	t.Log(n, err)
	left, _ := adbforward.DefaultRun(t.Context(), "-s", serial, "shell", "ls -d /data/local/tmp/unityperf-gpu-* 2>/dev/null; pidof sdpcli gpuprobe || :")
	if left != "" {
		t.Fatal("left on the phone: ", left)
	}
	if n < 25 {
		t.Fatal("too few samples")
	}
}
