// Package collector 负责性能帧数据的会话级存储与统计。
//
// 存储使用固定容量的环形缓冲区，追加为 O(1)，按范围读取为 O(n)，
// 可支撑长时间采集而内存占用有上界，配合前端虚拟化列表按需取数。
package collector

import (
	"encoding/binary"
	"math"
	"runtime/debug"
	"sort"
	"sync"

	"unityperf/internal/profileframe"
	"unityperf/internal/protocol"
	"unityperf/internal/unityprofiler"
)

const (
	// DefaultCapacity 是默认可保留的帧数（约 30 分钟 @60fps）。
	DefaultCapacity = 108000
	// maxRawBytes 限制原始 Profiler 流在内存中的上限（1 GiB）。
	maxRawBytes = 1 << 30
	// LoadedFrames 是始终留在内存中的最近帧数。工作线程的时间线最多晚 120 帧才补齐，
	// 更早的帧不会再变化，可以移到磁盘。
	LoadedFrames = 240
	maxSealers   = 3
)

// Spool 把不再变化的帧移出内存，返回按需读取它的方式。须可并发调用。
type Spool interface {
	Store(profileframe.Frame) (profileframe.Detail, error)
}

// Stats 是当前会话的聚合统计。
type Stats struct {
	FrameCount   int     `json:"frameCount"`
	AvgFPS       float64 `json:"avgFps"`
	MinFPS       float64 `json:"minFps"`
	MaxFPS       float64 `json:"maxFps"`
	AvgCPUMs     float64 `json:"avgCpuMs"`
	P95CPUMs     float64 `json:"p95CpuMs"`
	MaxCPUMs     float64 `json:"maxCpuMs"`
	AvgDrawCalls float64 `json:"avgDrawCalls"`
	MaxDrawCalls uint32  `json:"maxDrawCalls"`
	TotalGCKB    float64 `json:"totalGcKb"`
	LastUsedMB   float64 `json:"lastUsedMb"`
}

// Session 是一次采集会话，线程安全。
type Session struct {
	mu       sync.RWMutex
	frames   []profileframe.Frame
	raw      [][]byte
	rawBytes int
	header   []byte // 流头报文体，清空帧时保留，导出时补到原始流前面
	head     int    // 下一个写入位置
	size     int    // 当前存储帧数
	total    uint64

	rawTruncated bool
	spool        Spool
	spoolFailed  func(error)
	generation   uint64 // 每次清空或替换时递增，旧帧的写盘结果随之作废。
	sealed       uint64 // 下一个要写盘的帧，以 total 计数。
	sealers      int
}

// NewSession 创建容量为 capacity 的会话；capacity <= 0 时使用 DefaultCapacity。
func NewSession(capacity int) *Session {
	if capacity <= 0 {
		capacity = DefaultCapacity
	}
	return &Session{
		frames: make([]profileframe.Frame, capacity),
	}
}

// SetSpool 让较旧的帧写入 spool。写入失败时调用 failed，之后的帧留在内存。
func (s *Session) SetSpool(spool Spool, failed func(error)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.spool, s.spoolFailed = spool, failed
}

func (s *Session) sealPendingLocked() bool {
	return s.spool != nil && s.total > s.sealed+LoadedFrames
}

// seal 把较旧的帧逐个写盘，追上进度后退出。
func (s *Session) seal() {
	s.mu.Lock()
	for s.sealPendingLocked() {
		seq := max(s.sealed, s.total-uint64(s.size))
		s.sealed = seq + 1
		slot := seq % uint64(len(s.frames))
		frame, spool, generation := s.frames[slot], s.spool, s.generation
		if frame.Detail != nil {
			continue
		}
		s.mu.Unlock()
		detail, err := spool.Store(frame)
		s.mu.Lock()
		if generation != s.generation {
			continue
		}
		if err != nil {
			failed := s.spoolFailed
			s.spool = nil
			if failed != nil {
				go failed(err)
			}
			break
		}
		if seq >= s.total-uint64(s.size) {
			s.frames[slot] = frame.Archived(detail)
		}
	}
	s.sealers--
	s.mu.Unlock()
}

