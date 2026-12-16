// Package analyzer 对采集到的帧数据做规则化性能诊断，
// 输出结构化 Report，可直接展示，也可作为 LLM 诊断的输入。
package analyzer

import (
	"fmt"
	"math"
	"sort"

	"unityperf/internal/profileframe"
	"unityperf/internal/protocol"
)

// Severity 是问题严重程度。
type Severity string

const (
	SeverityInfo     Severity = "info"
	SeverityWarning  Severity = "warning"
	SeverityCritical Severity = "critical"
)

// Issue 是一个诊断出的性能问题。
type Issue struct {
	Rule       string   `json:"rule"`
	Severity   Severity `json:"severity"`
	Title      string   `json:"title"`
	Detail     string   `json:"detail"`
	FrameIndex uint64   `json:"frameIndex,omitempty"`
}

// Report 是一次分析的完整结果。
type Report struct {
	FrameCount int     `json:"frameCount"`
	Issues     []Issue `json:"issues"`
	Summary    string  `json:"summary"`
}

// 阈值配置（针对移动端 Unity 2022 游戏的经验值）。
const (
	spikeFactor        = 2.0  // 帧耗时超过中位数的倍数即视为卡顿
	minSpikeMs         = 33.4 // 低于该耗时不算卡顿（~30fps 一帧）
	gcSpikeKB          = 256  // 单帧 GC 分配超过该值视为 GC 尖峰
	highDrawCalls      = 500  // DrawCall 警戒线
	criticalDrawCalls  = 1000 // DrawCall 严重线
	lowFPSThreshold    = 30   // 平均 FPS 低于该值告警
	memGrowthMBPerMin  = 30   // 至少观察一分钟后才报告每分钟增量
	maxReportedSpikes  = 20   // 最多报告的卡顿帧数量
	minFramesToAnalyze = 30   // 少于该帧数不做趋势分析
)

// Analyze 对帧序列执行全部规则并生成报告。
func Analyze(frames []protocol.FrameData) Report {
	return analyze(frames, detectMemoryGrowth(frames))
}

// AnalyzeFrames 保留真实的 Player 时钟和连接边界，供录制及回放共用。
func AnalyzeFrames(frames []profileframe.Frame) Report {
	summaries := make([]protocol.FrameData, len(frames))
	for i := range frames {
		summaries[i] = frames[i].Summary
	}
	return analyze(summaries, memoryGrowth(summaries, frames))
}

func analyze(frames []protocol.FrameData, memory []Issue) Report {
	r := Report{FrameCount: len(frames), Issues: []Issue{}}
	if len(frames) == 0 {
		r.Summary = "没有可分析的帧数据。"
		return r
	}
	r.Issues = append(r.Issues, detectFrameSpikes(frames)...)
	r.Issues = append(r.Issues, detectGCSpikes(frames)...)
	r.Issues = append(r.Issues, detectLowFPS(frames)...)
	r.Issues = append(r.Issues, detectHighDrawCalls(frames)...)
	r.Issues = append(r.Issues, memory...)
	r.Summary = summarize(&r)
	return r
}

// detectFrameSpikes 找出耗时显著高于中位数的卡顿帧。
func detectFrameSpikes(frames []protocol.FrameData) []Issue {
	times := make([]float64, len(frames))
	for i := range frames {
		times[i] = float64(frames[i].CPUTimeMs)
	}
	med := median(times)
	threshold := med * spikeFactor
	if threshold < minSpikeMs {
		threshold = minSpikeMs
	}
	var issues []Issue
	for i := range frames {
		if float64(frames[i].CPUTimeMs) > threshold {
			sev := SeverityWarning
			if float64(frames[i].CPUTimeMs) > threshold*2 {
				sev = SeverityCritical
			}
			issues = append(issues, Issue{
				Rule:       "frame_spike",
				Severity:   sev,
				Title:      "帧耗时尖峰",
				Detail:     fmt.Sprintf("第 %d 帧 CPU 耗时 %.1fms，超过阈值 %.1fms（中位数 %.1fms）", frames[i].FrameIndex, frames[i].CPUTimeMs, threshold, med),
				FrameIndex: frames[i].FrameIndex,
			})
			if len(issues) >= maxReportedSpikes {
				break
			}
		}
	}
	return issues
}

// detectGCSpikes 找出单帧 GC 分配过大的帧。
func detectGCSpikes(frames []protocol.FrameData) []Issue {
	var issues []Issue
	for i := range frames {
		if frames[i].GCAllocKB > gcSpikeKB {
			issues = append(issues, Issue{
				Rule:       "gc_spike",
				Severity:   SeverityWarning,
				Title:      "GC 分配尖峰",
				Detail:     fmt.Sprintf("第 %d 帧 GC 分配 %.0fKB，超过阈值 %dKB，可能触发 GC 卡顿", frames[i].FrameIndex, frames[i].GCAllocKB, gcSpikeKB),
				FrameIndex: frames[i].FrameIndex,
			})
			if len(issues) >= maxReportedSpikes {
				break
			}
		}
	}
	return issues
}

// detectLowFPS 检查整体平均帧率。
func detectLowFPS(frames []protocol.FrameData) []Issue {
	var sum float64
	for i := range frames {
		sum += float64(frames[i].FPS)
	}
	avg := sum / float64(len(frames))
	if avg >= lowFPSThreshold {
		return nil
	}
	return []Issue{{
		Rule:     "low_fps",
		Severity: SeverityCritical,
		Title:    "平均帧率过低",
		Detail:   fmt.Sprintf("平均 FPS 仅 %.1f，低于 %d 的可玩性下限", avg, lowFPSThreshold),
	}}
}

