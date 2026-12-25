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
	list, err := parseCatalog(catalogText)
	if err != nil || len(list) != 3 {
		t.Fatal(list, err)
	}
	ids, names, err := choose(list, "core")
	if err != nil || ids != "9,31" || !slices.Equal(names, []string{"GPU % Utilization", clock}) {
		t.Fatal(ids, names, err)
	}
	if _, _, err = choose(list[2:], "core"); err == nil {
		t.Fatal("accepted a phone without any of the counters")
	}
	if _, _, err = choose(list, "nope"); err == nil {
		t.Fatal("unknown preset accepted")
	}
	_, err = parseCatalog(`CANNOT LINK EXECUTABLE "./sdpcli": library "libadsprpc.so" not found: needed by main executable`)
	if err == nil || !strings.Contains(err.Error(), "模拟器不支持") {
		t.Fatal(err)
	}
	for _, p := range Presets {
		if len(p.Metrics) > 9 || !slices.Contains(p.Metrics, clock) {
			t.Fatal(p)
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
	sdpcli string
	mu     sync.Mutex
	pushes int
}

func newPhone(t *testing.T, sdpcli string) *phone {
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("needs a POSIX shell")
	}
	return &phone{t: t, root: filepath.ToSlash(t.TempDir()), sh: sh, sdpcli: sdpcli}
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
		if strings.HasSuffix(args[4], "/sdpcli") {
			f.mu.Lock()
			f.pushes++
			f.mu.Unlock()
			data = []byte(f.sdpcli)
		}
		return "", os.WriteFile(f.local(args[4]), data, 0o755)
	case "shell":
		if strings.HasPrefix(args[3], "pidof") {
			return "", nil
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
	err := Stream(ctx, Options{Serial: "S", Tool: []byte("tool"), Preset: "core", Run: f.run, Open: f.open, Patience: patience}, func(row Row) {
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
	run := func(_ context.Context, args ...string) (string, error) { return "4242", nil }
	err := Stream(t.Context(), Options{Preset: "core", Run: run}, func(Row) {})
	if err == nil || !strings.Contains(err.Error(), "已有") {
		t.Fatal(err)
	}
}

// Set UNITYPERF_TEST_GPU_SERIAL and UNITYPERF_TEST_SDPCLI to sample a phone.
func TestLivePhone(t *testing.T) {
	serial, tool := os.Getenv("UNITYPERF_TEST_GPU_SERIAL"), os.Getenv("UNITYPERF_TEST_SDPCLI")
	if serial == "" || tool == "" {
		t.Skip("needs an Adreno phone and sdpcli")
	}
	data, err := os.ReadFile(tool)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 40*time.Second)
	defer cancel()
	start, n := time.Now(), 0
	err = Stream(ctx, Options{Serial: serial, Tool: data, Preset: "core", Run: adbforward.DefaultRun, Open: OpenADB}, func(row Row) {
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
	left, _ := adbforward.DefaultRun(t.Context(), "-s", serial, "shell", "ls -d /data/local/tmp/unityperf-gpu-* 2>/dev/null; pidof sdpcli || :")
	if left != "" {
		t.Fatal("left on the phone: ", left)
	}
	if n < 25 {
		t.Fatal("too few samples")
	}
}