// resetFramesLocked 清空所有帧。
func (s *Session) resetFramesLocked() {
	released := s.size > 10*LoadedFrames
	s.head, s.size, s.total, s.sealed = 0, 0, 0, 0
	s.generation++
	for i := range s.frames {
		s.frames[i] = profileframe.Frame{}
	}
	if released {
		// 回收后临时文件才会删除，内存也才会还给系统。
		go debug.FreeOSMemory()
	}
}

// Append 追加一帧摘要。兼容仅有计数器的调用方。
func (s *Session) Append(f protocol.FrameData) {
	s.AppendFrame(profileframe.New(f, nil))
}

// AppendDetail 追加一帧及其 CPU Hierarchy。新代码应优先使用 AppendFrame。
func (s *Session) AppendDetail(f protocol.FrameData, hierarchy []protocol.SampleNode) {
	s.AppendFrame(profileframe.New(f, hierarchy))
}

// AppendFrame 追加一帧已归一化的内存 Profiler 数据。
func (s *Session) AppendFrame(frame profileframe.Frame) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.appendFrameLocked(frame)
}

func (s *Session) appendFrameLocked(frame profileframe.Frame) {
	s.frames[s.head] = frame
	s.head = (s.head + 1) % len(s.frames)
	if s.size < len(s.frames) {
		s.size++
	}
	s.total++
	if s.sealPendingLocked() && s.sealers < maxSealers {
		s.sealers++
		go s.seal()
	}
}

// Len 返回当前保留的帧数。
func (s *Session) Len() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.size
}

// Total 返回累计接收帧数（含被环形缓冲淘汰的帧）。
func (s *Session) Total() uint64 {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.total
}

// Clear 清空帧数据。原始 Profiler 流保留，避免丢掉流头后无法重新分析。
func (s *Session) Clear() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.resetFramesLocked()
}

// ClearRecordedData starts a new interval with the current Player's stream metadata.
func (s *Session) ClearRecordedData() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.resetFramesLocked()
	var context [][]byte
	var contextBytes int
	for _, body := range s.raw {
		if isProfilerStreamHeader(body) {
			context = append(context[:0], body)
			contextBytes = len(body)
			continue
		}
		if chunk, err := unityprofiler.ParseChunk(body); err == nil && chunk.IsMetadata() {
			context = append(context, body)
			contextBytes += len(body)
		}
	}
	s.raw, s.rawBytes, s.rawTruncated = context, contextBytes, false
}

// ClearAll 清空帧数据与原始 Profiler 流（重新连接时使用）。
func (s *Session) ClearAll() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.resetFramesLocked()
	s.raw, s.rawBytes, s.rawTruncated = nil, 0, false
	s.header = nil
}

// Replace 用仅有摘要的帧覆盖当前会话。新代码应优先使用 ReplaceFrames。
func (s *Session) Replace(frames []protocol.FrameData) {
	memoryFrames := make([]profileframe.Frame, len(frames))
	for i, frame := range frames {
		memoryFrames[i] = profileframe.New(frame, nil)
	}
	s.ReplaceFrames(memoryFrames)
}

// ReplaceDetail 用平行的摘要和 Hierarchy 覆盖当前会话。保留给旧调用方兼容；
// 新代码应在解码边界将它们合并为 profileframe.Frame。
func (s *Session) ReplaceDetail(frames []protocol.FrameData, hierarchies [][]protocol.SampleNode) {
	memoryFrames := make([]profileframe.Frame, len(frames))
	for i, frame := range frames {
		var hierarchy []protocol.SampleNode
		if i < len(hierarchies) {
			hierarchy = hierarchies[i]
		}
		memoryFrames[i] = profileframe.New(frame, hierarchy)
	}
	s.ReplaceFrames(memoryFrames)
}