// detectHighDrawCalls 检查 DrawCall 峰值。
func detectHighDrawCalls(frames []protocol.FrameData) []Issue {
	var peak uint32
	var peakFrame uint64
	for i := range frames {
		if frames[i].DrawCalls > peak {
			peak = frames[i].DrawCalls
			peakFrame = frames[i].FrameIndex
		}
	}
	if peak <= highDrawCalls {
		return nil
	}
	sev := SeverityWarning
	if peak > criticalDrawCalls {
		sev = SeverityCritical
	}
	return []Issue{{
		Rule:       "high_drawcalls",
		Severity:   sev,
		Title:      "DrawCall 过高",
		Detail:     fmt.Sprintf("峰值 DrawCall 达 %d（第 %d 帧），建议合批或剔除优化", peak, peakFrame),
		FrameIndex: peakFrame,
	}}
}

func detectMemoryGrowth(frames []protocol.FrameData) []Issue {
	return memoryGrowth(frames, nil)
}

// PD3U 的 TimestampMs 是接收或解码时间，回放时数秒的帧可以在几毫秒内解码。
// 优先使用 Player 帧起点。旧版摘要由逐帧 FPS 还原间隔，不能用 CPU 耗时替代。
func memoryGrowth(frames []protocol.FrameData, timing []profileframe.Frame) []Issue {
	var best Issue
	var largest float64
	for start := 0; start < len(frames); {
		end := start + 1
		for end < len(frames) {
			prev, cur := frames[end-1].FrameIndex, frames[end].FrameIndex
			if (prev != 0 || cur != 0) && cur != prev+1 {
				break // 暂停、丢帧或新录制
			}
			if timing != nil {
				a, b := &timing[end-1], &timing[end]
				if a.ClockEpoch != b.ClockEpoch || (a.PlayerEndNS > a.PlayerStartNS && b.PlayerStartNS <= a.PlayerStartNS) {
					break
				}
			}
			end++
		}
		// 某些数据流间歇上报内存。仅统计有效样本，缺失的计数器不能当成 0 MB。
		first, last, samples := end, start, 0
		for i := start; i < end; i++ {
			if hasMemory(&frames[i]) {
				if samples == 0 {
					first = i
				}
				last = i
				samples++
			}
		}
		start = end
		if samples < minFramesToAnalyze {
			continue
		}
		from, to := float64(frames[first].UsedMemMB), float64(frames[last].UsedMemMB)
		growth := to - from
		// 短窗口也需超过整分钟阈值的绝对增量，忽略场景中常见的轻微波动。
		if growth <= memGrowthMBPerMin {
			continue
		}
		seconds := sampleSeconds(frames, timing, first, last)
		if seconds < 1 || growth*60 <= memGrowthMBPerMin*seconds {
			continue
		}
		issue := Issue{Rule: "memory_growth", Severity: SeverityInfo, Title: "内存净增长",
			Detail: fmt.Sprintf("%.1f 秒内已用内存增加 %.1f MB（%.1f MB → %.1f MB）", seconds, growth, from, to)}
		if seconds >= 60 {
			issue.Severity = SeverityWarning
			issue.Detail += fmt.Sprintf("，平均增长 %.1f MB/分钟，建议检查缓存及资源释放", growth*60/seconds)
		}
		// 分段独立计算，只报告最显著的一段，优先保留长窗口警告。
		if best.Rule == "" || (best.Severity == SeverityInfo && issue.Severity == SeverityWarning) ||
			(best.Severity == issue.Severity && growth > largest) {
			best, largest = issue, growth
		}
	}
	if best.Rule == "" {
		return nil
	}
	return []Issue{best}
}

func sampleSeconds(frames []protocol.FrameData, timing []profileframe.Frame, first, last int) float64 {
	if timing != nil && timing[first].PlayerEndNS > timing[first].PlayerStartNS &&
		timing[last].PlayerEndNS > timing[last].PlayerStartNS {
		return float64(timing[last].PlayerStartNS-timing[first].PlayerStartNS) / 1e9
	}
	var seconds float64
	for i := first; i < last; i++ {
		fps := float64(frames[i].FPS)
		if fps <= 0 || math.IsNaN(fps) || math.IsInf(fps, 0) {
			return 0
		}
		seconds += 1 / fps
	}
	return math.Round(seconds*1e9) / 1e9
}

func hasMemory(f *protocol.FrameData) bool {
	return (f.MemoryCounterMask == 0 || f.MemoryCounterMask&protocol.MemoryCounterTotalUsed != 0) &&
		f.UsedMemMB > 0 && !math.IsInf(float64(f.UsedMemMB), 0)
}

func summarize(r *Report) string {
	if len(r.Issues) == 0 {
		return fmt.Sprintf("分析了 %d 帧，未发现明显性能问题。", r.FrameCount)
	}
	counts := map[Severity]int{}
	for _, is := range r.Issues {
		counts[is.Severity]++
	}
	return fmt.Sprintf("分析了 %d 帧，发现 %d 个问题（严重 %d，警告 %d，提示 %d）。",
		r.FrameCount, len(r.Issues), counts[SeverityCritical], counts[SeverityWarning], counts[SeverityInfo])
}

func median(v []float64) float64 {
	if len(v) == 0 {
		return 0
	}
	c := make([]float64, len(v))
	copy(c, v)
	sort.Float64s(c)
	mid := len(c) / 2
	if len(c)%2 == 1 {
		return c[mid]
	}
	return (c[mid-1] + c[mid]) / 2
}
