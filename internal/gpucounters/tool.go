package gpucounters

import (
	"encoding/csv"
	"errors"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

type Preset struct {
	ID      string              `json:"id"`
	Name    string              `json:"name"`
	Metrics map[Vendor][]string `json:"-"`
}

const (
	clock      = "Clocks / Second" // Adreno
	active     = "GPU Active Cycles / Second"
	readBytes  = "Read Total (Bytes/sec)"
	writeBytes = "Write Total (Bytes/sec)"
)

// Presets stay small: every extra counter adds overhead on the phone. Only
// quantities that mean the same share a name between vendors.
var Presets = []Preset{
	{"core", "综合", map[Vendor][]string{
		Adreno: {"GPU % Utilization", clock, "% Shaders Busy", "% Texture Fetch Stall", "% Stalled on System Memory",
			"% Shader ALU Capacity Utilized", readBytes, writeBytes},
		Mali: {active, "% Shader Core Utilization", "% Fragment Queue Utilization", "% Non-Fragment Queue Utilization",
			"% Tiler Utilization", "% External Read Stall", readBytes, writeBytes},
		PowerVR: {"Renderer active", "Tiler active", "Geometry active", "Compute active", "Shader processing load",
			"GPU memory interface load", readBytes, writeBytes},
	}},
	{"shader", "着色器", map[Vendor][]string{
		Adreno: {"% Shaders Busy", clock, "% Shaders Stalled", "% Shader ALU Capacity Utilized", "% Time ALUs Working",
			"% Time EFUs Working", "% Time Shading Fragments", "ALU / Fragment", "% Instruction Cache Miss"},
		Mali: {"% Shader Core Utilization", active, "% Fragment Shading", "% Non-Fragment Shading", "% Arithmetic Unit Utilization",
			"% Texture Unit Utilization", "% Load/Store Unit Utilization", "% Varying Unit Utilization", "% Diverged Instructions"},
		PowerVR: {"Shader processing load", "Processing load: pixel", "Processing load: vertex", "Processing load: compute",
			"Register overload", "Shaded pixels / Second", "Shaded vertices / Second"},
	}},
	{"texture", "纹理", map[Vendor][]string{
		Adreno: {"% Texture Fetch Stall", clock, "% Texture L1 Miss", "% Texture L2 Miss", "% Texture Pipes Busy",
			"Textures / Fragment", "Texture Memory Read BW (Bytes/Second)", "% Non-Base Level Textures"},
		Mali: {"% Texture Unit Utilization", active, "Texture Cycles / Sample", "Texture Samples / Second",
			"Texture Memory Read BW (Bytes/Second)", "% L2 Read Miss"},
		PowerVR: {"Texturing active", "Texture filter load", "Texture filter input load", "Texture overload", readBytes},
	}},
	{"bandwidth", "带宽", map[Vendor][]string{
		Adreno: {readBytes, writeBytes, clock, "GPU % Bus Busy", "% Stalled on System Memory",
			"Texture Memory Read BW (Bytes/Second)", "Vertex Memory Read (Bytes/Second)", "SP Memory Read (Bytes/Second)"},
		Mali: {readBytes, writeBytes, active, "% External Read Stall", "% External Write Stall", "% L2 Read Miss",
			"Texture Memory Read BW (Bytes/Second)", "Load/Store Memory Read (Bytes/Second)"},
		PowerVR: {readBytes, writeBytes, "GPU memory interface load", "Renderer active", "Tiler active"},
	}},
	{"geometry", "几何", map[Vendor][]string{
		Adreno: {"Vertices Shaded / Second", "Fragments Shaded / Second", clock, "Pre-clipped Polygons/Second",
			"% Prims Trivially Rejected", "% Prims Clipped", "Average Polygon Area", "% Vertex Fetch Stall", "% Time Shading Vertices"},
		Mali: {"Input Primitives / Second", "Visible Primitives / Second", active, "% Primitives Visible",
			"% Primitives Culled by Sample Test", "% Tiler Utilization", "Pixels / Second", "Fragment Overdraw", "% Quads Killed by Early ZS"},
		PowerVR: {"Triangles input / Second", "Triangles output / Second", "Shaded vertices / Second", "Output pixels / Second",
			"Tiler active", "Tiler triangle load", "ISP triangle load"},
	}},
}

type metric struct {
	id   int
	name string
}

var (
	metricRow   = regexp.MustCompile(`^(\d+)\.\s+(.+)$`)
	metricTotal = regexp.MustCompile(`(?mi)^\s*(\d+) metrics? supported\.`)
)

// parseCatalog reads the output of "r l -v".
func parseCatalog(vendor Vendor, text string) ([]metric, error) {
	total := metricTotal.FindStringSubmatch(text)
	var list []metric
	for line := range strings.Lines(text) {
		if m := metricRow.FindStringSubmatch(strings.TrimSpace(line)); m != nil {
			id, err := strconv.Atoi(m[1])
			if err != nil {
				return nil, err
			}
			list = append(list, metric{id, strings.TrimSpace(m[2])})
		}
	}
	if total == nil || len(list) == 0 {
		return nil, errors.New(failure(vendor, text))
	}
	return list, nil
}

func choose(list []metric, vendor Vendor, preset string) (ids string, names []string, err error) {
	at := slices.IndexFunc(Presets, func(p Preset) bool { return p.ID == preset })
	if at < 0 {
		return "", nil, fmt.Errorf("未知的指标组 %q", preset)
	}
	var chosen []metric
	for _, name := range Presets[at].Metrics[vendor] {
		// gpuprobe marks PowerVR percentages, which vary between drivers.
		i := slices.IndexFunc(list, func(m metric) bool {
			return strings.EqualFold(m.name, name) || (vendor == PowerVR && strings.EqualFold(strings.TrimPrefix(m.name, "% "), name))
		})
		if i >= 0 {
			chosen = append(chosen, list[i])
		}
	}
	if len(chosen) == 0 && vendor == PowerVR && preset == "core" {
		// Counter names come from the driver: show something rather than fail.
		chosen = list[:min(8, len(list))]
	}
	if len(chosen) == 0 {
		return "", nil, fmt.Errorf("这台手机不支持「%s」里的指标，请换一组", Presets[at].Name)
	}
	var numbers []string
	for _, m := range chosen {
		names = append(names, m.name)
		numbers = append(numbers, strconv.Itoa(m.id))
	}
	return strings.Join(numbers, ","), names, nil
}

// failure turns tool or linker output into something a user can act on.
func failure(vendor Vendor, output string) string {
	output = strings.TrimSpace(output)
	switch {
	case vendor == Adreno && strings.Contains(output, "CANNOT LINK EXECUTABLE"):
		return "这台设备缺少高通 GPU 驱动，无法采集。只支持真机，模拟器不支持"
	case strings.Contains(output, "No Mali or PowerVR driver"):
		return "这台设备没有可用的 " + string(vendor) + " GPU 驱动，无法采集。只支持真机，模拟器不支持"
	case strings.Contains(output, "Mali: unsupported"):
		return "不支持这台手机的 Mali GPU 或驱动。只支持 Mali-G 系列，不支持更早的 Mali-T"
	case strings.Contains(output, "Could not start monitoring"):
		return "手机拒绝开启 GPU 计数器。请关闭其他 GPU 分析工具，或换一组指标再试" + detail(vendor, output)
	case strings.Contains(output, "Could not get available realtime metrics"):
		return "手机没有提供 GPU 计数器，可能是系统限制或驱动不支持" + detail(vendor, output)
	case output == "":
		return "采集程序没有返回数据"
	}
	return "采集程序出错：" + tail(output)
}

// detail keeps what gpuprobe says about the driver, for bug reports.
func detail(vendor Vendor, output string) string {
	_, text, _ := strings.Cut(output, "metrics. ")
	if text = strings.TrimSpace(text); vendor == Adreno || text == "" {
		return ""
	}
	return "（" + tail(text) + "）"
}

func tail(text string) string {
	if r := []rune(text); len(r) > 300 {
		return string(r[len(r)-300:])
	}
	return text
}

// Row is one parsed CSV row with its estimated host time.
type Row struct {
	Time   time.Time
	Names  []string
	Values []float64
	First  bool // First row of a CSV: the time before it was not measured.
}

// reader rebuilds sample times. The CSV has none, and the tool may write rows in
// bursts, so rows are spread evenly between the moments they were read.
type reader struct {
	names   []string
	anchor  time.Time
	pending [][]float64
	first   bool
	log     strings.Builder
	emit    func(Row)
}

func (r *reader) line(text string, now time.Time) error {
	if text == "" {
		return nil
	}
	kind, body := text[0], strings.TrimRight(text[1:], "\r")
	switch kind {
	case 'F':
		r.flush(now)
		r.names, r.anchor, r.first = nil, time.Time{}, true
	case 'D':
		return r.row(body)
	case 'T':
		r.flush(now)
	case 'P':
		// The row being written now is the newest one.
		r.flush(now.Add(-Period))
	case 'L':
		r.log.WriteString(body + "\n")
	default:
		r.log.WriteString(text + "\n")
	}
	return nil
}

func (r *reader) row(text string) error {
	text = strings.TrimSuffix(strings.TrimSpace(strings.TrimPrefix(text, "\ufeff")), ",")
	if text == "" {
		return nil
	}
	cells, err := csv.NewReader(strings.NewReader(text)).Read()
	if err != nil {
		return fmt.Errorf("无法解析采集数据：%w", err)
	}
	for i := range cells {
		cells[i] = strings.TrimSpace(cells[i])
	}
	if r.names == nil {
		r.names = cells
		return nil
	}
	if len(cells) != len(r.names) {
		return fmt.Errorf("采集数据列数不符：需要 %d 列，实际 %d 列", len(r.names), len(cells))
	}
	values := make([]float64, len(cells))
	for i, cell := range cells {
		values[i], err = strconv.ParseFloat(cell, 64)
		if err != nil || math.IsNaN(values[i]) || math.IsInf(values[i], 0) {
			return fmt.Errorf("采集程序返回了无效数值 %q", cell)
		}
	}
	r.pending = append(r.pending, values)
	return nil
}

func (r *reader) flush(now time.Time) {
	n := len(r.pending)
	if n == 0 {
		return
	}
	if r.anchor.IsZero() {
		r.anchor = now.Add(-time.Duration(n) * Period)
	}
	span := max(now.Sub(r.anchor), time.Duration(n))
	for i, values := range r.pending {
		r.emit(Row{r.anchor.Add(span * time.Duration(i+1) / time.Duration(n)), r.names, values, r.first})
		r.first = false
	}
	r.anchor = r.anchor.Add(span)
	r.pending = nil
}