// ReplaceFrames 用已归一化的内存帧覆盖当前会话。超出容量时保留末尾（最新）帧。
func (s *Session) ReplaceFrames(frames []profileframe.Frame) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.resetFramesLocked()
	s.raw, s.rawBytes, s.rawTruncated = nil, 0, false
	s.header = nil
	start := 0
	if len(frames) > len(s.frames) {
		start = len(frames) - len(s.frames)
	}
	for i := start; i < len(frames); i++ {
		s.appendFrameLocked(frames[i])
	}
}

// Range 返回按时间顺序排列的第 offset 起 limit 帧摘要（offset 0 为最旧帧）。
func (s *Session) Range(offset, limit int) []protocol.FrameData {
	frames := s.RangeFrames(offset, limit)
	if len(frames) == 0 {
		return nil
	}
	out := make([]protocol.FrameData, len(frames))
	for i, frame := range frames {
		out[i] = frame.Summary
	}
	return out
}

// RangeFrames 返回统一内存帧模型的副本，可安全在锁外使用。
func (s *Session) RangeFrames(offset, limit int) []profileframe.Frame {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if offset < 0 {
		offset = 0
	}
	if offset >= s.size || limit <= 0 {
		return nil
	}
	if offset+limit > s.size {
		limit = s.size - offset
	}
	out := make([]profileframe.Frame, limit)
	start := s.head - s.size + len(s.frames)
	for i := 0; i < limit; i++ {
		out[i] = s.frames[(start+offset+i)%len(s.frames)]
	}
	return out
}

// At 返回从最旧帧起第 index 帧摘要。越界时 ok 为 false。
func (s *Session) At(index int) (protocol.FrameData, bool) {
	frame, ok := s.FrameAt(index)
	return frame.Summary, ok
}

// FrameAt 返回从最旧帧起第 index 个统一内存帧。
func (s *Session) FrameAt(index int) (profileframe.Frame, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if index < 0 || index >= s.size {
		return profileframe.Frame{}, false
	}
	start := s.head - s.size + len(s.frames)
	return s.frames[(start+index)%len(s.frames)], true
}

// HierarchyAt 返回第 index 帧的 Main Thread CPU Hierarchy。无数据时 ok 为 false。
func (s *Session) HierarchyAt(index int) ([]protocol.SampleNode, bool) {
	frame, ok := s.FrameAt(index)
	if !ok {
		return nil, false
	}
	frame, err := frame.Load()
	if err != nil {
		return nil, false
	}
	if len(frame.MainThread) == 0 {
		return nil, true
	}
	out := make([]protocol.SampleNode, len(frame.MainThread))
	copy(out, frame.MainThread)
	return out, true
}

// Hierarchies 返回与 Range(0, Len()) 对齐的各帧 Main Thread Hierarchy。
func (s *Session) Hierarchies() [][]protocol.SampleNode {
	frames := s.RangeFrames(0, s.Len())
	if len(frames) == 0 {
		return nil
	}
	out := make([][]protocol.SampleNode, len(frames))
	for i, frame := range frames {
		frame, err := frame.Load()
		if err != nil || len(frame.MainThread) == 0 {
			continue
		}
		out[i] = make([]protocol.SampleNode, len(frame.MainThread))
		copy(out[i], frame.MainThread)
	}
	return out
}

// AppendRaw 追加一条原始 Profiler 报文体（流头或分块），供存档原样写出。
func (s *Session) AppendRaw(body []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.appendRawLocked(body)
}

func (s *Session) appendRawLocked(body []byte) {
	if isProfilerStreamHeader(body) {
		s.header = make([]byte, len(body))
		copy(s.header, body)
	}
	if s.rawTruncated || s.rawBytes+len(body) > maxRawBytes {
		// 缺了中间一段的流无法回放，后面的分块也不再保存。
		s.rawTruncated = true
		return
	}
	cp := make([]byte, len(body))
	copy(cp, body)
	s.raw = append(s.raw, cp)
	s.rawBytes += len(cp)
}

// SetRaw 用原始 Profiler 流覆盖当前存档缓冲。
func (s *Session) SetRaw(chunks [][]byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.raw, s.rawBytes, s.rawTruncated, s.header = nil, 0, false, nil
	for _, c := range chunks {
		s.appendRawLocked(c)
	}
}

// Raw 返回已保存的原始 Profiler 报文体（与接收顺序一致）。
// 若会话期间确实收到过流头，导出时保证它位于分块列表开头；不会伪造流头。
func (s *Session) Raw() [][]byte {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if len(s.raw) == 0 && len(s.header) == 0 {
		return nil
	}
	if len(s.header) > 0 && (len(s.raw) == 0 || !isProfilerStreamHeader(s.raw[0])) {
		out := make([][]byte, 0, len(s.raw)+1)
		h := make([]byte, len(s.header))
		copy(h, s.header)
		out = append(out, h)
		out = append(out, s.raw...)
		return out
	}
	out := make([][]byte, len(s.raw))
	copy(out, s.raw)
	return out
}

// RawCoversFrames 报告原始流是否可能还原当前全部帧。超出上限或淘汰过旧帧后不可能。
func (s *Session) RawCoversFrames() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return !s.rawTruncated && s.total == uint64(s.size)
}

// RawLen 返回已保存的原始分块数（含会话中实际收到的流头）。
func (s *Session) RawLen() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	n := len(s.raw)
	if len(s.header) > 0 && (n == 0 || !isProfilerStreamHeader(s.raw[0])) {
		n++
	}
	return n
}

func isProfilerStreamHeader(b []byte) bool {
	const pd3u = 0x55334450
	return len(b) >= 4 && binary.LittleEndian.Uint32(b[:4]) == pd3u
}

// Latest 返回最近的 n 帧（按时间顺序）。
func (s *Session) Latest(n int) []protocol.FrameData {
	s.mu.RLock()
	size := s.size
	s.mu.RUnlock()
	if n > size {
		n = size
	}
	return s.Range(size-n, n)
}

// Stats 计算当前会话统计信息。
func (s *Session) Stats() Stats {
	frames := s.Range(0, s.Len())
	st := Stats{FrameCount: len(frames)}
	if len(frames) == 0 {
		return st
	}
	st.MinFPS = math.MaxFloat64
	cpu := make([]float64, 0, len(frames))
	var sumFPS, sumCPU, sumDraw float64
	for i := range frames {
		f := &frames[i]
		fps := float64(f.FPS)
		sumFPS += fps
		if fps < st.MinFPS {
			st.MinFPS = fps
		}
		if fps > st.MaxFPS {
			st.MaxFPS = fps
		}
		c := float64(f.CPUTimeMs)
		sumCPU += c
		cpu = append(cpu, c)
		if c > st.MaxCPUMs {
			st.MaxCPUMs = c
		}
		sumDraw += float64(f.DrawCalls)
		if f.DrawCalls > st.MaxDrawCalls {
			st.MaxDrawCalls = f.DrawCalls
		}
		st.TotalGCKB += float64(f.GCAllocKB)
	}
	n := float64(len(frames))
	st.AvgFPS = sumFPS / n
	st.AvgCPUMs = sumCPU / n
	st.AvgDrawCalls = sumDraw / n
	st.LastUsedMB = float64(frames[len(frames)-1].UsedMemMB)
	sort.Float64s(cpu)
	st.P95CPUMs = percentile(cpu, 0.95)
	return st
}

// percentile 计算已排序切片的分位数（线性插值）。
func percentile(sorted []float64, p float64) float64 {
	if len(sorted) == 0 {
		return 0
	}
	if len(sorted) == 1 {
		return sorted[0]
	}
	rank := p * float64(len(sorted)-1)
	lo := int(math.Floor(rank))
	hi := int(math.Ceil(rank))
	if lo == hi {
		return sorted[lo]
	}
	frac := rank - float64(lo)
	return sorted[lo]*(1-frac) + sorted[hi]*frac
}
